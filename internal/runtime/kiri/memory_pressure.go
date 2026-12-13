package kiri

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"time"
)

const (
	memoryPressureLimit = 512 << 20
	memoryProbeID       = "P0-D-memory-pressure"
)

type MemoryPressureEvidence struct {
	Before         memorySnapshot `json:"before"`
	After          memorySnapshot `json:"after"`
	WorkerSignal   *uint64        `json:"worker_signal"`
	SampledSwapMax *uint64        `json:"sampled_swap_max"`
	Abort          string         `json:"abort,omitempty"`
}

type memorySnapshot struct {
	Current        *uint64 `json:"current"`
	Limit          *uint64 `json:"max"`
	MaxEvents      *uint64 `json:"max_events"`
	OOM            *uint64 `json:"oom"`
	OOMKill        *uint64 `json:"oom_kill"`
	SwapCurrent    *uint64 `json:"swap_current"`
	SwapLimit      *uint64 `json:"swap_max"`
	SwapPeak       *uint64 `json:"swap_peak"`
	SwapHighEvents *uint64 `json:"swap_high_events"`
	SwapMaxEvents  *uint64 `json:"swap_max_events"`
	SwapFailEvents *uint64 `json:"swap_fail_events"`
	ActiveSwap     *bool   `json:"active_swap"`
}

var errMemoryEvidence = errors.New("missing or invalid cgroup memory/swap evidence")

func decodeMemoryEvidence(data []byte) (MemoryPressureEvidence, error) {
	var evidence MemoryPressureEvidence
	if len(data) > 16384 || !uniqueMemoryObjects(data, true) {
		return evidence, errMemoryEvidence
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if dec.Decode(&evidence) != nil || !evidence.valid() {
		return MemoryPressureEvidence{}, errMemoryEvidence
	}
	return evidence, nil
}

// Reject ambiguous keys before decoding a typed result. Linux counter strings
// are reflected as single unsigned values, or null for an unavailable peak.
func uniqueMemoryObjects(data []byte, root bool) bool {
	d := json.NewDecoder(bytes.NewReader(data))
	open, err := d.Token()
	if err != nil || open != json.Delim('{') {
		return false
	}
	seen := make(map[string]bool)
	for d.More() {
		key, err := d.Token()
		name, ok := key.(string)
		if err != nil || !ok || name != strings.ToLower(name) || seen[name] {
			return false
		}
		seen[name] = true
		var value json.RawMessage
		if d.Decode(&value) != nil {
			return false
		}
		if (name == "before" || name == "after") && root && !uniqueMemoryObjects(value, false) {
			return false
		}
	}
	closeToken, err := d.Token()
	if err != nil || closeToken != json.Delim('}') {
		return false
	}
	_, err = d.Token()
	return errors.Is(err, io.EOF)
}

func (e MemoryPressureEvidence) valid() bool {
	if e.WorkerSignal == nil || *e.WorkerSignal > 64 || e.SampledSwapMax == nil || (e.Abort != "" && e.Abort != "swap_observed") {
		return false
	}
	for _, s := range []memorySnapshot{e.Before, e.After} {
		if s.ActiveSwap == nil || s.Current == nil ||
			s.SwapCurrent == nil || s.Limit == nil || *s.Limit != memoryPressureLimit ||
			s.SwapLimit == nil || *s.SwapLimit != 0 {
			return false
		}
	}
	if *e.Before.Current > 128<<20 || *e.After.Current > memoryPressureLimit+(16<<20) {
		return false
	}
	for _, pair := range [][2]*uint64{
		{e.Before.MaxEvents, e.After.MaxEvents}, {e.Before.OOM, e.After.OOM}, {e.Before.OOMKill, e.After.OOMKill},
		{e.Before.SwapHighEvents, e.After.SwapHighEvents}, {e.Before.SwapMaxEvents, e.After.SwapMaxEvents},
		{e.Before.SwapFailEvents, e.After.SwapFailEvents},
	} {
		if pair[0] == nil || pair[1] == nil || *pair[1] < *pair[0] {
			return false
		}
	}
	return e.Before.SwapPeak == nil || e.After.SwapPeak == nil || *e.After.SwapPeak >= *e.Before.SwapPeak
}

func (e MemoryPressureEvidence) assess() (memory bool, swap string) {
	// A child signal alone does not attribute the kill to this cgroup.
	memory = e.Abort == "" && *e.WorkerSignal == 9 && *e.After.MaxEvents > *e.Before.MaxEvents &&
		*e.After.OOM > *e.Before.OOM && *e.After.OOMKill > *e.Before.OOMKill
	switch {
	case e.Abort == "swap_observed", *e.SampledSwapMax != 0, *e.Before.SwapCurrent != 0, *e.After.SwapCurrent != 0,
		e.Before.SwapPeak != nil && *e.Before.SwapPeak != 0, e.After.SwapPeak != nil && *e.After.SwapPeak != 0:
		return memory, "FAIL"
	case !memory, !*e.Before.ActiveSwap, !*e.After.ActiveSwap,
		e.Before.SwapPeak == nil, e.After.SwapPeak == nil,
		*e.After.SwapMaxEvents == *e.Before.SwapMaxEvents:
		return memory, "PENDING"
	default:
		return memory, "PASS"
	}
}

func (c *client) probeMemory(ctx context.Context, container string, r *POCReport) error {
	// Inspect validation is performed by withContainer. These in-guest
	// controls run before the fixed memory pressure fixture can start.
	if err := c.checkExec(ctx, container, []string{python, helper, "isolation"}, nil, []byte("isolation-ok\n"), nil, 0); err != nil {
		return err
	}
	if err := c.checkExec(ctx, container, []string{python, helper, "limits"}, nil, []byte("limits-ok\n"), nil, 0); err != nil {
		return err
	}
	bounded, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	result, err := c.exec(bounded, container, []string{python, behavior, "memory-pressure"}, nil)
	if err != nil {
		return err
	}
	if result.ExitCode != 0 || result.Truncated || len(result.Stderr) != 0 {
		return errors.New("memory pressure fixture did not complete with valid evidence")
	}
	evidence, err := decodeMemoryEvidence(result.Stdout)
	if err != nil {
		return err
	}
	r.MemoryEvidence = &evidence
	memory, swap := evidence.assess()
	if memory {
		r.ok("P0-D-memory", "local max/oom/oom_kill counters rose and the fixed worker exited by SIGKILL")
	} else {
		r.add("P0-D-memory", "FAIL", "cgroup enforcement could not be attributed to the fixed worker")
	}
	switch swap {
	case "PASS":
		r.ok("P0-D-swap", "active guest swap, local rejection and zero current/peak observed")
	case "FAIL":
		r.add("P0-D-swap", "FAIL", "cgroup swap usage was observed")
	default:
		r.add("P0-D-swap", "PENDING", "active guest swap, peak or attributable rejection could not be demonstrated")
	}
	if !memory || swap == "FAIL" {
		return errors.New("memory or swap enforcement not confirmed")
	}
	return nil
}
