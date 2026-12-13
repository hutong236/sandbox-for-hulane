package kiri

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// POC-only Docker API client. No generic API forwarding or host shell execution.
const (
	maxJSON   = 1 << 20
	maxOutput = 4 << 20
	maxFrame  = 16 << 20
)

var (
	apiVersionRE = regexp.MustCompile(`^1\.([0-9]{1,3})$`)
	objectIDRE   = regexp.MustCompile(`^[a-f0-9]{64}$`)
	digestRE     = regexp.MustCompile(`^[a-z0-9][a-z0-9._:/-]*@sha256:[a-f0-9]{64}$`)
	pocNameRE    = regexp.MustCompile(`^hulane-poc-[a-f0-9]{32}$`)
)

// NegotiateAPI chooses the newest version in the tested client range [1.41,1.47].
// Do not infer a version from the reported Docker Engine release.
func NegotiateAPI(id Identity) (string, error) {
	parse := func(v string) (int, error) {
		m := apiVersionRE.FindStringSubmatch(v)
		if len(m) != 2 {
			return 0, errors.New("invalid API version")
		}
		return strconv.Atoi(m[1])
	}
	lo, e := parse(id.MinAPIVersion)
	if e != nil {
		return "", e
	}
	hi, e := parse(id.APIVersion)
	if e != nil {
		return "", e
	}
	if lo > hi || hi < 41 || lo > 47 {
		return "", errors.New("no common tested Docker API version")
	}
	if hi > 47 {
		hi = 47
	}
	return fmt.Sprintf("1.%d", hi), nil
}

type client struct {
	socket    string
	file      os.FileInfo
	version   string
	http      *http.Client
	transport *http.Transport
}

// Pin the socket inode for a POC run. A daemon restart/replaced socket blocks
// further requests until the operator explicitly revalidates the endpoint.
func newClient(socket, version string) (*client, error) {
	if !filepath.IsAbs(socket) {
		return nil, errors.New("absolute socket required")
	}
	fi, err := os.Lstat(socket)
	if err != nil || fi.Mode()&os.ModeSocket == 0 {
		return nil, errors.New("direct Unix socket required (symlinks rejected)")
	}
	c := &client{socket: socket, file: fi, version: version}
	c.transport = &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) { return c.dial(ctx) }, DisableKeepAlives: true, ResponseHeaderTimeout: 10 * time.Second}
	c.http = &http.Client{Transport: c.transport, CheckRedirect: func(*http.Request, []*http.Request) error { return errors.New("redirect rejected") }}
	return c, nil
}
func (c *client) dial(ctx context.Context) (net.Conn, error) {
	fi, err := os.Lstat(c.socket)
	if err != nil || !os.SameFile(c.file, fi) || fi.Mode()&os.ModeSocket == 0 {
		return nil, errors.New("runtime socket replaced or unavailable")
	}
	conn, err := (&net.Dialer{Timeout: 3 * time.Second}).DialContext(ctx, "unix", c.socket)
	if err != nil {
		return nil, err
	}
	fi, err = os.Lstat(c.socket)
	if err != nil || !os.SameFile(c.file, fi) {
		conn.Close()
		return nil, errors.New("runtime socket changed during connect")
	}
	return conn, nil
}
func (c *client) close() { c.transport.CloseIdleConnections() }

type statusError struct{ code int }

func (e statusError) Error() string { return fmt.Sprintf("runtime HTTP status %d", e.code) }
func isStatus(err error, code int) bool {
	var e statusError
	return errors.As(err, &e) && e.code == code
}
func (c *client) json(ctx context.Context, method, path string, input, out any, expected ...int) error {
	var body io.Reader
	if input != nil {
		b, err := json.Marshal(input)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://kiri/v"+c.version+path, body)
	if err != nil {
		return err
	}
	if input != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	ok := false
	for _, v := range expected {
		ok = ok || v == resp.StatusCode
	}
	if !ok {
		return statusError{resp.StatusCode}
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxJSON+1))
	if err != nil {
		return err
	}
	if len(b) > maxJSON {
		return errors.New("runtime JSON response too large")
	}
	if out != nil {
		return json.Unmarshal(b, out)
	}
	return nil
}

type capture struct {
	Stdout, Stderr []byte
	Truncated      bool
	Started        bool
}

