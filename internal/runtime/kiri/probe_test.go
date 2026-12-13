package kiri

import (
	"context"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

func mockSocket(t *testing.T, version string) string {
	t.Helper()
	d, e := os.MkdirTemp("", "sbox-")
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { os.RemoveAll(d) })
	p := filepath.Join(d, "k.sock")
	l, e := net.Listen("unix", p)
	if e != nil {
		t.Fatal(e)
	}
	s := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/_ping":
			w.Write([]byte("OK"))
		case "/version":
			w.Write([]byte(version))
		default:
			http.NotFound(w, r)
		}
	})}
	go s.Serve(l)
	t.Cleanup(func() { s.Close() })
	return p
}
func TestProbe(t *testing.T) {
	p := mockSocket(t, `{"KiriVersion":"test","ApiVersion":"1.47","MinAPIVersion":"1.24"}`)
	id, e := ProbeIdentity(context.Background(), p)
	if e != nil || id.KiriVersion != "test" {
		t.Fatalf("%+v %v", id, e)
	}
}
func TestRejectDocker(t *testing.T) {
	p := mockSocket(t, `{"Version":"27.5.1","ApiVersion":"1.47","MinAPIVersion":"1.24"}`)
	if _, e := ProbeIdentity(context.Background(), p); e == nil {
		t.Fatal("wrong engine accepted")
	}
}
func TestRejectImplicitSocket(t *testing.T) {
	if _, e := ProbeIdentity(context.Background(), ""); e == nil {
		t.Fatal("implicit socket accepted")
	}
}
