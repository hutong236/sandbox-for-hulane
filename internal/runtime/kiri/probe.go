// Package kiri implements the Phase 0 read-only identity probe. No mutation endpoints exist here yet.
package kiri

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

type Identity struct {
	KiriVersion   string `json:"KiriVersion"`
	APIVersion    string `json:"ApiVersion"`
	MinAPIVersion string `json:"MinAPIVersion"`
}

// ProbeIdentity uses only an explicitly chosen Unix socket. Identity is not a security attestation.
func ProbeIdentity(ctx context.Context, socket string) (Identity, error) {
	var id Identity
	if !filepath.IsAbs(socket) {
		return id, errors.New("explicit absolute Kiri Unix socket required")
	}
	fi, err := os.Stat(socket)
	if err != nil || fi.Mode()&os.ModeSocket == 0 {
		return id, errors.New("Kiri socket unavailable or not a socket")
	}
	tr := &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{Timeout: 3 * time.Second}).DialContext(ctx, "unix", socket)
	}, DisableKeepAlives: true}
	defer tr.CloseIdleConnections()
	c := &http.Client{Transport: tr, Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return errors.New("redirect rejected") }}
	get := func(path string) ([]byte, error) {
		req, e := http.NewRequestWithContext(ctx, http.MethodGet, "http://kiri"+path, nil)
		if e != nil {
			return nil, e
		}
		res, e := c.Do(req)
		if e != nil {
			return nil, errors.New("runtime request failed")
		}
		defer res.Body.Close()
		if res.StatusCode != http.StatusOK {
			return nil, errors.New("runtime returned non-200")
		}
		b, e := io.ReadAll(io.LimitReader(res.Body, 65537))
		if e != nil || len(b) > 65536 {
			return nil, errors.New("invalid runtime response")
		}
		return b, nil
	}
	ping, err := get("/_ping")
	if err != nil || string(ping) != "OK" {
		return id, errors.New("runtime ping failed")
	}
	b, err := get("/version")
	if err != nil {
		return id, err
	}
	if json.Unmarshal(b, &id) != nil || id.KiriVersion == "" || id.APIVersion == "" || id.MinAPIVersion == "" {
		return Identity{}, errors.New("runtime did not identify as Kiri with API version")
	}
	return id, nil
}
