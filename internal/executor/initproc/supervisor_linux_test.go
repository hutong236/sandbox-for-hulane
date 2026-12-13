package initproc

import (
	"os"
	"strconv"
	"syscall"
	"testing"
	"time"
)

func TestDrainHandlesInterruptedAndCoalescedExitNotifications(t *testing.T) {
	wait := queuedWait(t,
		waitEvent{err: syscall.EINTR},
		waitEvent{pid: 6, status: 1 << 8},
		waitEvent{pid: 7, status: 3 << 8},
		waitEvent{pid: 8},
		waitEvent{err: syscall.ECHILD},
	)
	live, child, err := drain(wait, 7)
	if live || child == nil || child.ExitStatus() != 3 || err != nil {
		t.Fatalf("got live=%t child=%v err=%v", live, child, err)
	}
}

func TestSupervisorDoesNotAcceptAnExitWithResidualProcesses(t *testing.T) {
	result := supervise(7, queuedWait(t, waitEvent{pid: 7}, waitEvent{}), nil, nil, time.Second, nil)
	if result.code != 1 || result.stderr != "E_RESIDUAL" {
		t.Fatalf("unexpected status after main child exit: %+v", result)
	}
}

func TestSupervisorShutdownForwardsOnlyToOwnedChild(t *testing.T) {
	term := make(chan os.Signal, 1)
	term <- syscall.SIGTERM
	calls := 0
	var forwarded bool
	wait := func() (int, syscall.WaitStatus, error) {
		calls++
		switch calls {
		case 1:
			return 0, 0, nil
		case 2:
			return 7, syscall.WaitStatus(syscall.SIGTERM), nil
		default:
			return 0, 0, syscall.ECHILD
		}
	}
	forward := func(pid int, sig syscall.Signal) error {
		forwarded = true
		if pid != 7 || sig != syscall.SIGTERM {
			t.Fatalf("unexpected forwarding to pid %d with %v", pid, sig)
		}
		return nil
	}
	result := supervise(7, wait, nil, term, time.Second, forward)
	if !forwarded || result.code != 143 || result.stderr != "E_CHILD_SIGNAL" {
		t.Fatalf("forwarded=%t, result=%+v", forwarded, result)
	}
}

func TestSupervisorTimeoutWithUnresolvedChild(t *testing.T) {
	result := supervise(7, func() (int, syscall.WaitStatus, error) { return 0, 0, nil }, nil, nil, 20*time.Millisecond, nil)
	if result.code != 1 || result.stderr != "E_TIMEOUT" {
		t.Fatalf("unexpected timeout result: %+v", result)
	}
}

func TestLinuxSupervisorReportsActualChildExit(t *testing.T) {
	if code := os.Getenv("HULANE_INIT_TEST_EXIT"); code != "" {
		n, err := strconv.Atoi(code)
		if err != nil {
			os.Exit(97)
		}
		os.Exit(n)
	}
	for _, tc := range []struct {
		arg, stderr string
		code        int
	}{{"0", "", 0}, {"7", "E_CHILD_EXIT", 7}} {
		child, err := syscall.ForkExec(os.Args[0], []string{os.Args[0], "-test.run=^TestLinuxSupervisorReportsActualChildExit$"}, &syscall.ProcAttr{
			Env: append(os.Environ(), "HULANE_INIT_TEST_EXIT="+tc.arg), Files: []uintptr{0, 1, 2},
		})
		if err != nil {
			t.Fatal(err)
		}
		result := supervise(child, waitAny, nil, nil, 5*time.Second, syscall.Kill)
		if result.code != tc.code || result.stderr != tc.stderr {
			t.Errorf("child %s gave %+v", tc.arg, result)
		}
	}
}

type waitEvent struct {
	pid    int
	status syscall.WaitStatus
	err    error
}

func queuedWait(t *testing.T, events ...waitEvent) waitFunc {
	t.Helper()
	return func() (int, syscall.WaitStatus, error) {
		t.Helper()
		if len(events) == 0 {
			t.Fatal("unexpected wait call")
		}
		event := events[0]
		events = events[1:]
		return event.pid, event.status, event.err
	}
}

func TestPersistentInitRequiresNoChildrenAtShutdown(t *testing.T) {
	for _, tc := range []struct {
		name string
		wait waitFunc
		code int
		err  string
	}{
		{"idle", func() (int, syscall.WaitStatus, error) { return 0, 0, syscall.ECHILD }, 0, ""},
		{"unresolved children", func() (int, syscall.WaitStatus, error) { return 0, 0, nil }, 1, "E_TIMEOUT"},
		{"wait failed", func() (int, syscall.WaitStatus, error) { return 0, 0, syscall.EIO }, 1, "E_REAP"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			term := make(chan os.Signal, 1)
			term <- syscall.SIGINT
			result := supervise(0, tc.wait, nil, term, 20*time.Millisecond, nil)
			if result.code != tc.code || result.stderr != tc.err {
				t.Fatalf("got result %+v", result)
			}
		})
	}
}
