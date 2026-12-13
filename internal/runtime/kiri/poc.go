package kiri

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"runtime"
	"strings"
	"time"
)

const PolicyRevision = "poc-v2"
const labelKey = "org.hulane.phase0.run"
const nodeLabelKey = "org.hulane.phase0.node"
const python = "/usr/local/bin/python3"
const helper = "/opt/hulane/poc_helper.py"
const behavior = "/opt/hulane/poc_behavior.py"
const initScript = "/opt/hulane/poc_init.py"

// POCOptions is intentionally administrator-only, not a service/Agent API.
type POCOptions struct {
	Socket, ExpectedKiriVersion, Image string
	JournalDir, NodeID                 string
	DedicatedTestNode                  bool
	Pressure                           bool
	// Announce is an optional operator log. The journal provides durable recovery.
	Announce io.Writer

	MemoryPressure        bool
	ConfirmMemoryWatchdog bool
}
type Check struct {
	ID     string `json:"id"`
	Status string `json:"status"`
	Detail string `json:"detail"`
}
type POCReport struct {
	StartedAt         time.Time       `json:"started_at"`
	Platform          string          `json:"platform"`
	Identity          Identity        `json:"identity"`
	NegotiatedAPI     string          `json:"negotiated_api,omitempty"`
	Image             string          `json:"image"`
	ImageID           string          `json:"image_id,omitempty"`
	ImageArchitecture string          `json:"image_architecture,omitempty"`
	Policy            string          `json:"policy_revision"`
	Checks            []Check         `json:"checks"`
	Intents           []IntentSummary `json:"intents,omitempty"`
	Containers        []string        `json:"container_names,omitempty"`
	AutomatedPass     bool            `json:"automated_probes_pass"`
	G0Passed          bool            `json:"g0_passed"`
	PressureRequested bool            `json:"pressure_requested"`

	MemoryPressureRequested bool                    `json:"memory_pressure_requested"`
	MemoryEvidence          *MemoryPressureEvidence `json:"memory_pressure_evidence,omitempty"`
}

func (r *POCReport) add(id, status, detail string) {
	r.Checks = append(r.Checks, Check{id, status, detail})
}
func (r *POCReport) ok(id, detail string)      { r.add(id, "PASS", detail) }
func (r *POCReport) fail(id string, err error) { r.add(id, "FAIL", err.Error()) }
func (r *POCReport) finish() {
	// A report with missing or duplicate mandatory results must not pass.
	required := []string{"P0-A", "P0-image", "P0-B-stream", "P0-C/E-basic", "P0-D-basic", "P0-F-basic", "P0-B-cleanup", "P0-B", "P0-G-timeout-cleanup", "P0-G-timeout", "P0-G-cancel-cleanup", "P0-G-cancel", "P0-G-background-cleanup", "P0-G-background"}
	if r.PressureRequested {
		required = append(required, "P0-D-pressure-cleanup", "P0-D-cpu", "P0-D-pids", "P0-D-tmpfs", "P0-D-pressure")
	}
	if r.MemoryPressureRequested {
		required = append(required, memoryProbeID, memoryProbeID+"-cleanup", "P0-D-memory", "P0-D-swap")
	}
	seen := make(map[string]int)
	passing := make(map[string]bool)
	r.AutomatedPass = true
	for _, c := range r.Checks {
		if c.Status == "FAIL" || (c.Status != "PASS" && c.Status != "PENDING") {
			r.AutomatedPass = false
		}
		seen[c.ID]++
		if c.Status == "PASS" {
			passing[c.ID] = true
		}
	}
	for _, id := range required {
		if seen[id] != 1 || !passing[id] {
			r.AutomatedPass = false
		}
	}
	r.G0Passed = false
}

type containerInspect struct {
	ID     string `json:"Id"`
	Name   string
	Image  string
	State  struct{ Running *bool }
	Config struct {
		User    string
		Image   string
		Labels  map[string]string
		Volumes map[string]any
	}
	HostConfig struct {
		Privileged      bool
		ReadonlyRootfs  bool
		NetworkMode     string
		PidMode         string
		IpcMode         string
		UTSMode         string
		UsernsMode      string
		Memory          int64
		MemorySwap      int64
		NanoCpus        int64
		CPUQuota        int64 `json:"CpuQuota"`
		CPUPeriod       int64 `json:"CpuPeriod"`
		PidsLimit       int64
		ShmSize         int64
		CapDrop         []string
		CapAdd          []string
		DeviceRequests  []any
		PublishAllPorts bool
		RestartPolicy   struct{ Name string }
		SecurityOpt     []string
		Binds           []string
		Tmpfs           map[string]string
		Devices         []any
		PortBindings    map[string]any
		Mounts          []any
	}
	Mounts []struct {
		Type        string
		Destination string
	}
}

