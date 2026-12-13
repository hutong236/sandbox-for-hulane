// Package domain defines the initial runtime-independent contract.
package domain

import "time"

// State is the observed sandbox lifecycle state; desired state is stored separately.
type State string

const (
	Pending     State = "Pending"
	Creating    State = "Creating"
	Ready       State = "Ready"
	Busy        State = "Busy"
	Failed      State = "Failed"
	Quarantined State = "Quarantined"
	Deleting    State = "Deleting"
	Deleted     State = "Deleted"
)

// CanTransition is a pure predicate, not a substitute for transactional state updates.
func CanTransition(from, to State) bool {
	switch from {
	case Pending:
		return to == Creating || to == Deleting
	case Creating:
		return to == Ready || to == Failed || to == Deleting
	case Ready:
		return to == Busy || to == Quarantined || to == Deleting
	case Busy:
		return to == Ready || to == Quarantined || to == Deleting
	case Failed, Quarantined:
		return to == Deleting
	case Deleting:
		return to == Deleted
	default:
		return false
	}
}

type Capabilities struct {
	ReadOnlyRoot, NonRoot, NoNewPrivileges, NetworkNone, ResourceLimits, BoundedTmpfs, SafeFiles, ExecStream, Seccomp, DropCapabilities, NoHostMounts, VerifiedTermination bool
}

func (c Capabilities) MandatoryReady() bool {
	return c.ReadOnlyRoot && c.NonRoot && c.NoNewPrivileges && c.NetworkNone && c.ResourceLimits && c.BoundedTmpfs && c.SafeFiles && c.ExecStream && c.Seccomp && c.DropCapabilities && c.NoHostMounts && c.VerifiedTermination
}

type SandboxSpec struct {
	ID, InstallationID, Profile, ImageDigest string
	TTL                                      time.Duration
}
type RuntimeRef struct{ ID string }
type RuntimeState struct{ Exists, Running bool }
type ExecSpec struct {
	Argv    []string
	Cwd     string
	Timeout time.Duration
}
type ExecResult struct {
	ExitCode  *int
	Truncated bool
	Duration  time.Duration
	Reason    string
}
type FileInfo struct {
	Size   int64
	SHA256 string
}
type OwnerScope struct{ InstallationID string }
