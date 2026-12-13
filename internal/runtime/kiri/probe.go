// Package kiri implements the Kiri identity check and administrator-only Phase 0 probes.
package kiri

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"
)

type Identity struct {
	KiriVersion   string `json:"KiriVersion"`
	APIVersion    string `json:"ApiVersion"`
	MinAPIVersion string `json:"MinAPIVersion"`
}

// ProbeIdentity is read-only. Runtime self-identification is not attestation.
func ProbeIdentity(ctx context.Context, socket string) (Identity, error) {
	c, err := newClient(socket, "")
	if err != nil {
		return Identity{}, err
	}
	defer c.close()
	return c.identity(ctx)
}

func (c *client) identity(ctx context.Context) (Identity, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	var id Identity
	get := func(path string) ([]byte, error) {
		req, err := http.NewRequestWithContext(ctx, "GET", "http://kiri"+path, nil)
		if err != nil {
			return nil, err
		}
		resp, err := c.http.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			return nil, statusError{resp.StatusCode}
		}
		b, err := io.ReadAll(io.LimitReader(resp.Body, 65537))
		if err != nil || len(b) > 65536 {
			return nil, errors.New("invalid runtime identity response")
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
	if json.Unmarshal(b, &id) != nil || id.KiriVersion == "" {
		return Identity{}, errors.New("runtime did not identify as Kiri")
	}
	if _, err := NegotiateAPI(id); err != nil {
		return Identity{}, err
	}
	return id, nil
}
