//go:build darwin || linux

package kiri

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestIntentIsDurableAcrossReopenAndExclusive(t *testing.T) {
	dir := privateTestJournal(t)
	run := strings.Repeat("1", 32)
	record := testIntent(run)
	journal := mustOpenIntent(t, dir, run)
	if err := journal.begin(record); err != nil {
		t.Fatal(err)
	}
	if err := journal.advance(&record, stageCreateUncertain, ""); err != nil {
		t.Fatal(err)
	}
	if second, err := openIntentJournal(dir, run); err == nil {
		second.close()
		t.Fatal("simultaneous recovery lock acquired")
	}
	journal.close()

	next := mustOpenIntent(t, dir, run)
	defer next.close()
	found, err := next.load()
	if err != nil || found.Stage != stageCreateUncertain || found.ID != "" {
		t.Fatalf("loaded stage=%s and id=%s, error=%v", found.Stage, found.ID, err)
	}
	if err := next.advance(&found, stageAbsentVerified, ""); err == nil {
		t.Fatal("uncertain create transitioned directly to verified absence")
	}
	id := strings.Repeat("4", 64)
	if err := next.advance(&found, stageCleanupPending, id); err != nil {
		t.Fatal(err)
	}
	if err := next.advance(&found, stageAbsentVerified, id); err != nil {
		t.Fatal(err)
	}
	if err := next.begin(record); err == nil {
		t.Fatal("created a second journal over the existing tombstone")
	}
	info, err := os.Stat(filepath.Join(dir, run+".json"))
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("unsafe journal mode: %v, %v", info, err)
	}
}

func TestIntentFilesRejectInvalidStorageOrSchema(t *testing.T) {
	run := strings.Repeat("2", 32)
	dir := privateTestJournal(t)
	public := filepath.Join(dir, "public")
	if err := os.Mkdir(public, 0755); err != nil {
		t.Fatal(err)
	}
	if journal, err := openIntentJournal(public, run); err == nil {
		journal.close()
		t.Fatal("opened a nonprivate directory")
	}
	alias := filepath.Join(dir, "alias")
	if err := os.Symlink(public, alias); err != nil {
		t.Fatal(err)
	}
	if journal, err := openIntentJournal(alias, run); err == nil {
		journal.close()
		t.Fatal("opened a directory through a symlink")
	}

	journal := mustOpenIntent(t, dir, run)
	defer journal.close()
	path := filepath.Join(dir, run+".json")
	for _, data := range []string{"{}", strings.Repeat("x", 16385), `{"schema":1,"schema":1}`} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := journal.load(); err == nil {
			t.Fatal("loaded invalid, oversize or ambiguous journal")
		}
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("synthetic-target", path); err != nil {
		t.Fatal(err)
	}
	if _, err := journal.load(); err == nil || errors.Is(err, os.ErrNotExist) {
		t.Fatalf("symlink presented as valid or absent journal: %v", err)
	}
}

func TestPOCDoesNotCreateWithoutDurableJournal(t *testing.T) {
	var requestCount atomic.Int32
	sock := unixServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestCount.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	client, err := newClient(sock, "1.47")
	if err != nil {
		t.Fatal(err)
	}
	defer client.close()

	report := POCReport{ImageID: "sha256:" + strings.Repeat("c", 64)}
	opt := POCOptions{Image: testImage(), Socket: sock, ExpectedKiriVersion: "approved", JournalDir: filepath.Join(t.TempDir(), "missing"), NodeID: "test-node"}
	err = client.withContainer(context.Background(), opt, &report, "synthetic", func(context.Context, string) error {
		t.Fatal("body executed without durable journal")
		return nil
	})
	if err == nil || requestCount.Load() != 0 {
		t.Fatalf("err=%v, requests=%d", err, requestCount.Load())
	}
}

func testIntent(run string) pocIntent {
	return newPOCIntent(POCOptions{
		NodeID: "test-node", Socket: "/synthetic/kiri.sock", ExpectedKiriVersion: "approved", Image: testImage(),
	}, run, "sha256:"+strings.Repeat("c", 64), "1.47")
}

func testImage() string {
	return "fixture@sha256:" + strings.Repeat("b", 64)
}

func mustOpenIntent(t *testing.T, dir, run string) *intentJournal {
	t.Helper()
	j, err := openIntentJournal(dir, run)
	if err != nil {
		t.Fatal(err)
	}
	return j
}

