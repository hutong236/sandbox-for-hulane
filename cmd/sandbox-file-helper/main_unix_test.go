//go:build unix

package main

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
	"testing"
)

func TestClosedStdoutReturnsWriteError(t *testing.T) {
	if os.Getenv("HULANE_TEST_CLOSED_STDOUT") == "1" {
		if _, err := os.Stdout.Write([]byte("written\n")); errors.Is(err, syscall.EPIPE) {
			os.Exit(2)
		}
		os.Exit(99)
	}
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	reader.Close()
	defer writer.Close()
	cmd := exec.Command(os.Args[0], "-test.run=^TestClosedStdoutReturnsWriteError$")
	cmd.Env = append(os.Environ(), "HULANE_TEST_CLOSED_STDOUT=1")
	cmd.Stdout = writer
	err = cmd.Run()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 2 {
		t.Fatalf("want status 2 from explicit EPIPE handling, got %v", err)
	}
}
