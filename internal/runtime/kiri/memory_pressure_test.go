package kiri

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

const goodSample = `{"before":{"current":19000000,"max":536870912,"max_events":4,"oom":0,"oom_kill":0,"swap_current":0,"swap_max":0,"swap_peak":0,"swap_high_events":0,"swap_max_events":0,"swap_fail_events":0,"active_swap":true},"after":{"current":17000000,"max":536870912,"max_events":8,"oom":1,"oom_kill":1,"swap_current":0,"swap_max":0,"swap_peak":0,"swap_high_events":0,"swap_max_events":1,"swap_fail_events":0,"active_swap":true},"worker_signal":9,"sampled_swap_max":0}`

func TestMemoryEvidenceRequiresLocalOOMAndIndependentSwapProof(t *testing.T) {
	for _, tc := range []struct {
		name, data, swap string
		memory           bool
	}{
		{"confirmed", goodSample, "PASS", true},
		{"exit signal alone", strings.Replace(goodSample, `"oom":1`, `"oom":0`, 1), "PENDING", false},
		{"clean child exit", strings.Replace(goodSample, `"worker_signal":9`, `"worker_signal":0`, 1), "PENDING", false},
		{"no usable swap", strings.ReplaceAll(goodSample, `"active_swap":true`, `"active_swap":false`), "PENDING", true},
		{"no max counter change", strings.Replace(goodSample, `"swap_max_events":1`, `"swap_max_events":0`, 1), "PENDING", true},
		{"saw swap", strings.Replace(goodSample, `"sampled_swap_max":0`, `"sampled_swap_max":4096`, 1), "FAIL", true},
		{"watchdog kill is not OOM proof", strings.Replace(goodSample, `"sampled_swap_max":0`, `"sampled_swap_max":4096,"abort":"swap_observed"`, 1), "FAIL", false},
		{"missing optional swap peak", strings.ReplaceAll(goodSample, `"swap_peak":0,`, ""), "PENDING", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := decodeMemoryEvidence([]byte(tc.data))
			if err != nil {
				t.Fatal(err)
			}
			memory, swap := got.assess()
			if memory != tc.memory || swap != tc.swap {
				t.Errorf("got memory=%t swap=%s, want memory=%t swap=%s", memory, swap, tc.memory, tc.swap)
			}
		})
	}
}

func TestMemoryEvidenceRejectsAmbiguousOrInvalidCounters(t *testing.T) {
	for _, data := range []string{
		goodSample + "\n{}",
		strings.Replace(goodSample, `"worker_signal":9`, `"worker_signal":9,"worker_signal":0`, 1),
		strings.Replace(goodSample, `"oom":1`, `"OOM":1`, 1),
		strings.Replace(goodSample, `"oom":1,`, "", 1),
		strings.Replace(goodSample, `"oom":1`, `"oom":18446744073709551616`, 1),
		strings.Replace(goodSample, `"max_events":8`, `"max_events":2`, 1),
		strings.Replace(goodSample, `"max":536870912`, `"max":0`, 1),
		strings.Replace(goodSample, `"swap_max":0`, `"swap_max":4096`, 1),
	} {
		if _, err := decodeMemoryEvidence([]byte(data)); err == nil {
			t.Errorf("accepted invalid evidence %s", data)
		}
	}
}

func TestRunPOCRefusesMemoryPressureWithoutExternalWatchdog(t *testing.T) {
	opt := POCOptions{Socket: "/fake/kiri.sock", ExpectedKiriVersion: "approved", Image: "fixture@sha256:" + strings.Repeat("a", 64),
		DedicatedTestNode: true, MemoryPressure: true}
	report := RunPOC(context.Background(), opt)
	if !report.MemoryPressureRequested || report.AutomatedPass || report.G0Passed ||
		len(report.Checks) != 1 || report.Checks[0].ID != "P0-input" {
		t.Errorf("missing external watchdog did not trip the input gate: %+v", report)
	}
}

func TestMemoryPressureDeadlineStillCleansTheExactFixture(t *testing.T) {
	cid := strings.Repeat("a", 64)
	image := "fixture@sha256:" + strings.Repeat("b", 64)
	imageID := "sha256:" + strings.Repeat("c", 64)
	var state sync.Mutex
	run := strings.Repeat("d", 32)
	name := "hulane-poc-" + run
	config := profile(image, run)
	present, running := true, true
	var memoryStarted bool
	var removes int
	execs := make(map[string]string)
	socket := unixServer(t, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		path := strings.TrimPrefix(req.URL.Path, "/v1.47")
		if strings.HasPrefix(path, "/exec/") && strings.HasSuffix(path, "/start") {
			id := strings.TrimSuffix(strings.TrimPrefix(path, "/exec/"), "/start")
			state.Lock()
			command := execs[id]
			if command == "memory-pressure" {
				memoryStarted = true
			}
			state.Unlock()
			conn, _, err := w.(http.Hijacker).Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			defer conn.Close()
			_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
			_, _ = io.WriteString(conn, "HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: tcp\r\n\r\n")
			if command == "memory-pressure" {
				_, _ = io.Copy(io.Discard, conn)
			} else {
				_, _ = conn.Write(frame(1, []byte(command+"-ok\n")))
			}
			return
		}
		state.Lock()
		defer state.Unlock()
		switch {
		case (path == "/containers/"+cid+"/json" || path == "/containers/"+name+"/json") && req.Method == "GET":
			if !present {
				http.NotFound(w, req)
				return
			}
			json.NewEncoder(w).Encode(map[string]any{"Id": cid, "Name": "/" + name, "Image": imageID,
				"Config": config, "HostConfig": config["HostConfig"], "State": map[string]bool{"Running": running}})
		case path == "/containers/"+cid+"/exec" && req.Method == "POST":
			var body struct{ Cmd []string }
			if err := json.NewDecoder(req.Body).Decode(&body); err != nil || len(body.Cmd) != 3 {
				t.Errorf("bad simulated exec request: %+v, %v", body, err)
				w.WriteHeader(400)
				return
			}
			id := fmt.Sprintf("%064x", len(execs)+1)
			execs[id] = body.Cmd[2]
			w.WriteHeader(201)
			json.NewEncoder(w).Encode(map[string]string{"Id": id})
		case strings.HasPrefix(path, "/exec/") && strings.HasSuffix(path, "/json") && req.Method == "GET":
			id := strings.TrimSuffix(strings.TrimPrefix(path, "/exec/"), "/json")
			json.NewEncoder(w).Encode(map[string]any{"ID": id, "ContainerID": cid, "Running": false, "ExitCode": 0})
		case path == "/containers/"+cid+"/kill" && req.Method == "POST":
			running = false
			w.WriteHeader(204)
		case path == "/containers/"+cid && req.Method == "DELETE":
			removes++
			present = false
			w.WriteHeader(204)
		default:
			http.NotFound(w, req)
		}
	}))
	c, err := newClient(socket, "1.47")
	if err != nil {
		t.Fatal(err)
	}
	defer c.close()
	r := POCReport{ImageID: imageID}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	err = c.probeMemory(ctx, cid, &r)
	if cleanupErr := c.cleanup(name, run, cid); cleanupErr != nil {
		t.Fatalf("independent cleanup failed: %v", cleanupErr)
	}
	state.Lock()
	defer state.Unlock()
	if !errors.Is(err, context.DeadlineExceeded) || !memoryStarted || present || removes != 1 || r.MemoryEvidence != nil {
		t.Fatalf("deadline=%v started=%t present=%t removed=%d evidence=%v", err, memoryStarted, present, removes, r.MemoryEvidence)
	}
}
