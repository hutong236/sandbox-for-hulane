package initproc

import (
	"errors"
	"io"
	"io/fs"
	"strconv"
	"strings"
)

type process struct {
	parent  int
	session int
	start   uint64
}

type idleSnapshot struct {
	init process
	self process
}

var errProcState = errors.New("unverified proc state")

func confirmPIDOne(proc fs.FS, result outcome) outcome {
	if result.code == 0 && checkIdle(proc, 1) != nil {
		return refuse("E_RESIDUAL")
	}
	return result
}

func checkIdle(proc fs.FS, self int) error {
	if self < 1 {
		return errProcState
	}
	before, err := observeIdle(proc, self)
	if err != nil {
		return err
	}
	after, err := observeIdle(proc, self)
	if err != nil || before != after {
		return errProcState
	}
	return nil
}

func observeIdle(proc fs.FS, self int) (idleSnapshot, error) {
	entries, err := fs.ReadDir(proc, ".")
	if err != nil {
		return idleSnapshot{}, err
	}
	var foundInit, foundSelf bool
	var obs idleSnapshot
	for _, entry := range entries {
		name := entry.Name()
		if name[0] < '0' || name[0] > '9' {
			continue
		}
		pid, err := strconv.Atoi(name)
		if err != nil || (pid != 1 && pid != self) || name != strconv.Itoa(pid) || !entry.IsDir() {
			return idleSnapshot{}, errProcState
		}
		info, err := readStat(proc, name+"/stat", pid)
		if err != nil {
			return idleSnapshot{}, err
		}
		if pid == 1 {
			if info.parent != 0 {
				return idleSnapshot{}, errProcState
			}
			obs.init, foundInit = info, true
		} else {
			if info.parent != 0 && info.parent != 1 {
				return idleSnapshot{}, errProcState
			}
			obs.self, foundSelf = info, true
		}
	}
	if !foundInit || (self != 1 && !foundSelf) {
		return idleSnapshot{}, errProcState
	}
	return obs, nil
}

func readStat(proc fs.FS, path string, pid int) (process, error) {
	file, err := proc.Open(path)
	if err != nil {
		return process{}, err
	}
	defer file.Close()
	const maxStatBytes = 4096
	data, err := io.ReadAll(io.LimitReader(file, maxStatBytes+1))
	if err != nil || len(data) > maxStatBytes {
		return process{}, errProcState
	}
	return parseStat(data, pid)
}

func parseStat(data []byte, expectedPID int) (process, error) {
	raw := string(data)
	open := strings.Index(raw, " (")
	close := strings.LastIndex(raw, ") ")
	if open < 1 || close <= open+1 || raw[:open] != strconv.Itoa(expectedPID) {
		return process{}, errProcState
	}
	// comm is kernel-provided data and may include spaces, parentheses or
	// line breaks. The typed fields start after its final closing paren.
	fields := strings.Fields(raw[close+2:])
	if len(fields) < 20 || len(fields[0]) != 1 || !strings.Contains("RSDTtKWPI", fields[0]) {
		return process{}, errProcState
	}
	parent, errParent := strconv.Atoi(fields[1])
	session, errSession := strconv.Atoi(fields[3])
	start, errStart := strconv.ParseUint(fields[19], 10, 64)
	// A session leader outside this namespace is represented by zero.
	if errParent != nil || errSession != nil || errStart != nil ||
		parent < 0 || session < 0 || (expectedPID != 1 && start == 0) {
		return process{}, errProcState
	}
	return process{parent: parent, session: session, start: start}, nil
}
