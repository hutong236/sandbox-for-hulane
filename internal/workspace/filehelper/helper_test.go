package filehelper

import (
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
)

func TestPathContract(t *testing.T) {
	for _, path := range []string{"report", "résumé/空.txt", strings.Repeat("a", 255), strings.Repeat(strings.Repeat("a", 255)+"/", 3) + strings.Repeat("b", 254) + "/c"} {
		_, err := splitPath(path)
		if err != nil {
			t.Fatalf("unexpected validation result for a %d-byte path: %v", len(path), err)
		}
	}
	for _, path := range []string{"", "/a", "a/", "a//b", ".", "a/../b", "a/./b", "a\x00b", "a\\b", "%61", ".hulane-temp", "a/.hulane-temp/b", strings.Repeat("é", 128), strings.Repeat(strings.Repeat("a", 255)+"/", 4) + "b", "\xff"} {
		if _, err := splitPath(path); err == nil {
			t.Errorf("accepted invalid path %q", path)
		}
	}
}

func TestCommandErrorsUseFixedProtocol(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{nil, "E_USAGE\n"},
		{[]string{"delete", "secret-marker"}, "E_USAGE\n"},
		{[]string{"write", "/secret-marker"}, "E_PATH\n"},
	} {
		var stdout, stderr bytes.Buffer
		exit := Run(tc.args, strings.NewReader("secret data"), &stdout, &stderr)
		if exit != 1 || stdout.Len() != 0 || stderr.String() != tc.want {
			t.Errorf("got exit %d, stdout %q, stderr %q; want exit 1, empty stdout and %q", exit, stdout.String(), stderr.String(), tc.want)
		}
	}
}

func TestOutputShortWriteFails(t *testing.T) {
	if err := writeOutput(shortWriter{}, []byte("hello")); !errors.Is(err, io.ErrShortWrite) {
		t.Fatalf("expected short write error, got %v", err)
	}
}

type shortWriter struct{}

func (shortWriter) Write(p []byte) (int, error) {
	return len(p) - 1, nil
}
