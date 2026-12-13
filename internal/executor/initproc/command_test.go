package initproc

import (
	"bytes"
	"testing"
)

func TestUnexpectedArgumentsAreRejected(t *testing.T) {
	var out, stderr bytes.Buffer
	if code := Run([]string{"--", "/invalid/program"}, &out, &stderr); code != 1 || out.Len() != 0 || stderr.String() != "E_USAGE\n" {
		t.Fatalf("got code %d, stdout %q, stderr %q", code, out.String(), stderr.String())
	}
}

func TestOrdinaryProcessCannotStartPIDOneMode(t *testing.T) {
	var out, stderr bytes.Buffer
	if code := Run(nil, &out, &stderr); code != 1 || out.Len() != 0 {
		t.Fatalf("got code %d, stdout %q, stderr %q", code, out.String(), stderr.String())
	}
	if stderr.String() != "E_IDENTITY\n" && stderr.String() != "E_UNSUPPORTED\n" {
		t.Fatalf("unexpected failure reason %q", stderr.String())
	}
}
