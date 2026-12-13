package initproc

import (
	"fmt"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"
)

func TestParseStatReadsPastSpacesAndParenthesesInComm(t *testing.T) {
	raw := statLine(5, "diagnostic ) weird\nname", "S", 1, 5, 37)
	process, err := parseStat([]byte(raw), 5)
	if err != nil || process.parent != 1 || process.session != 5 || process.start != 37 {
		t.Fatalf("unexpected identity: %+v (%v)", process, err)
	}
	for _, raw := range []string{"5 (broken", statLine(7, "wrong pid", "R", 1, 5, 40), statLine(5, "zombie", "Z", 1, 5, 42), statLine(5, "wrong session", "R", 1, -1, 40), statLine(5, "bad start", "R", 1, 5, 0)} {
		if _, err := parseStat([]byte(raw), 5); err == nil {
			t.Errorf("accepted malformed or non-live stat %q", raw)
		}
	}
}

func TestIdleVerificationRejectsIncompleteOrBusyProc(t *testing.T) {
	testProc := func() fstest.MapFS {
		return fstest.MapFS{
			"1/stat": {Data: []byte(statLine(1, "init", "S", 0, 1, 1))},
			"5/stat": {Data: []byte(statLine(5, "diagnostic", "R", 1, 5, 37))},
		}
	}
	if err := checkIdle(testProc(), 5); err != nil {
		t.Fatalf("verified baseline: %v", err)
	}
	for _, tc := range []struct {
		name  string
		alter func(fstest.MapFS)
	}{
		{"PID1 missing", func(proc fstest.MapFS) { delete(proc, "1/stat") }},
		{"self missing", func(proc fstest.MapFS) { delete(proc, "5/stat") }},
		{"self stat unavailable", func(proc fstest.MapFS) { proc["5"] = &fstest.MapFile{Mode: fs.ModeDir}; delete(proc, "5/stat") }},
		{"noncanonical PID", func(proc fstest.MapFS) { proc["05/stat"] = &fstest.MapFile{} }},
		{"additional process", func(proc fstest.MapFS) { proc["7/stat"] = &fstest.MapFile{} }},
		{"truncated stat", func(proc fstest.MapFS) { proc["5/stat"].Data = []byte("5 (partial) S 1") }},
		{"oversize stat", func(proc fstest.MapFS) { proc["5/stat"].Data = []byte(strings.Repeat("x", 4097)) }},
		{"unexpected parent", func(proc fstest.MapFS) { proc["5/stat"].Data = []byte(statLine(5, "diagnostic", "R", 9, 5, 37)) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			proc := testProc()
			tc.alter(proc)
			if err := checkIdle(proc, 5); err == nil {
				t.Fatal("invalid or busy procfs was classified as idle")
			}
		})
	}
}

func TestIdleVerificationRejectsPIDReuseBetweenObservations(t *testing.T) {
	proc := &changedProc{MapFS: fstest.MapFS{
		"1/stat": {Data: []byte(statLine(1, "init", "S", 0, 1, 1))},
		"5/stat": {Data: []byte(statLine(5, "diagnostic", "R", 1, 5, 37))},
	}}
	if err := checkIdle(proc, 5); err == nil {
		t.Fatal("reused PID accepted as idle")
	}
}

type changedProc struct {
	fstest.MapFS
	reads int
}

func (proc *changedProc) Open(name string) (fs.File, error) {
	if name == "5/stat" {
		proc.reads++
		if proc.reads > 1 {
			proc.MapFS[name] = &fstest.MapFile{Data: []byte(statLine(5, "replacement", "R", 1, 5, 50))}
		}
	}
	return proc.MapFS.Open(name)
}

func statLine(pid int, comm, state string, parent, session int, start uint64) string {
	return fmt.Sprintf("%d (%s) %s %d 5 %d%s %d 0 0\n", pid, comm, state, parent, session, strings.Repeat(" 0", 15), start)
}

func TestPIDOneConfirmationRejectsLiveUnrelatedNamespaceProcess(t *testing.T) {
	proc := fstest.MapFS{
		"1/stat": {Data: []byte(statLine(1, "init", "S", 0, 1, 1))},
	}
	for _, ok := range []outcome{{}, {stdout: "reap-ok"}} {
		if result := confirmPIDOne(proc, ok); result != ok {
			t.Fatalf("expected clean namespace to preserve result, got %+v", result)
		}
		proc["19/stat"] = &fstest.MapFile{Data: []byte(statLine(19, "independent", "S", 0, 19, 50))}
		if result := confirmPIDOne(proc, ok); result.code != 1 || result.stdout != "" || result.stderr != "E_RESIDUAL" {
			t.Fatalf("unexpected remaining namespace process reported as success: %+v", result)
		}
		delete(proc, "19/stat")
	}
}

func TestIdleVerificationAcceptsSessionLeaderOutsideNamespace(t *testing.T) {
	proc := fstest.MapFS{
		"1/stat": {Data: []byte(statLine(1, "init", "S", 0, 0, 1))},
		"5/stat": {Data: []byte(statLine(5, "diagnostic", "R", 0, 0, 37))},
	}
	if err := checkIdle(proc, 5); err != nil {
		t.Fatalf("valid zero session should be retained in the snapshot: %v", err)
	}
}
