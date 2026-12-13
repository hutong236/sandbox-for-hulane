package kiri

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

const maxIntentBytes = 16 * 1024

type intentStage string

const (
	stagePrepared        intentStage = "prepared"
	stageCreateUncertain intentStage = "create_uncertain"
	stageCreated         intentStage = "created"
	stageCleanupPending  intentStage = "cleanup_pending"
	stageAbsentVerified  intentStage = "absent_verified"
)

var (
	runIDRE      = regexp.MustCompile("^[a-f0-9]{32}$")
	nodeIDRE     = regexp.MustCompile("^[a-z0-9][a-z0-9._-]{0,63}$")
	kiriRelease  = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9._+-]{0,127}$")
	errJournal   = errors.New("POC journal unavailable, insecure, or invalid")
	errAmbiguous = errors.New("create outcome remains uncertain; current absence cannot exclude late creation")
)

type pocIntent struct {
	Schema    int         `json:"schema"`
	Run       string      `json:"run"`
	Name      string      `json:"name"`
	Node      string      `json:"node"`
	Socket    string      `json:"socket"`
	Platform  string      `json:"platform"`
	Kiri      string      `json:"kiri_version"`
	API       string      `json:"api_version"`
	Image     string      `json:"image"`
	ImageID   string      `json:"image_id"`
	Policy    string      `json:"policy_revision"`
	Stage     intentStage `json:"stage"`
	ID        string      `json:"id,omitempty"`
	CreatedAt time.Time   `json:"created_at"`
	UpdatedAt time.Time   `json:"updated_at"`
}

type IntentSummary struct {
	Run   string      `json:"run"`
	Stage intentStage `json:"stage"`
}

func (p pocIntent) summary() IntentSummary {
	return IntentSummary{Run: p.Run, Stage: p.Stage}
}

func newPOCIntent(opt POCOptions, run, imageID, api string) pocIntent {
	now := time.Now().UTC()
	return pocIntent{
		Schema: 1, Run: run, Name: "hulane-poc-" + run, Node: opt.NodeID,
		Socket: opt.Socket, Platform: runtime.GOOS + "/" + runtime.GOARCH,
		Kiri: opt.ExpectedKiriVersion, API: api, Image: opt.Image, ImageID: imageID,
		Policy: PolicyRevision, Stage: stagePrepared, CreatedAt: now, UpdatedAt: now,
	}
}

func (p pocIntent) valid() bool {
	if p.Schema != 1 || !runIDRE.MatchString(p.Run) || p.Name != "hulane-poc-"+p.Run ||
		!nodeIDRE.MatchString(p.Node) || !absoluteJournalPath(p.Socket) ||
		p.Platform != runtime.GOOS+"/"+runtime.GOARCH ||
		!kiriRelease.MatchString(p.Kiri) || !apiVersionRE.MatchString(p.API) ||
		!digestRE.MatchString(p.Image) || !strings.HasPrefix(p.ImageID, "sha256:") ||
		!objectIDRE.MatchString(strings.TrimPrefix(p.ImageID, "sha256:")) ||
		p.Policy != PolicyRevision || p.CreatedAt.IsZero() || p.UpdatedAt.Before(p.CreatedAt) {
		return false
	}
	switch p.Stage {
	case stagePrepared, stageCreateUncertain:
		return p.ID == ""
	case stageCreated, stageCleanupPending, stageAbsentVerified:
		return objectIDRE.MatchString(p.ID)
	default:
		return false
	}
}

func absoluteJournalPath(path string) bool {
	return len(path) <= 4096 && filepath.IsAbs(path) && filepath.Clean(path) == path &&
		!strings.ContainsAny(path, "\x00\r\n")
}

type intentJournal struct {
	dir  *os.File
	lock *os.File
	path string
	run  string
}

func openIntentJournal(dir, run string) (*intentJournal, error) {
	if !absoluteJournalPath(dir) || !runIDRE.MatchString(run) {
		return nil, errJournal
	}
	dirFD, err := openPrivateJournalDir(dir)
	if err != nil {
		return nil, err
	}
	j := &intentJournal{dir: dirFD, path: filepath.Join(dir, run+".json"), run: run}
	j.lock, err = lockJournalFile(filepath.Join(dir, run+".lock"))
	if err != nil || !j.storageStillPinned() {
		j.close()
		if err != nil {
			return nil, err
		}
		return nil, errJournal
	}
	return j, nil
}

func (j *intentJournal) close() {
	if j.lock != nil {
		j.lock.Close()
	}
	j.dir.Close()
}

