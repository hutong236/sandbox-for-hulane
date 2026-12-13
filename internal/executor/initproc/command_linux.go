package initproc

import (
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"
)

const sandboxID = 1000

func platformRun(mode string) outcome {
	if os.Getuid() != sandboxID || os.Geteuid() != sandboxID ||
		os.Getgid() != sandboxID || os.Getegid() != sandboxID {
		return refuse("E_IDENTITY")
	}
	procSelf, err := os.Readlink("/proc/self")
	if err != nil || procSelf != strconv.Itoa(os.Getpid()) {
		return refuse("E_IDENTITY")
	}
	signal.Ignore(syscall.SIGPIPE)
	switch mode {
	case checkMode:
		if os.Getpid() == 1 || !sameInitExecutable() {
			return refuse("E_IDENTITY")
		}
		if err := checkIdle(os.DirFS("/proc"), os.Getpid()); err != nil {
			return refuse("E_NOT_IDLE")
		}
		return outcome{stdout: "idle-ok"}
	case childMode:
		if os.Getpid() == 1 || os.Getppid() != 1 || !sameInitExecutable() {
			return refuse("E_IDENTITY")
		}
		return outcome{}
	}
	if os.Getpid() != 1 {
		return refuse("E_IDENTITY")
	}
	return confirmPIDOne(os.DirFS("/proc"), runPIDOne(mode))
}

func runPIDOne(mode string) outcome {
	changed := make(chan os.Signal, 1)
	term := make(chan os.Signal, 1)
	signal.Notify(changed, syscall.SIGCHLD)
	signal.Notify(term, syscall.SIGTERM, syscall.SIGINT)
	defer signal.Stop(changed)
	defer signal.Stop(term)
	if mode == idleMode {
		return supervise(0, waitAny, changed, term, time.Second, syscall.Kill)
	}

	const executable = "/proc/self/exe"
	child, err := syscall.ForkExec(executable, []string{executable, childMode}, &syscall.ProcAttr{
		Files: []uintptr{os.Stdin.Fd(), os.Stdout.Fd(), os.Stderr.Fd()},
	})
	if err != nil {
		return refuse("E_SPAWN")
	}
	return supervise(child, waitAny, changed, term, 2*time.Second, syscall.Kill)
}

func sameInitExecutable() bool {
	init, err := os.Stat("/proc/1/exe")
	if err != nil {
		return false
	}
	self, err := os.Stat("/proc/self/exe")
	return err == nil && os.SameFile(init, self)
}
