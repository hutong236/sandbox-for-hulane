package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/hutong236/sandbox-for-hulane/internal/runtime/kiri"
)

func run(args []string) int {
	if len(args) == 1 && args[0] == "version" {
		fmt.Println("sandbox-for-hulane v0.0.3-dev")
		return 0
	}
	if len(args) == 0 || (args[0] != "doctor" && args[0] != "poc" && args[0] != "poc-recover") {
		fmt.Fprintln(os.Stderr, "usage: sbxctl version | doctor --socket /absolute/path | poc --help | poc-recover --help")
		return 2
	}
	f := flag.NewFlagSet(args[0], flag.ContinueOnError)
	socket := f.String("socket", "", "explicit Kiri Unix socket (direct path)")
	if args[0] == "poc-recover" {
		version := f.String("expect-kiri-version", "", "exact original approved KiriVersion")
		image := f.String("image", "", "exact original approved fixture digest")
		name := f.String("name", "", "exact original POC container name")
		id := f.String("id", "", "full original container ID for a legacy POC")
		journalDir := f.String("journal-dir", "", "absolute path of the original private POC journal")
		journalRun := f.String("journal-run", "", "exact original journal run ID")
		node := f.String("node-id", "", "same dedicated node ID used during the POC")
		dedicated := f.Bool("dedicated-test-node", false, "acknowledge original dedicated node")
		confirm := f.Bool("confirm-remove", false, "explicitly authorize removal of this exact POC object")
		if f.Parse(args[1:]) != nil || f.NArg() != 0 {
			return 2
		}
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		report, err := kiri.RecoverPOC(ctx, kiri.RecoveryOptions{Socket: *socket, ExpectedKiriVersion: *version, Image: *image, Name: *name, ID: *id, JournalDir: *journalDir, JournalRun: *journalRun, NodeID: *node, DedicatedTestNode: *dedicated, ConfirmRemove: *confirm})
		if e := json.NewEncoder(os.Stdout).Encode(report); e != nil {
			return 2
		}
		if err != nil {
			return 1
		}
		return 0
	}
	if args[0] == "poc" {
		version := f.String("expect-kiri-version", "", "exact approved KiriVersion")
		image := f.String("image", "", "approved locally available fixture image repo@sha256:digest")
		dedicated := f.Bool("dedicated-test-node", false, "acknowledge isolated disposable node and synthetic data only")
		memoryPressure := f.Bool("memory-pressure", false, "opt in to the bounded memory and swap probe on an approved node")
		confirmMemoryWatchdog := f.Bool("confirm-memory-watchdog", false, "confirm a separate host watchdog and approved memory budget")
		pressure := f.Bool("pressure", false, "opt in to bounded CPU/PID/tmpfs pressure on dedicated node")
		journalDir := f.String("journal-dir", "", "absolute path of an existing private 0700 POC journal directory")
		node := f.String("node-id", "", "stable dedicated node ID for this runtime")
		if f.Parse(args[1:]) != nil || f.NArg() != 0 {
			return 2
		}
		sigctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		ctx, cancel := context.WithTimeout(sigctx, 5*time.Minute)
		defer cancel()
		report := kiri.RunPOC(ctx, kiri.POCOptions{
			Socket: *socket, ExpectedKiriVersion: *version, Image: *image,
			DedicatedTestNode: *dedicated, JournalDir: *journalDir, NodeID: *node,
			Pressure: *pressure, MemoryPressure: *memoryPressure,
			ConfirmMemoryWatchdog: *confirmMemoryWatchdog, Announce: os.Stderr,
		})
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(report); err != nil {
			return 2
		}
		// 0 means the automatic subset passed, not G0. G0 is always false here.
		if report.AutomatedPass {
			return 0
		}
		return 1
	}
	if f.Parse(args[1:]) != nil || f.NArg() != 0 {
		return 2
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	id, err := kiri.ProbeIdentity(ctx, *socket)
	result := map[string]any{"ready": false, "isolation_verified": false, "identity_verified": err == nil, "identity": id, "reason": "G0 real-environment sign-off required"}
	if err != nil {
		result["reason"] = err.Error()
	} else {
		result["negotiated_api"], _ = kiri.NegotiateAPI(id)
	}
	if err := json.NewEncoder(os.Stdout).Encode(result); err != nil {
		return 2
	}
	return 1
}
func main() { os.Exit(run(os.Args[1:])) }
