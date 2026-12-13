package kiri

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func unixServer(t *testing.T, h http.Handler) string {
	t.Helper()
	d, err := os.MkdirTemp("", "hulane-poc-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(d) })
	path := filepath.Join(d, "k.sock")
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	s := &http.Server{Handler: h}
	go s.Serve(l)
	t.Cleanup(func() { s.Close() })
	return path
}
func TestNegotiateAPI(t *testing.T) {
	for _, x := range []struct{ lo, hi, want string }{{"1.24", "1.47", "1.47"}, {"1.24", "1.99", "1.47"}, {"1.24", "1.42", "1.42"}, {"1.48", "1.49", ""}, {"1.24", "1.40", ""}, {"1.47", "1.42", ""}, {"n/a", "1.47", ""}} {
		got, e := NegotiateAPI(Identity{MinAPIVersion: x.lo, APIVersion: x.hi})
		if got != x.want || (e == nil) != (x.want != "") {
			t.Fatalf("%v got=%q err=%v", x, got, e)
		}
	}
}
func frame(kind byte, data []byte) []byte {
	h := make([]byte, 8)
	h[0] = kind
	binary.BigEndian.PutUint32(h[4:], uint32(len(data)))
	return append(h, data...)
}
func TestMuxExactAndTruncation(t *testing.T) {
	raw := append(frame(1, []byte{0, 255}), frame(2, []byte{1, 254})...)
	raw = append(raw, frame(1, []byte("xyz"))...)
	x, e := decodeMux(bytes.NewReader(raw), 5)
	if e != nil || !x.Truncated || !bytes.Equal(x.Stdout, []byte{0, 255, 'x'}) || !bytes.Equal(x.Stderr, []byte{1, 254}) {
		t.Fatalf("%+v %v", x, e)
	}
	for _, bad := range [][]byte{{1}, frame(3, nil), {1, 1, 0, 0, 0, 0, 0, 0}, {1, 0, 0, 0, 0, 0, 0, 1}, {1, 0, 0, 0, 0xff, 0xff, 0xff, 0xff}} {
		if _, e := decodeMux(bytes.NewReader(bad), 5); e == nil {
			t.Fatalf("bad frame accepted: %x", bad)
		}
	}
}
func TestExecUpgradeStdinAndExit(t *testing.T) {
	cid := strings.Repeat("a", 64)
	eid := strings.Repeat("b", 64)
	data := []byte{0, 255, 10, 254}
	path := unixServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1.47/containers/" + cid + "/exec":
			var req map[string]any
			if e := json.NewDecoder(r.Body).Decode(&req); e != nil || req["Tty"] != false || req["AttachStdin"] != true || req["User"] != "1000:1000" {
				w.WriteHeader(400)
				return
			}
			w.WriteHeader(201)
			json.NewEncoder(w).Encode(map[string]string{"Id": eid})
		case "/v1.47/exec/" + eid + "/start":
			io.Copy(io.Discard, r.Body)
			conn, bw, e := w.(http.Hijacker).Hijack()
			if e != nil {
				return
			}
			defer conn.Close()
			conn.SetDeadline(time.Now().Add(3 * time.Second))
			bw.WriteString("HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: tcp\r\n\r\n")
			bw.Flush()
			got, e := io.ReadAll(bw)
			if e != nil || !bytes.Equal(got, data) {
				return
			}
			conn.Write(frame(1, got))
			conn.Write(frame(2, []byte("err")))
		case "/v1.47/exec/" + eid + "/json":
			json.NewEncoder(w).Encode(map[string]any{"ID": eid, "ContainerID": cid, "Running": false, "ExitCode": 7})
		default:
			http.NotFound(w, r)
		}
	}))
	c, e := newClient(path, "1.47")
	if e != nil {
		t.Fatal(e)
	}
	defer c.close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	x, e := c.exec(ctx, cid, []string{"fixed-fixture"}, data)
	if e != nil || !x.Started || x.ExitCode != 7 || !bytes.Equal(x.Stdout, data) || string(x.Stderr) != "err" {
		t.Fatalf("%+v %v", x, e)
	}
}
func TestCleanupRefusesUnowned(t *testing.T) {
	cid := strings.Repeat("a", 64)
	run := strings.Repeat("b", 32)
	name := "hulane-poc-" + run
	var mutations atomic.Int32
	p := unixServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			mutations.Add(1)
			w.WriteHeader(204)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"Id": cid, "Name": "/" + name, "Config": map[string]any{"Labels": map[string]string{labelKey: "other"}}, "State": map[string]bool{"Running": true}})
	}))
	c, e := newClient(p, "1.47")
	if e != nil {
		t.Fatal(e)
	}
	defer c.close()
	if e = c.cleanup(name, run, cid); e == nil || mutations.Load() != 0 {
		t.Fatalf("cleanup: %v, mutations=%d", e, mutations.Load())
	}
}
func TestPOCInputAndWrongEngineNoWrites(t *testing.T) {
	if r := RunPOC(context.Background(), POCOptions{}); r.AutomatedPass || r.G0Passed {
		t.Fatalf("invalid input passed: %+v", r)
	}
	var mutations atomic.Int32
	p := unixServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			mutations.Add(1)
		}
		switch r.URL.Path {
		case "/_ping":
			w.Write([]byte("OK"))
		case "/version":
			w.Write([]byte(`{"KiriVersion":"different","ApiVersion":"1.47","MinAPIVersion":"1.24"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	r := RunPOC(context.Background(), POCOptions{Socket: p, Image: "fixture@sha256:" + strings.Repeat("a", 64), ExpectedKiriVersion: "approved", DedicatedTestNode: true})
	if r.AutomatedPass || r.G0Passed || mutations.Load() != 0 {
		t.Fatalf("wrong runtime accepted: %+v", r)
	}
}
func TestSocketReplacementRejected(t *testing.T) {
	p := unixServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("OK")) }))
	c, e := newClient(p, "1.47")
	if e != nil {
		t.Fatal(e)
	}
	defer c.close()
	if e = os.Rename(p, p+".old"); e != nil {
		t.Fatal(e)
	}
	l, e := net.Listen("unix", p)
	if e != nil {
		t.Fatal(e)
	}
	defer l.Close()
	if conn, e := c.dial(context.Background()); e == nil {
		conn.Close()
		t.Fatal("replacement socket accepted")
	}
}

func TestLifecyclePreStartGateAndCleanup(t *testing.T) {
	for _, unsafe := range []bool{false, true} {
		t.Run(map[bool]string{false: "valid", true: "unsafe"}[unsafe], func(t *testing.T) {
			cid := strings.Repeat("a", 64)
			image := "fixture@sha256:" + strings.Repeat("b", 64)
			imageID := "sha256:" + strings.Repeat("c", 64)
			// Each request is serial, but the server may run handlers on different threads.
			journalDir := privateTestJournal(t)
			var lock sync.Mutex
			var config map[string]any
			var name string
			var running, exists, started bool
			p := unixServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				lock.Lock()
				defer lock.Unlock()
				path := strings.TrimPrefix(r.URL.Path, "/v1.47")
				switch {
				case r.Method == "POST" && path == "/containers/create":
					if e := json.NewDecoder(r.Body).Decode(&config); e != nil {
						w.WriteHeader(400)
						return
					}
					name = r.URL.Query().Get("name")
					readLifecycleStage(t, journalDir, name, stageCreateUncertain)
					exists = true
					w.WriteHeader(201)
					json.NewEncoder(w).Encode(map[string]any{"Id": cid, "Warnings": []string{}})
				case r.Method == "GET" && strings.HasPrefix(path, "/containers/") && strings.HasSuffix(path, "/json"):
					if !exists {
						http.NotFound(w, r)
						return
					}
					host := config["HostConfig"].(map[string]any)
					if unsafe {
						host["ReadonlyRootfs"] = false
					}
					json.NewEncoder(w).Encode(map[string]any{"Id": cid, "Image": imageID, "Name": "/" + name, "Config": config, "HostConfig": host, "State": map[string]bool{"Running": running}})
				case r.Method == "POST" && path == "/containers/"+cid+"/start":
					readLifecycleStage(t, journalDir, name, stageCreated)
					started = true
					running = true
					w.WriteHeader(204)
				case r.Method == "POST" && path == "/containers/"+cid+"/kill":
					running = false
					w.WriteHeader(204)
				case r.Method == "DELETE" && path == "/containers/"+cid:
					readLifecycleStage(t, journalDir, name, stageCleanupPending)
					exists = false
					w.WriteHeader(204)
				default:
					http.NotFound(w, r)
				}
			}))
			c, e := newClient(p, "1.47")
			if e != nil {
				t.Fatal(e)
			}
			defer c.close()
			report := POCReport{ImageID: imageID}
			called := false
			e = c.withContainer(context.Background(), POCOptions{Image: image, Socket: p, ExpectedKiriVersion: "approved", JournalDir: journalDir, NodeID: "test-node"}, &report, "test", func(_ context.Context, id string) error {
				called = true
				if id != cid {
					return errors.New("wrong ID")
				}
				return nil
			})
			lock.Lock()
			defer lock.Unlock()
			if (e != nil) != unsafe || called == unsafe || started == unsafe || exists {
				t.Fatalf("unsafe=%t err=%v called=%t started=%t exists=%t", unsafe, e, called, started, exists)
			}
		})
	}
}

func TestExecDeadlineAfterUpgrade(t *testing.T) {
	id := strings.Repeat("e", 64)
	p := unixServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1.47/exec/"+id+"/start" {
			http.NotFound(w, r)
			return
		}
		io.Copy(io.Discard, r.Body)
		conn, bw, e := w.(http.Hijacker).Hijack()
		if e != nil {
			return
		}
		defer conn.Close()
		conn.SetDeadline(time.Now().Add(3 * time.Second))
		bw.WriteString("HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: tcp\r\n\r\n")
		bw.Flush()
		io.Copy(io.Discard, bw)
	}))
	c, e := newClient(p, "1.47")
	if e != nil {
		t.Fatal(e)
	}
	defer c.close()
	ctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
	defer cancel()
	r, e := c.execStream(ctx, id, nil)
	if !r.Started || e == nil || ctx.Err() != context.DeadlineExceeded {
		t.Fatalf("%+v err=%v ctx=%v", r, e, ctx.Err())
	}
}

func privateTestJournal(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "intents")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	return dir
}

func readLifecycleStage(t *testing.T, dir, name string, want intentStage) {
	t.Helper()
	run := strings.TrimPrefix(name, "hulane-poc-")
	data, err := os.ReadFile(filepath.Join(dir, run+".json"))
	if err != nil {
		t.Error(err)
		return
	}
	var record pocIntent
	if err := json.Unmarshal(data, &record); err != nil || record.Stage != want {
		t.Errorf("expected persisted %s before runtime mutation; got %s, %v", want, record.Stage, err)
	}
}