func TestJournalRecoveryKeepsUnknownThenOnlyRemovesExactLateObject(t *testing.T) {
	dir := privateTestJournal(t)
	run := strings.Repeat("6", 32)
	id := strings.Repeat("7", 64)
	record := testIntent(run)
	var present, wrongOwner, failDelete atomic.Bool
	var removes, unexpected atomic.Int32
	socket := unixServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == "GET" && r.URL.Path == "/_ping":
			w.Write([]byte("OK"))
		case r.Method == "GET" && r.URL.Path == "/version":
			w.Write([]byte(`{"KiriVersion":"approved","ApiVersion":"1.47","MinAPIVersion":"1.24"}`))
		case r.Method == "GET" && (r.URL.Path == "/v1.47/containers/hulane-poc-"+run+"/json" || r.URL.Path == "/v1.47/containers/"+id+"/json"):
			if !present.Load() {
				http.NotFound(w, r)
				return
			}
			node := "test-node"
			if wrongOwner.Load() {
				node = "different-node"
			}
			response := containerInspect{ID: id, Name: "/hulane-poc-" + run, Image: "sha256:" + strings.Repeat("c", 64)}
			stopped := false
			response.State.Running = &stopped
			response.Config.Image = testImage()
			response.Config.Labels = map[string]string{labelKey: run, nodeLabelKey: node}
			json.NewEncoder(w).Encode(response)
		case r.Method == "DELETE" && r.URL.Path == "/v1.47/containers/"+id:
			p := readTestIntent(t, dir, run)
			if p.Stage != stageCleanupPending || p.ID != id || r.URL.Query().Get("v") != "false" {
				t.Errorf("unexpected pre-delete intent or volume option: %+v, %s", p, r.URL.RawQuery)
			}
			removes.Add(1)
			if failDelete.Load() {
				w.WriteHeader(500)
				return
			}
			present.Store(false)
			w.WriteHeader(204)
		default:
			unexpected.Add(1)
			w.WriteHeader(400)
		}
	}))
	record.Socket = socket
	journal := mustOpenIntent(t, dir, run)
	if err := journal.begin(record); err != nil {
		t.Fatal(err)
	}
	if err := journal.advance(&record, stageCreateUncertain, ""); err != nil {
		t.Fatal(err)
	}
	journal.close()
	opt := RecoveryOptions{
		Socket: socket, ExpectedKiriVersion: "approved", Image: testImage(), JournalDir: dir,
		JournalRun: run, NodeID: "test-node", DedicatedTestNode: true, ConfirmRemove: true,
	}
	if r, err := RecoverPOC(context.Background(), opt); !errors.Is(err, errAmbiguous) || r.Absent ||
		r.Intent == nil || r.Intent.Stage != stageCreateUncertain || removes.Load() != 0 {
		t.Fatalf("early absence was not ambiguous: %+v, %v", r, err)
	}
	present.Store(true)
	wrongOwner.Store(true)
	if r, err := RecoverPOC(context.Background(), opt); err == nil || r.Absent || removes.Load() != 0 {
		t.Fatalf("foreign object accepted: %+v, %v", r, err)
	}
	wrongOwner.Store(false)
	wrongNode := opt
	wrongNode.NodeID = "wrong-node"
	if r, err := RecoverPOC(context.Background(), wrongNode); err == nil || r.Absent || removes.Load() != 0 {
		t.Fatalf("foreign node accepted: %+v, %v", r, err)
	}
	legacy := RecoveryOptions{Socket: socket, ExpectedKiriVersion: opt.ExpectedKiriVersion, Image: opt.Image, Name: record.Name, ID: id, DedicatedTestNode: true, ConfirmRemove: true}
	if r, err := RecoverPOC(context.Background(), legacy); err == nil || r.Absent || removes.Load() != 0 {
		t.Fatalf("journal-backed container accepted by legacy recovery: %+v, %v", r, err)
	}
	failDelete.Store(true)
	if r, err := RecoverPOC(context.Background(), opt); err == nil || r.Absent || r.Intent.Stage != stageCleanupPending || r.ID != id {
		t.Fatalf("failed cleanup lost pending state: %+v, %v", r, err)
	}
	failDelete.Store(false)
	for range 2 {
		r, err := RecoverPOC(context.Background(), opt)
		if err != nil || !r.Absent || r.Intent.Stage != stageAbsentVerified || r.ID != id || r.G0Passed {
			t.Fatalf("unexpected recovery result: %+v, %v", r, err)
		}
	}
	if removes.Load() != 2 || unexpected.Load() != 0 {
		t.Errorf("wanted exactly two attempts against the original ID and no other requests, got %d and %d", removes.Load(), unexpected.Load())
	}
}

