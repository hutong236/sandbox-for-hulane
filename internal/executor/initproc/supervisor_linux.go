package initproc

import (
	"errors"
	"os"
	"syscall"
	"time"
)

type waitFunc func() (int, syscall.WaitStatus, error)

func waitAny() (int, syscall.WaitStatus, error) {
	var status syscall.WaitStatus
	pid, err := syscall.Wait4(-1, &status, syscall.WNOHANG, nil)
	return pid, status, err
}

func drain(wait waitFunc, watched int) (bool, *syscall.WaitStatus, error) {
	var child *syscall.WaitStatus
	// Bound each drain to keep unexpected churn or repeated EINTR from
	// starving the supervisor. The Phase 0 PID limit is 128.
	for range 1024 {
		pid, status, err := wait()
		switch {
		case errors.Is(err, syscall.EINTR):
			continue
		case errors.Is(err, syscall.ECHILD):
			return false, child, nil
		case err != nil:
			return false, nil, err
		case pid == 0:
			return true, child, nil
		case pid == watched && (status.Exited() || status.Signaled()):
			observed := status
			child = &observed
		}
	}
	return false, nil, errors.New("reap budget exhausted")
}

func supervise(child int, wait waitFunc, changed, term <-chan os.Signal, limit time.Duration, forward func(int, syscall.Signal) error) outcome {
	// Recheck children periodically in case the runtime coalesces SIGCHLD
	// deliveries or a child exits between the initial drain and the select.
	poll := time.NewTicker(50 * time.Millisecond)
	defer poll.Stop()
	var deadline <-chan time.Time
	if child != 0 {
		timer := time.NewTimer(limit)
		defer timer.Stop()
		deadline = timer.C
	}
	stopping := false
	for {
		live, childStatus, err := drain(wait, child)
		if err != nil {
			return refuse("E_REAP")
		}
		select {
		case <-deadline:
			return refuse("E_TIMEOUT")
		default:
		}
		if childStatus != nil {
			if live {
				return refuse("E_RESIDUAL")
			}
			if childStatus.Signaled() {
				return outcome{code: 128 + int(childStatus.Signal()), stderr: "E_CHILD_SIGNAL"}
			}
			if code := childStatus.ExitStatus(); code != 0 {
				return outcome{code: code, stderr: "E_CHILD_EXIT"}
			}
			return outcome{stdout: "reap-ok"}
		}
		if !live {
			if child != 0 {
				return refuse("E_REAP")
			}
			if stopping {
				return outcome{}
			}
		}
		select {
		case <-changed:
		case <-poll.C:
		case <-deadline:
			return refuse("E_TIMEOUT")
		case sig := <-term:
			if stopping {
				continue
			}
			stopping = true
			if child == 0 {
				timer := time.NewTimer(limit)
				defer timer.Stop()
				deadline = timer.C
			} else if err := forward(child, sig.(syscall.Signal)); err != nil && !errors.Is(err, syscall.ESRCH) {
				return refuse("E_SIGNAL")
			}
		}
	}
}