func profile(image, run string) map[string]any {
	return map[string]any{
		"Image": image, "User": "1000:1000", "Entrypoint": []string{python, initScript}, "Cmd": []string{}, "WorkingDir": "/workspace",
		"Env": []string{"HOME=/home/sandbox", "PYTHONDONTWRITEBYTECODE=1", "PYTHONUNBUFFERED=1"}, "Labels": map[string]string{labelKey: run}, "Tty": false,
		"HostConfig": map[string]any{"Privileged": false, "ReadonlyRootfs": true, "NetworkMode": "none", "CapDrop": []string{"ALL"}, "SecurityOpt": []string{"no-new-privileges=true"}, "Memory": int64(512 << 20), "MemorySwap": int64(512 << 20), "NanoCpus": int64(1000000000), "PidsLimit": 128, "ShmSize": 16 << 20, "RestartPolicy": map[string]string{"Name": "no"}, "Tmpfs": map[string]string{"/workspace": "rw,nosuid,nodev,exec,size=128m,uid=1000,gid=1000,mode=0700", "/tmp": "rw,nosuid,nodev,noexec,size=32m,mode=1777", "/home/sandbox": "rw,nosuid,nodev,noexec,size=16m,uid=1000,gid=1000,mode=0700"}},
	}
}
func (c *client) inspect(ctx context.Context, key string) (containerInspect, error) {
	var s containerInspect
	if !pocNameRE.MatchString(key) && !objectIDRE.MatchString(key) {
		return s, errors.New("invalid POC container key")
	}
	err := c.json(ctx, "GET", "/containers/"+key+"/json", nil, &s, 200)
	return s, err
}
func contains(xs []string, val string) bool {
	for _, x := range xs {
		if strings.EqualFold(x, val) {
			return true
		}
	}
	return false
}
func verifyProfile(s containerInspect, name, run, image, imageID string, running bool) error {
	h := s.HostConfig
	if s.Name != "/"+name && s.Name != name {
		return errors.New("inspect name mismatch")
	}
	if !objectIDRE.MatchString(s.ID) || s.Config.Labels[labelKey] != run || s.Config.Image != image || s.Image != imageID || s.Config.User != "1000:1000" || s.State.Running == nil || *s.State.Running != running {
		return errors.New("inspect identity/user/image/running mismatch")
	}
	if h.Privileged || h.PublishAllPorts || len(h.CapAdd) != 0 || len(h.DeviceRequests) != 0 || (h.RestartPolicy.Name != "" && h.RestartPolicy.Name != "no") || !h.ReadonlyRootfs || h.NetworkMode != "none" || len(h.Binds) != 0 || len(h.Devices) != 0 || len(h.PortBindings) != 0 || len(s.Config.Volumes) != 0 || h.PidMode == "host" || h.IpcMode == "host" || h.UTSMode == "host" || strings.HasPrefix(h.PidMode, "container:") || strings.HasPrefix(h.IpcMode, "container:") || !contains(h.CapDrop, "ALL") || !(contains(h.SecurityOpt, "no-new-privileges=true") || contains(h.SecurityOpt, "no-new-privileges")) {
		return errors.New("inspect security profile mismatch")
	}
	for _, opt := range h.SecurityOpt {
		if opt != "no-new-privileges=true" && opt != "no-new-privileges" {
			return errors.New("unapproved security option")
		}
	}
	if h.Memory != 512<<20 || h.MemorySwap != 512<<20 || h.PidsLimit != 128 || h.ShmSize != 16<<20 || !(h.NanoCpus == 1000000000 || (h.CPUPeriod > 0 && h.CPUQuota == h.CPUPeriod)) {
		return errors.New("inspect resource profile mismatch")
	}
	allowed := map[string]bool{"/workspace": true, "/tmp": true, "/home/sandbox": true}
	if len(h.Tmpfs) != len(allowed) {
		return errors.New("inspect tmpfs count mismatch")
	}
	for k := range h.Tmpfs {
		if !allowed[k] {
			return errors.New("unexpected tmpfs mount")
		}
	}
	// Docker implementations differ in whether tmpfs appears under Mounts.
	for _, m := range s.Mounts {
		if m.Type != "tmpfs" || !allowed[m.Destination] {
			return errors.New("unexpected mount in inspect")
		}
	}
	if len(h.Mounts) != 0 {
		return errors.New("unexpected structured HostConfig mounts")
	}
	return nil
}
func makeRun() (string, error) {
	var b [16]byte
	_, e := rand.Read(b[:])
	return hex.EncodeToString(b[:]), e
}