func TestCreateResultCannotStartIfItsIntentCannotBeSaved(t *testing.T) {
	dir := privateTestJournal(t)
	var writesAfterCreate atomic.Int32
	var createCalls atomic.Int32
	socket := unixServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" && r.URL.Path == "/v1.47/containers/create" {
			createCalls.Add(1)
			run := strings.TrimPrefix(r.URL.Query().Get("name"), "hulane-poc-")
			if p := readTestIntent(t, dir, run); p.Stage != stageCreateUncertain {
				t.Errorf("create request preceded durable uncertain stage: %+v", p)
			}
			if err := os.Chmod(dir, 0755); err != nil {
				t.Error(err)
			}
			w.WriteHeader(201)
			w.Write([]byte(`{"Id":"` + strings.Repeat("a", 64) + `","Warnings":[]}`))
			return
		}
		if r.Method != "GET" {
			writesAfterCreate.Add(1)
		}
		http.NotFound(w, r)
	}))
	client, err := newClient(socket, "1.47")
	if err != nil {
		t.Fatal(err)
	}
	defer client.close()
	report := POCReport{ImageID: "sha256:" + strings.Repeat("c", 64)}
	opt := POCOptions{Image: testImage(), Socket: socket, ExpectedKiriVersion: "approved", JournalDir: dir, NodeID: "test-node"}
	err = client.withContainer(context.Background(), opt, &report, "synthetic", func(context.Context, string) error {
		return errors.New("unexpected execution")
	})
	if err == nil || createCalls.Load() != 1 || writesAfterCreate.Load() != 0 ||
		len(report.Intents) != 1 || report.Intents[0].Stage != stageCreateUncertain {
		t.Fatalf("err=%v creates=%d later writes=%d journal summary=%v", err, createCalls.Load(), writesAfterCreate.Load(), report.Intents)
	}
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if p := readTestIntent(t, dir, report.Intents[0].Run); p.Stage != stageCreateUncertain {
		t.Errorf("lost the independently readable uncertain intent: %+v", p)
	}
}

func readTestIntent(t *testing.T, dir, run string) pocIntent {
	t.Helper()
	var p pocIntent
	data, err := os.ReadFile(filepath.Join(dir, run+".json"))
	if err != nil {
		t.Error(err)
	} else if err := json.Unmarshal(data, &p); err != nil {
		t.Error(err)
	}
	return p
}

func TestPendingRecoveryMustRevalidateDurabilityBeforeRuntimeMutation(t *testing.T) {
	dir := privateTestJournal(t)
	run := strings.Repeat("8", 32)
	id := strings.Repeat("9", 64)
	var requests atomic.Int32
	socket := unixServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.WriteHeader(500)
	}))
	c, err := newClient(socket, "1.47")
	if err != nil {
		t.Fatal(err)
	}
	defer c.close()
	journal := mustOpenIntent(t, dir, run)
	defer journal.close()
	p := testIntent(run)
	for _, err := range []error{journal.begin(p), journal.advance(&p, stageCreateUncertain, ""), journal.advance(&p, stageCleanupPending, id)} {
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := journal.dir.Close(); err != nil {
		t.Fatal(err)
	}
	if err := c.reconcileIntent(context.Background(), journal, &p); !errors.Is(err, errJournal) || requests.Load() != 0 {
		t.Fatalf("unverified checkpoint reached runtime: error=%v requests=%d", err, requests.Load())
	}
}

func TestReplacingLockNameInvalidatesOldJournalHandle(t *testing.T) {
	dir := privateTestJournal(t)
	run := strings.Repeat("3", 32)
	p := testIntent(run)
	journal := mustOpenIntent(t, dir, run)
	defer journal.close()
	if err := journal.begin(p); err != nil {
		t.Fatal(err)
	}
	lockName := filepath.Join(dir, run+".lock")
	if err := os.Rename(lockName, filepath.Join(dir, "retained")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(lockName, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := journal.advance(&p, stageCreateUncertain, ""); !errors.Is(err, errJournal) {
		t.Fatalf("old lock permitted another journal write: %v", err)
	}
	if got := readTestIntent(t, dir, run); got.Stage != stagePrepared {
		t.Fatalf("journal advanced unexpectedly: %s", got.Stage)
	}
}
