package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"github.com/hutong236/sandbox-for-hulane/internal/runtime/kiri"
	"os"
	"time"
)

func run(args []string) int {
	if len(args) == 1 && args[0] == "version" {
		fmt.Println("sandbox-for-hulane v0.0.1-dev")
		return 0
	}
	if len(args) == 0 || args[0] != "doctor" {
		fmt.Fprintln(os.Stderr, "usage: sbxctl version | doctor --socket /absolute/path")
		return 2
	}
	f := flag.NewFlagSet("doctor", flag.ContinueOnError)
	socket := f.String("socket", "", "explicit Kiri Unix socket")
	if f.Parse(args[1:]) != nil || f.NArg() != 0 {
		return 2
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	id, err := kiri.ProbeIdentity(ctx, *socket)
	result := map[string]any{"ready": false, "isolation_verified": false, "identity_verified": err == nil, "identity": id, "reason": "Phase 0 behavioral probes not implemented"}
	if err != nil {
		result["reason"] = err.Error()
	}
	if err := json.NewEncoder(os.Stdout).Encode(result); err != nil {
		return 2
	}
	return 1
}
func main() { os.Exit(run(os.Args[1:])) }
