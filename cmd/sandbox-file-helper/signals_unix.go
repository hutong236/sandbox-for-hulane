//go:build unix

package main

import (
	"os/signal"
	"syscall"
)

func init() {
	// Preserve the protocol exit status when a caller closes a pipe.
	signal.Ignore(syscall.SIGPIPE)
}
