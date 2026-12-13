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
		fmt.Println("sandbox-for-hulane v0.0.2-dev")
		return 0
	}
	if len(args) == 0 || (args[0] != "doctor" && args[0] != "poc") {
		fmt.Fprintln(os.Stderr, "usage: sbxctl version | doctor --socket /absolute/path | poc --socket /absolute/path --expect-kiri-version VERSION --image REPO@sha256:DIGEST --dedicated-test-node")
		return 2
	}
	f := flag.NewFlagSet(args[0], flag.ContinueOnError)
	socket := f.String("socket", "", "explicit Kiri Unix socket (direct path)")
	if args[0] == "poc" {
		version := f.String("expect-kiri-version", "", "exact approved KiriVersion")
		image := f.String("image", "", "approved locally available fixture image repo@sha256:digest")
		dedicated := f.Bool("dedicated-test-node", false, "acknowledge isolated disposable node and synthetic data only")
		if f.Parse(args[1:]) != nil || f.NArg() != 0 {
			return 2
		}
		sigctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		ctx, cancel := context.WithTimeout(sigctx, 3*time.Minute)
		defer cancel()
		report := kiri.RunPOC(ctx, kiri.POCOptions{Socket: *socket, ExpectedKiriVersion: *version, Image: *image, DedicatedTestNode: *dedicated, Announce: os.Stderr})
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
