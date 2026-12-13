// Package initproc provides a standalone Phase 0 Linux PID 1 and diagnostic.
package initproc

import (
	"fmt"
	"io"
)

const (
	idleMode  = ""
	probeMode = "--reap-probe"
	checkMode = "--check-idle"
	childMode = "--internal-probe-child"
)

type outcome struct {
	code   int
	stdout string
	stderr string
}

func refuse(reason string) outcome {
	return outcome{code: 1, stderr: reason}
}

// Run evaluates one fixed entry point. The caller must enforce the approved
// image and namespace, and recover the container when the state is uncertain.
func Run(args []string, stdout, stderr io.Writer) int {
	mode := idleMode
	if len(args) > 0 {
		if len(args) != 1 || (args[0] != probeMode && args[0] != checkMode && args[0] != childMode) {
			fmt.Fprintln(stderr, "E_USAGE")
			return 1
		}
		mode = args[0]
	}
	result := platformRun(mode)
	if result.stdout != "" {
		if n, err := fmt.Fprintln(stdout, result.stdout); err != nil || n != len(result.stdout)+1 {
			fmt.Fprintln(stderr, "E_OUTPUT")
			return 1
		}
	}
	if result.stderr != "" {
		fmt.Fprintln(stderr, result.stderr)
	}
	return result.code
}
