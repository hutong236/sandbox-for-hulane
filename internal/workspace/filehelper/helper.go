// Package filehelper implements the standalone Phase 0 file helper protocol.
package filehelper

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
)

const (
	workspace  = "/workspace"
	maxBytes   = 16 * 1024 * 1024
	tempPrefix = ".hulane-"
)

type protocolError string

func (e protocolError) Error() string { return string(e) }

const (
	errUsage       protocolError = "E_USAGE"
	errPath        protocolError = "E_PATH"
	errUnsafe      protocolError = "E_UNSAFE"
	errMissing     protocolError = "E_NOT_FOUND"
	errLimit       protocolError = "E_LIMIT"
	errChanged     protocolError = "E_CHANGED"
	errIO          protocolError = "E_IO"
	errUnsupported protocolError = "E_UNSUPPORTED"
	errCommitted   protocolError = "E_COMMITTED"
)

// Run runs one operation against the fixed workspace. The caller must
// serialize access, ensure there are no other workspace writers, and enforce
// an external deadline. Exit 2 means a write was committed before a failure.
func Run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	return runAt(workspace, args, stdin, stdout, stderr)
}

func runAt(root string, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) != 2 || (args[0] != "read" && args[0] != "write") {
		return reportError(stderr, errUsage)
	}
	parts, err := splitPath(args[1])
	if err != nil {
		return reportError(stderr, err)
	}
	data, err := operate(root, args[0], parts, stdin)
	if err != nil {
		return reportError(stderr, err)
	}
	if args[0] == "write" {
		if err := writeOutput(stdout, []byte("written\n")); err != nil {
			return reportError(stderr, errCommitted)
		}
	} else if err := writeOutput(stdout, data); err != nil {
		return reportError(stderr, errIO)
	}
	return 0
}

func reportError(w io.Writer, err error) int {
	var code protocolError
	if !errors.As(err, &code) {
		code = errIO
	}
	fmt.Fprintln(w, code)
	if code == errCommitted {
		return 2
	}
	return 1
}

func splitPath(path string) ([]string, error) {
	if len(path) == 0 || len(path) > 1024 || !utf8.ValidString(path) || strings.ContainsAny(path, "\x00\\%") {
		return nil, errPath
	}
	parts := strings.Split(path, "/")
	for _, part := range parts {
		if len(part) == 0 || len(part) > 255 || part == "." || part == ".." || strings.HasPrefix(part, tempPrefix) {
			return nil, errPath
		}
	}
	return parts, nil
}

func writeOutput(w io.Writer, data []byte) error {
	if len(data) == 0 {
		return nil
	}
	n, err := w.Write(data)
	if err == nil && n != len(data) {
		return io.ErrShortWrite
	}
	return err
}
