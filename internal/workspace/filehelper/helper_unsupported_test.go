//go:build !linux

package filehelper

import (
	"bytes"
	"strings"
	"testing"
)

func TestValidOperationsFailClosedOutsideLinux(t *testing.T) {
	for _, op := range []string{"read", "write"} {
		var stdout, stderr bytes.Buffer
		exit := runAt(t.TempDir(), []string{op, "report"}, strings.NewReader("data"), &stdout, &stderr)
		if exit != 1 || stdout.Len() != 0 || stderr.String() != "E_UNSUPPORTED\n" {
			t.Fatalf("%s returned %d, %q, %q", op, exit, stdout.String(), stderr.String())
		}
	}
}