// Decode Docker non-TTY stream strictly; drain over-limit output without allocation.
func decodeMux(r io.Reader, limit int) (capture, error) {
	var out capture
	if limit < 0 || limit > maxOutput {
		return out, errors.New("invalid capture limit")
	}
	var header [8]byte
	var buf [32 * 1024]byte
	for {
		_, err := io.ReadFull(r, header[:])
		if err == io.EOF {
			return out, nil
		}
		if err != nil {
			return out, fmt.Errorf("truncated stream header: %w", err)
		}
		if (header[0] != 1 && header[0] != 2) || header[1] != 0 || header[2] != 0 || header[3] != 0 {
			return out, errors.New("invalid multiplex header")
		}
		n := int64(binary.BigEndian.Uint32(header[4:]))
		if n > maxFrame {
			return out, errors.New("oversized multiplex frame")
		}
		for n > 0 {
			size := int64(len(buf))
			if n < size {
				size = n
			}
			got, err := io.ReadFull(r, buf[:size])
			if err != nil {
				return out, fmt.Errorf("truncated stream payload: %w", err)
			}
			n -= int64(got)
			keep := limit - len(out.Stdout) - len(out.Stderr)
			if got > keep {
				out.Truncated = true
				got = keep
			}
			if header[0] == 1 {
				out.Stdout = append(out.Stdout, buf[:got]...)
			} else {
				out.Stderr = append(out.Stderr, buf[:got]...)
			}
		}
	}
}

type execResult struct {
	capture
	ExitCode int
}

func (c *client) exec(ctx context.Context, container string, argv []string, stdin []byte) (execResult, error) {
	var out execResult
	if !objectIDRE.MatchString(container) || len(argv) == 0 || len(stdin) > 16<<20 {
		return out, errors.New("invalid exec request")
	}
	var created struct {
		ID string `json:"Id"`
	}
	body := map[string]any{"Cmd": argv, "User": "1000:1000", "WorkingDir": "/workspace", "AttachStdout": true, "AttachStderr": true, "AttachStdin": stdin != nil, "Tty": false, "Privileged": false}
	if err := c.json(ctx, "POST", "/containers/"+container+"/exec", body, &created, 201); err != nil {
		return out, err
	}
	if !objectIDRE.MatchString(created.ID) {
		return out, errors.New("invalid exec ID")
	}
	stream, err := c.execStream(ctx, created.ID, stdin)
	out.capture = stream
	if err != nil {
		return out, err
	}
	var state struct {
		ID          string
		ContainerID string
		Running     *bool
		ExitCode    *int
	}
	// Some engines record the exit just after stream EOF. Poll for at most the caller deadline.
	for {
		if err = c.json(ctx, "GET", "/exec/"+created.ID+"/json", nil, &state, 200); err != nil {
			return out, err
		}
		if state.ID != created.ID || state.ContainerID != container || state.Running == nil {
			return out, errors.New("exec inspect identity/state mismatch")
		}
		if !*state.Running {
			if state.ExitCode == nil {
				return out, errors.New("missing exit code")
			}
			out.ExitCode = *state.ExitCode
			return out, nil
		}
		select {
		case <-ctx.Done():
			return out, ctx.Err()
		case <-time.After(25 * time.Millisecond):
		}
	}
}
func (c *client) execStream(ctx context.Context, id string, stdin []byte) (capture, error) {
	var out capture
	// Kiri's pinned exec_start supports HTTP upgrade, raw multiplex, and
	// stdin half-close. A context cancel closes the connection, not the process.
	conn, err := c.dial(ctx)
	if err != nil {
		return out, err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	payload := strings.NewReader(`{"Detach":false,"Tty":false}`)
	req, err := http.NewRequestWithContext(ctx, "POST", "http://kiri/v"+c.version+"/exec/"+id+"/start", payload)
	if err != nil {
		return out, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Connection", "Upgrade")
	req.Header.Set("Upgrade", "tcp")
	if err = req.Write(conn); err != nil {
		return out, err
	}
	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, req)
	if err != nil {
		return out, err
	}
	if resp.StatusCode != http.StatusSwitchingProtocols {
		resp.Body.Close()
		return out, statusError{resp.StatusCode}
	}
	if !strings.EqualFold(resp.Header.Get("Upgrade"), "tcp") {
		return out, errors.New("unexpected exec upgrade protocol")
	}
	writeDone := make(chan error, 1)
	if stdin != nil {
		go func() {
			_, err := io.Copy(conn, bytes.NewReader(stdin))
			if err == nil {
				u, ok := conn.(*net.UnixConn)
				if !ok {
					err = errors.New("not Unix connection")
				} else {
					err = u.CloseWrite()
				}
			}
			writeDone <- err
		}()
	} else {
		writeDone <- nil
	}
	out, err = decodeMux(br, maxOutput)
	out.Started = true
	if err != nil {
		conn.Close()
	}
	// Closing on cancellation unblocks a writer even if the guest stopped reading.
	if e := <-writeDone; err == nil {
		err = e
	}
	if ctx.Err() != nil {
		return out, ctx.Err()
	}
	return out, err
}
