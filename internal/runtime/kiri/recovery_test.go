package kiri

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestRecoveryRequiresOriginalOwnershipAndConfirmation(t *testing.T) {
	for _, scenario := range []string{"valid", "wrong-label", "wrong-image", "wrong-version", "missing-confirm", "id-absent-name-present", "already-absent", "remove-fails", "disconnect"} {
		t.Run(scenario, func(t *testing.T) {
			id := strings.Repeat("a", 64)
			run := strings.Repeat("b", 32)
			name := "hulane-poc-" + run
			img := "fixture@sha256:" + strings.Repeat("c", 64)
			var exists atomic.Bool
			exists.Store(scenario != "already-absent" && scenario != "id-absent-name-present")
			var mutations atomic.Int32
			sock := unixServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/_ping" {
					w.Write([]byte("OK"))
					return
				}
				if r.URL.Path == "/version" {
					w.Write([]byte(`{"KiriVersion":"approved","ApiVersion":"1.47","MinAPIVersion":"1.24"}`))
					return
				}
				if r.Method == "GET" && strings.HasSuffix(r.URL.Path, "/json") {
					if scenario == "disconnect" {
						conn, _, e := w.(http.Hijacker).Hijack()
						if e == nil {
							conn.Close()
						}
						return
					}
					if !exists.Load() && !(scenario == "id-absent-name-present" && strings.Contains(r.URL.Path, name)) {
						http.NotFound(w, r)
						return
					}
					label := run
					image := img
					if scenario == "wrong-label" {
						label = "other"
					}
					if scenario == "wrong-image" {
						image = "other"
					}
					json.NewEncoder(w).Encode(map[string]any{"Id": id, "Name": "/" + name, "Config": map[string]any{"Labels": map[string]string{labelKey: label}, "Image": image}, "State": map[string]bool{"Running": true}})
					return
				}
				if r.Method == "POST" && strings.HasSuffix(r.URL.Path, "/kill") {
					mutations.Add(1)
					w.WriteHeader(204)
					return
				}
				if r.Method == "DELETE" && strings.HasSuffix(r.URL.Path, "/containers/"+id) {
					mutations.Add(1)
					if scenario == "remove-fails" {
						w.WriteHeader(500)
						return
					}
					exists.Store(false)
					w.WriteHeader(204)
					return
				}
				http.NotFound(w, r)
			}))
			opt := RecoveryOptions{Socket: sock, ExpectedKiriVersion: "approved", Image: img, Name: name, ID: id, DedicatedTestNode: true, ConfirmRemove: scenario != "missing-confirm"}
			if scenario == "wrong-version" {
				opt.ExpectedKiriVersion = "different"
			}
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			report, err := RecoverPOC(ctx, opt)
			pass := scenario == "valid" || scenario == "already-absent"
			if (err == nil) != pass || report.Absent != pass || report.G0Passed {
				t.Fatalf("scenario=%s report=%+v err=%v", scenario, report, err)
			}
			want := int32(0)
			if scenario == "valid" || scenario == "remove-fails" {
				want = 2
			}
			if mutations.Load() != want {
				t.Fatalf("mutations=%d want=%d", mutations.Load(), want)
			}
		})
	}
}

func TestReportRequiresEverySelectedProbe(t *testing.T) {
	ids := []string{"P0-A", "P0-image", "P0-B-stream", "P0-C/E-basic", "P0-D-basic", "P0-F-basic", "P0-B-cleanup", "P0-B", "P0-G-timeout-cleanup", "P0-G-timeout", "P0-G-cancel-cleanup", "P0-G-cancel", "P0-G-background-cleanup", "P0-G-background"}
	var r POCReport
	r.finish()
	if r.AutomatedPass || r.G0Passed {
		t.Fatal("empty report passed")
	}
	for _, id := range ids {
		r.ok(id, "fixture")
	}
	r.finish()
	if !r.AutomatedPass || r.G0Passed {
		t.Fatal("basic report did not pass")
	}
	r.PressureRequested = true
	r.finish()
	if r.AutomatedPass {
		t.Fatal("pressure omitted")
	}
	for _, id := range []string{"P0-D-pressure-cleanup", "P0-D-cpu", "P0-D-pids", "P0-D-tmpfs", "P0-D-pressure"} {
		r.ok(id, "fixture")
	}
	r.finish()
	if !r.AutomatedPass || r.G0Passed {
		t.Fatal("complete report did not pass")
	}
	r.MemoryPressureRequested = true
	for _, id := range []string{"P0-D-memory-pressure", "P0-D-memory-pressure-cleanup", "P0-D-memory"} {
		r.ok(id, "fixture")
	}
	r.add("P0-D-swap", "PENDING", "fixture")
	r.finish()
	if r.AutomatedPass {
		t.Fatal("selected memory pressure accepted incomplete swap evidence")
	}
	r.ok("P0-D-swap", "fixture")
	r.finish()
	if r.AutomatedPass {
		t.Fatal("selected memory pressure accepted duplicate swap evidence")
	}
	r.Checks = r.Checks[:len(r.Checks)-2]
	r.ok("P0-D-swap", "fixture")
	r.finish()
	if !r.AutomatedPass || r.G0Passed {
		t.Fatal("complete memory pressure report did not pass")
	}
	r.ok("P0-D-cpu", "duplicate")
	r.finish()
	if r.AutomatedPass {
		t.Fatal("duplicate result passed")
	}
}