// cleanup uses a separate bounded context and verifies ownership before mutation.
// A 404 after an ambiguous create is not proof that the request cannot complete later.
func (c *client) cleanup(name, run, knownID string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return c.cleanupMatching(ctx, name, run, knownID, nil)
}

func (c *client) cleanupMatching(ctx context.Context, name, run, knownID string, intent *pocIntent) error {
	key := name
	if objectIDRE.MatchString(knownID) {
		key = knownID
	}
	s, err := c.inspect(ctx, key)
	if isStatus(err, 404) {
		if key == name {
			return errors.New("create outcome unknown; absence now is not conclusive; inspect announced name later")
		}
		if _, e := c.inspect(ctx, name); !isStatus(e, 404) {
			return errors.New("container name absence not confirmed")
		}
		return nil
	}
	if err != nil {
		return err
	}
	if !objectIDRE.MatchString(s.ID) || (objectIDRE.MatchString(knownID) && s.ID != knownID) || s.Config.Labels[labelKey] != run || (s.Name != name && s.Name != "/"+name) {
		return errors.New("cleanup refused: ownership mismatch")
	}
	if intent != nil {
		named, err := c.inspect(ctx, name)
		if err != nil || !intent.matches(s) || !intent.matches(named) || named.ID != s.ID {
			return errors.New("cleanup refused: journal ownership or image mismatch")
		}
	}
	// Force removal is only for this exact verified POC object. Never prune.
	if s.State.Running == nil {
		return errors.New("cleanup refused: missing runtime state")
	}
	if *s.State.Running {
		if err = c.json(ctx, http.MethodPost, "/containers/"+s.ID+"/kill?signal=KILL", nil, nil, 204, 409, 404); err != nil {
			return err
		}
	}
	query := "?force=true&v=true"
	if intent != nil {
		query = "?force=true&v=false"
	}
	if err = c.json(ctx, http.MethodDelete, "/containers/"+s.ID+query, nil, nil, 204, 404); err != nil {
		return err
	}
	if _, err = c.inspect(ctx, s.ID); !isStatus(err, 404) {
		return errors.New("container ID absence not confirmed")
	}
	if _, err = c.inspect(ctx, name); !isStatus(err, 404) {
		return errors.New("container name absence not confirmed")
	}
	return nil
}

