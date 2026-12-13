package kiri

import (
	"context"
	"errors"
	"strings"
	"time"
)

// RecoveryOptions are administrator supplied from the exact original POC log.
// Never expose this operation to an Agent or run it against a shared engine.
type RecoveryOptions struct {
	Socket, ExpectedKiriVersion, Image, Name, ID string
	JournalDir, JournalRun, NodeID               string
	DedicatedTestNode, ConfirmRemove             bool
}
type RecoveryReport struct {
	Identity Identity       `json:"identity"`
	Intent   *IntentSummary `json:"intent,omitempty"`
	Name     string         `json:"name"`
	ID       string         `json:"id"`
	Absent   bool           `json:"absence_confirmed"`
	Detail   string         `json:"detail"`
	G0Passed bool           `json:"g0_passed"`
}

// RecoverPOC deliberately makes a new pinned connection after operator-controlled
// restart. No scan, prefix deletion, auto restart, or resume of unknown work.
// For journal recovery, an unknown create stays unresolved until it can be matched.
func RecoverPOC(ctx context.Context, opt RecoveryOptions) (r RecoveryReport, err error) {
	r.Name, r.ID = opt.Name, opt.ID
	defer func() {
		if err != nil {
			r.Detail = err.Error()
		}
	}()
	if opt.JournalDir != "" || opt.JournalRun != "" || opt.NodeID != "" {
		return recoverJournal(ctx, opt)
	}
	if !opt.DedicatedTestNode || !opt.ConfirmRemove || !pocNameRE.MatchString(opt.Name) || !objectIDRE.MatchString(opt.ID) || !digestRE.MatchString(opt.Image) || strings.TrimSpace(opt.ExpectedKiriVersion) == "" {
		return r, errors.New("dedicated node, explicit remove confirmation, original name, full ID, approved image digest and exact Kiri version required")
	}
	c, err := newClient(opt.Socket, "")
	if err != nil {
		return r, err
	}
	defer c.close()
	r.Identity, err = c.identity(ctx)
	if err != nil {
		return r, err
	}
	if r.Identity.KiriVersion != opt.ExpectedKiriVersion {
		return r, errors.New("recovery Kiri version mismatch")
	}
	c.version, err = NegotiateAPI(r.Identity)
	if err != nil {
		return r, err
	}
	check, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	s, err := c.inspect(check, opt.ID)
	if isStatus(err, 404) {
		if _, e := c.inspect(check, opt.Name); !isStatus(e, 404) {
			return r, errors.New("name absence not confirmed; no mutation")
		}
		r.Absent = true
		r.Detail = "original ID and name absent; no removal performed"
		return r, nil
	}
	if err != nil {
		return r, err
	}
	if s.Config.Labels[nodeLabelKey] != "" {
		return r, errors.New("container requires original journal recovery; no mutation")
	}
	run := strings.TrimPrefix(opt.Name, "hulane-poc-")
	if s.ID != opt.ID || (s.Name != opt.Name && s.Name != "/"+opt.Name) || s.Config.Labels[labelKey] != run || s.Config.Image != opt.Image {
		return r, errors.New("recovery ownership or image mismatch; no mutation")
	}
	if err = ctx.Err(); err != nil {
		return r, err
	}
	// cleanup independently rechecks identity and verifies both ID/name after removal.
	if err = c.cleanup(opt.Name, run, opt.ID); err != nil {
		return r, err
	}
	r.Absent = true
	r.Detail = "exact POC object absent after ownership-checked cleanup; no execution resumed"
	return r, nil
}