func (j *intentJournal) storageStillPinned() bool {
	pinned, err := j.dir.Stat()
	if err != nil || !privateJournalMode(pinned, true) {
		return false
	}
	current, err := os.Lstat(filepath.Dir(j.path))
	if err != nil || !privateJournalMode(current, true) || !os.SameFile(pinned, current) {
		return false
	}
	locked, err := j.lock.Stat()
	if err != nil || !privateJournalMode(locked, false) {
		return false
	}
	currentLock, err := os.Lstat(j.lock.Name())
	return err == nil && privateJournalMode(currentLock, false) && os.SameFile(locked, currentLock)
}

func (j *intentJournal) load() (pocIntent, error) {
	if !j.storageStillPinned() {
		return pocIntent{}, errJournal
	}
	file, err := openJournalRecord(j.path)
	if err != nil {
		return pocIntent{}, err
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, maxIntentBytes+1))
	if err != nil || len(raw) > maxIntentBytes || !uniqueIntentKeys(raw) || !j.storageStillPinned() {
		return pocIntent{}, errJournal
	}
	var p pocIntent
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&p) != nil || p.Run != j.run || !p.valid() {
		return pocIntent{}, errJournal
	}
	return p, nil
}

// A record published by a previous process may be visible even if that
// process died before syncing the rename. Reconfirm it under the run lock.
func (j *intentJournal) confirmDurable(expected pocIntent) error {
	current, err := j.load()
	if err != nil || current != expected || j.dir.Sync() != nil || !j.storageStillPinned() {
		return errJournal
	}
	return nil
}

func uniqueIntentKeys(raw []byte) bool {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	open, err := decoder.Token()
	if err != nil || open != json.Delim('{') {
		return false
	}
	seen := map[string]bool{}
	for decoder.More() {
		key, err := decoder.Token()
		name, ok := key.(string)
		if err != nil || !ok || name != strings.ToLower(name) || seen[name] {
			return false
		}
		seen[name] = true
		var value json.RawMessage
		if decoder.Decode(&value) != nil {
			return false
		}
	}
	closeToken, err := decoder.Token()
	if err != nil || closeToken != json.Delim('}') {
		return false
	}
	_, err = decoder.Token()
	return errors.Is(err, io.EOF)
}

func (j *intentJournal) begin(p pocIntent) error {
	if !j.storageStillPinned() || p.Run != j.run || p.Stage != stagePrepared {
		return errJournal
	}
	if _, err := os.Lstat(j.path); !errors.Is(err, os.ErrNotExist) {
		return errJournal
	}
	return j.write(p)
}

func (j *intentJournal) advance(p *pocIntent, stage intentStage, id string) error {
	allowed := (p.Stage == stagePrepared && stage == stageCreateUncertain) ||
		(p.Stage == stageCreateUncertain && (stage == stageCreated || stage == stageCleanupPending)) ||
		(p.Stage == stageCreated && stage == stageCleanupPending) ||
		(p.Stage == stageCleanupPending && stage == stageAbsentVerified)
	if !allowed || (p.ID != "" && p.ID != id) {
		return errJournal
	}
	current, err := j.load()
	if err != nil || current != *p {
		return errJournal
	}
	next := *p
	next.Stage, next.ID = stage, id
	if now := time.Now().UTC(); now.After(next.UpdatedAt) {
		next.UpdatedAt = now
	}
	if err := j.write(next); err != nil {
		return err
	}
	*p = next
	return nil
}

func (j *intentJournal) write(p pocIntent) error {
	if !p.valid() || !j.storageStillPinned() || p.Run != j.run {
		return errJournal
	}
	data, err := json.Marshal(p)
	if err != nil || len(data) > maxIntentBytes {
		return errJournal
	}
	file, err := os.CreateTemp(filepath.Dir(j.path), ".hulane-intent-")
	if err != nil {
		return errJournal
	}
	temp := file.Name()
	published := false
	defer func() {
		if !published {
			_ = os.Remove(temp)
		}
	}()
	if err := file.Chmod(0600); err != nil {
		file.Close()
		return errJournal
	}
	n, writeErr := file.Write(data)
	syncErr := file.Sync()
	closeErr := file.Close()
	if n != len(data) || writeErr != nil || syncErr != nil || closeErr != nil || !j.storageStillPinned() {
		return errJournal
	}
	if err := os.Rename(temp, j.path); err != nil {
		return errJournal
	}
	published = true
	if err := j.dir.Sync(); err != nil || !j.storageStillPinned() {
		return errJournal
	}
	return nil
}
