// Package runtime is the boundary between the trusted service and execution engines.
package runtime

import (
	"context"
	"github.com/hutong236/sandbox-for-hulane/internal/domain"
	"io"
)

type OutputSink interface {
	Stdout() io.Writer
	Stderr() io.Writer
}

// Provider is a design contract; there is deliberately no active implementation yet.
type Provider interface {
	Probe(context.Context) (domain.Capabilities, error)
	Create(context.Context, domain.SandboxSpec) (domain.RuntimeRef, error)
	Start(context.Context, domain.RuntimeRef) error
	Inspect(context.Context, domain.RuntimeRef) (domain.RuntimeState, error)
	Exec(context.Context, domain.RuntimeRef, domain.ExecSpec, OutputSink) (domain.ExecResult, error)
	PutFile(context.Context, domain.RuntimeRef, string, io.Reader, int64) error
	GetFile(context.Context, domain.RuntimeRef, string, io.Writer) (domain.FileInfo, error)
	Destroy(context.Context, domain.RuntimeRef) error
	ListManaged(context.Context, domain.OwnerScope) ([]domain.RuntimeRef, error)
}