// withContainer scopes each destructive check to its own random container.
func (c *client) withContainer(ctx context.Context, opt POCOptions, r *POCReport, id string, fn func(context.Context, string) error) (err error) {
	run, err := makeRun()
	if err != nil {
		return err
	}
	journal, err := openIntentJournal(opt.JournalDir, run)
	if err != nil {
		return err
	}
	defer journal.close()
	intent := newPOCIntent(opt, run, r.ImageID, c.version)
	if err := journal.begin(intent); err != nil {
		return err
	}
	name := intent.Name
	r.Containers = append(r.Containers, name)
	defer func() { r.Intents = append(r.Intents, intent.summary()) }()
	if opt.Announce != nil {
		if _, err = fmt.Fprintf(opt.Announce, "phase0: %s name=%s label=%s=%s\n", id, name, labelKey, run); err != nil {
			return err
		}
	}
	if err := journal.advance(&intent, stageCreateUncertain, ""); err != nil {
		return err
	}
	defer func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if e := c.reconcileIntent(cleanupCtx, journal, &intent); e != nil {
			r.fail(id+"-cleanup", e)
			err = errors.Join(err, e)
		} else {
			r.ok(id+"-cleanup", "verified and recorded exact container ID and name absence")
		}
	}()
	var result struct {
		ID       string `json:"Id"`
		Warnings []string
	}
	config := profile(opt.Image, run)
	config["Labels"] = map[string]string{labelKey: run, nodeLabelKey: intent.Node}
	createCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	err = c.json(createCtx, "POST", "/containers/create?name="+url.QueryEscape(name), config, &result, 201)
	cancel()
	if err != nil {
		return err
	}
	if !objectIDRE.MatchString(result.ID) {
		return errors.New("invalid create response")
	}
	if err := journal.advance(&intent, stageCreated, result.ID); err != nil {
		return err
	}
	if opt.Announce != nil {
		if _, err = fmt.Fprintf(opt.Announce, "phase0: %s name=%s id=%s label=%s=%s\n", id, name, result.ID, labelKey, run); err != nil {
			return err
		}
	}
	if len(result.Warnings) != 0 {
		return errors.New("runtime gave create warnings")
	}
	startCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	before, err := c.inspect(startCtx, result.ID)
	if err != nil {
		return err
	}
	if !intent.matches(before) {
		return errors.New("pre-start inspect identity mismatch")
	}
	if err = verifyProfile(before, name, run, opt.Image, r.ImageID, false); err != nil {
		return err
	}
	if err = c.json(startCtx, "POST", "/containers/"+result.ID+"/start", nil, nil, 204); err != nil {
		return err
	}
	s, err := c.inspect(startCtx, result.ID)
	if err != nil {
		return err
	}
	if !intent.matches(s) {
		return errors.New("inspect identity mismatch")
	}
	if err = verifyProfile(s, name, run, opt.Image, r.ImageID, true); err != nil {
		return err
	}
	return fn(ctx, result.ID)
}
func (c *client) checkExec(ctx context.Context, id string, argv []string, stdin, stdout, stderr []byte, code int) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	res, err := c.exec(ctx, id, argv, stdin)
	if err != nil {
		return err
	}
	if res.Truncated || res.ExitCode != code || !bytes.Equal(res.Stdout, stdout) || !bytes.Equal(res.Stderr, stderr) {
		return fmt.Errorf("exec mismatch: exit=%d stdout_bytes=%d stderr_bytes=%d truncated=%t", res.ExitCode, len(res.Stdout), len(res.Stderr), res.Truncated)
	}
	return nil
}

