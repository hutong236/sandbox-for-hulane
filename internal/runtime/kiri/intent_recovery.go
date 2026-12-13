package kiri

import (
	"context"
	"errors"
	"time"
)

func (p pocIntent) matches(s containerInspect) bool {
	return objectIDRE.MatchString(s.ID) && (p.ID == "" || p.ID == s.ID) &&
		(s.Name == p.Name || s.Name == "/"+p.Name) && s.Config.Labels[labelKey] == p.Run &&
		s.Config.Labels[nodeLabelKey] == p.Node && s.Config.Image == p.Image && s.Image == p.ImageID
}

func (c *client) reconcileIntent(ctx context.Context, journal *intentJournal, p *pocIntent) error {
	switch p.Stage {
	case stagePrepared:
		return errors.New("create was not dispatched; retained prepared intent")
	case stageAbsentVerified:
		if err := journal.confirmDurable(*p); err != nil {
			return err
		}
		if _, err := c.inspect(ctx, p.ID); !isStatus(err, 404) {
			return errors.New("original ID absence not confirmed; no mutation")
		}
		if _, err := c.inspect(ctx, p.Name); !isStatus(err, 404) {
			return errors.New("original name absence not confirmed; no mutation")
		}
		return nil
	}
	if p.Stage == stageCleanupPending {
		if err := journal.confirmDurable(*p); err != nil {
			return err
		}
	} else {
		id := p.ID
		if id == "" {
			found, err := c.inspect(ctx, p.Name)
			if isStatus(err, 404) {
				return errAmbiguous
			}
			if err != nil {
				return err
			}
			if !p.matches(found) {
				return errors.New("journal identity mismatch; no mutation")
			}
			id = found.ID
		}
		if err := journal.advance(p, stageCleanupPending, id); err != nil {
			return err
		}
	}
	if err := c.cleanupMatching(ctx, p.Name, p.Run, p.ID, p); err != nil {
		return err
	}
	return journal.advance(p, stageAbsentVerified, p.ID)
}

func recoverJournal(ctx context.Context, opt RecoveryOptions) (report RecoveryReport, err error) {
	if !opt.DedicatedTestNode || !opt.ConfirmRemove || !nodeIDRE.MatchString(opt.NodeID) ||
		!digestRE.MatchString(opt.Image) || !kiriRelease.MatchString(opt.ExpectedKiriVersion) ||
		opt.Name != "" || opt.ID != "" {
		return report, errors.New("dedicated node, explicit removal approval and original journal identifiers required")
	}
	journal, err := openIntentJournal(opt.JournalDir, opt.JournalRun)
	if err != nil {
		return report, err
	}
	defer journal.close()
	p, err := journal.load()
	if err != nil {
		return report, errJournal
	}
	defer func() {
		report.Name, report.ID = p.Name, p.ID
		summary := p.summary()
		report.Intent = &summary
	}()
	if opt.NodeID != p.Node || opt.Socket != p.Socket || opt.Image != p.Image || opt.ExpectedKiriVersion != p.Kiri {
		return report, errors.New("journal node, socket, version, or image mismatch; no mutation")
	}
	c, err := newClient(opt.Socket, "")
	if err != nil {
		return report, err
	}
	defer c.close()
	report.Identity, err = c.identity(ctx)
	if err != nil {
		return report, err
	}
	c.version, err = NegotiateAPI(report.Identity)
	if err != nil || report.Identity.KiriVersion != p.Kiri || c.version != p.API {
		return report, errors.New("recovery runtime identity mismatch; no mutation")
	}
	check, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := c.reconcileIntent(check, journal, &p); err != nil {
		return report, err
	}
	report.Absent = true
	report.Detail = "original container ID and name absent; absence recorded in journal"
	return report, nil
}