// RunPOC executes only fixed probes. It never marks G0 or the business service ready.
// Independent memory/swap pressure, host-boundary and restart tests remain mandatory.
func RunPOC(ctx context.Context, opt POCOptions) (r POCReport) {
	r = POCReport{StartedAt: time.Now().UTC(), Platform: runtime.GOOS + "/" + runtime.GOARCH, Image: opt.Image, Policy: PolicyRevision, PressureRequested: opt.Pressure, Checks: []Check{}}
	r.MemoryPressureRequested = opt.MemoryPressure
	defer r.finish() // r is the named result; deferred mutation is included in the report.
	if opt.MemoryPressure && !opt.ConfirmMemoryWatchdog {
		r.fail("P0-input", errors.New("an independent host watchdog and approved memory budget must be confirmed for memory pressure"))
		return
	}
	if !opt.DedicatedTestNode || !digestRE.MatchString(opt.Image) || strings.TrimSpace(opt.ExpectedKiriVersion) == "" {
		r.fail("P0-input", errors.New("dedicated node acknowledgement, approved repository@sha256 digest and exact Kiri version required"))
		return
	}
	c, err := newClient(opt.Socket, "")
	if err != nil {
		r.fail("P0-A", err)
		return
	}
	defer c.close()
	id, err := c.identity(ctx)
	r.Identity = id
	if err != nil {
		r.fail("P0-A", err)
		return
	}
	if id.KiriVersion != opt.ExpectedKiriVersion {
		r.fail("P0-A", errors.New("Kiri release mismatch"))
		return
	}
	c.version, err = NegotiateAPI(id)
	if err != nil {
		r.fail("P0-A", err)
		return
	}
	r.NegotiatedAPI = c.version
	r.ok("P0-A", "exact Kiri version and common API range verified (self-reported identity)")
	if !absoluteJournalPath(opt.Socket) || !absoluteJournalPath(opt.JournalDir) || !nodeIDRE.MatchString(opt.NodeID) || !kiriRelease.MatchString(opt.ExpectedKiriVersion) {
		r.fail("P0-journal", errJournal)
		return
	}
	dir, err := openPrivateJournalDir(opt.JournalDir)
	if err != nil {
		r.fail("P0-journal", err)
		return
	}
	dir.Close()
	// No image pull. Check the exact locally stored RepoDigest before creating.
	var img struct {
		ID           string `json:"Id"`
		RepoDigests  []string
		Architecture string
		OS           string `json:"Os"`
		Config       struct{ Volumes map[string]any }
	}
	imgCtx, imgCancel := context.WithTimeout(ctx, 10*time.Second)
	err = c.json(imgCtx, "GET", "/images/"+url.PathEscape(opt.Image)+"/json", nil, &img, 200)
	imgCancel()
	if err != nil {
		r.fail("P0-image", err)
		return
	}
	if !strings.HasPrefix(img.ID, "sha256:") || !objectIDRE.MatchString(strings.TrimPrefix(img.ID, "sha256:")) || !contains(img.RepoDigests, opt.Image) || img.OS != "linux" || img.Architecture == "" || len(img.Config.Volumes) != 0 {
		r.fail("P0-image", errors.New("local image digest/ID/platform/volumes mismatch"))
		return
	}
	r.ImageID = img.ID
	r.ImageArchitecture = img.Architecture
	r.ok("P0-image", "locally available exact RepoDigest verified; approval/SBOM remains manual")
	err = c.withContainer(ctx, opt, &r, "P0-B", func(ctx context.Context, container string) error {
		if err := c.checkExec(ctx, container, []string{python, "-c", `import sys; sys.stdout.buffer.write(b'out\x00\xff'); sys.stderr.buffer.write(b'err\x00\xfe'); sys.exit(7)`}, nil, []byte{'o', 'u', 't', 0, 255}, []byte{'e', 'r', 'r', 0, 254}, 7); err != nil {
			return err
		}
		r.ok("P0-B-stream", "byte-exact non-TTY stdout/stderr and nonzero exit")
		if err := c.checkExec(ctx, container, []string{python, helper, "isolation"}, nil, []byte("isolation-ok\n"), nil, 0); err != nil {
			return err
		}
		r.ok("P0-C/E-basic", "in-guest UID/GID/caps/NNP/seccomp/read-only root/network/mount probes")
		if err := c.checkExec(ctx, container, []string{python, helper, "limits"}, nil, []byte("limits-ok\n"), nil, 0); err != nil {
			return err
		}
		r.ok("P0-D-basic", "guest cgroup limits and tmpfs capacity; full memory/swap enforcement still manual")
		payload := []byte{0, 255, 1, 254, '\n'}
		if err := c.checkExec(ctx, container, []string{python, helper, "write", "roundtrip.bin"}, payload, []byte("written\n"), nil, 0); err != nil {
			return err
		}
		if err := c.checkExec(ctx, container, []string{python, helper, "read", "roundtrip.bin"}, nil, payload, nil, 0); err != nil {
			return err
		}
		if err := c.checkExec(ctx, container, []string{python, helper, "negative"}, nil, []byte("negative-ok\n"), nil, 0); err != nil {
			return err
		}
		r.ok("P0-F-basic", "stdin EOF, binary roundtrip, fixed path/link/FIFO/size negative probes")
		return nil
	})
	if err != nil {
		r.fail("P0-B/C/D/E/F", err)
		return
	}
	r.ok("P0-B", "create/start/inspect/exec/delete cycle")
	err = c.withContainer(ctx, opt, &r, "P0-G-timeout", func(ctx context.Context, container string) error {
		deadline, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		res, e := c.exec(deadline, container, []string{python, "-c", "import time; time.sleep(30)"}, nil)
		if !res.Started || !errors.Is(deadline.Err(), context.DeadlineExceeded) || e == nil {
			return errors.New("expected execution deadline and unknown exit")
		}
		return nil
	})
	if err != nil {
		r.fail("P0-G-timeout", err)
		return
	}
	r.ok("P0-G-timeout", "client deadline followed by whole-container kill/remove and confirmed absence")
	err = c.withContainer(ctx, opt, &r, "P0-G-cancel", func(ctx context.Context, container string) error {
		cancelCtx, cancel := context.WithCancel(ctx)
		defer cancel()
		timer := time.AfterFunc(2*time.Second, cancel)
		defer timer.Stop()
		res, e := c.exec(cancelCtx, container, []string{python, "-c", "import time; time.sleep(30)"}, nil)
		if !res.Started || !errors.Is(cancelCtx.Err(), context.Canceled) || e == nil || ctx.Err() != nil {
			return errors.New("expected explicit cancellation and unknown exit")
		}
		return nil
	})
	if err != nil {
		r.fail("P0-G-cancel", err)
		return
	}
	r.ok("P0-G-cancel", "client cancellation followed by whole-container cleanup")
	err = c.withContainer(ctx, opt, &r, "P0-G-background", func(ctx context.Context, container string) error {
		if err := c.checkExec(ctx, container, []string{python, helper, "isolation"}, nil, []byte("isolation-ok\n"), nil, 0); err != nil {
			return err
		}
		for _, step := range []struct{ command, output string }{{"idle", "idle-ok"}, {"background-fixture", "background-started"}, {"background-detect", "background-detected"}} {
			if err := c.checkExec(ctx, container, []string{python, behavior, step.command}, nil, []byte(step.output+"\n"), nil, 0); err != nil {
				return err
			}
		}
		return nil // never reuse; defer destroys the whole container
	})
	if err != nil {
		r.fail("P0-G-background", err)
		return
	}
	r.ok("P0-G-background", "idle baseline, bounded detached child detected, whole container removed; independent host evidence still required")
	if opt.Pressure {
		err = c.withContainer(ctx, opt, &r, "P0-D-pressure", func(ctx context.Context, container string) error {
			if err := c.checkExec(ctx, container, []string{python, helper, "isolation"}, nil, []byte("isolation-ok\n"), nil, 0); err != nil {
				return err
			}
			for _, step := range []struct{ id, command, output string }{{"P0-D-cpu", "cpu-pressure", "cpu-pressure-ok"}, {"P0-D-pids", "pid-pressure", "pid-pressure-ok"}, {"P0-D-tmpfs", "tmpfs-pressure", "tmpfs-pressure-ok"}} {
				if err := c.checkExec(ctx, container, []string{python, behavior, step.command}, nil, []byte(step.output+"\n"), nil, 0); err != nil {
					r.fail(step.id, err)
					return err
				}
				r.ok(step.id, "bounded fixture verified runtime behavior")
			}
			return c.checkExec(ctx, container, []string{python, behavior, "idle"}, nil, []byte("idle-ok\n"), nil, 0)
		})
		if err != nil {
			r.fail("P0-D-pressure", err)
			return
		}
		r.ok("P0-D-pressure", "CPU throttling, PID rejection and tmpfs ENOSPC observed; cleanup confirmed")
	} else {
		r.add("P0-D-pressure", "PENDING", "optional --pressure not requested; CPU/PID/tmpfs behavior not run")
	}
	if opt.MemoryPressure {
		err = c.withContainer(ctx, opt, &r, memoryProbeID, func(ctx context.Context, container string) error {
			return c.probeMemory(ctx, container, &r)
		})
		if err != nil {
			if r.MemoryEvidence == nil {
				r.add("P0-D-memory", "FAIL", "no valid memory fixture evidence was collected")
				r.add("P0-D-swap", "PENDING", "no valid swap fixture evidence was collected")
			}
			r.fail(memoryProbeID, err)
			return
		}
		r.ok(memoryProbeID, "fixed fixture completed and exact container absence was confirmed")
	} else {
		r.add("P0-D-memory", "PENDING", "optional memory pressure not requested")
		r.add("P0-D-swap", "PENDING", "optional memory pressure not requested")
	}
	r.add("P0-E-host-boundary", "PENDING", "verify host loopback, socket/SSH forwarding, host namespace and filesystem boundary independently")
	r.add("P0-F-review", "PENDING", "review helper FD races and approved production image/SBOM")
	r.add("P0-G-host-confirm", "PENDING", "independent host evidence for descendant removal and PID1 behavior")
	r.add("P0-H", "PENDING", "operator-controlled runtime disconnect/recovery via poc-recover; no daemon stop from this tool")
	r.add("G0", "PENDING", "both platforms, release pin, SDK/MCP compatibility, manual evidence and sign-off required")
	return
}
