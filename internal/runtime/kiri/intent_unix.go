//go:build darwin || linux

package kiri

import (
	"errors"
	"os"
	"syscall"
)

func privateJournalMode(info os.FileInfo, directory bool) bool {
	const special = os.ModeSetuid | os.ModeSetgid | os.ModeSticky
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat.Uid != uint32(os.Getuid()) || info.Mode()&special != 0 {
		return false
	}
	if directory {
		return info.IsDir() && info.Mode().Perm() == 0700
	}
	return info.Mode().IsRegular() && info.Mode().Perm() == 0600 && stat.Nlink == 1
}

func openPrivateJournalDir(path string) (*os.File, error) {
	file, err := os.OpenFile(path, syscall.O_DIRECTORY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, errJournal
	}
	info, err := file.Stat()
	if err != nil || !privateJournalMode(info, true) {
		file.Close()
		return nil, errJournal
	}
	return file, nil
}

func openJournalRecord(path string) (*os.File, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, os.ErrNotExist
	}
	if err != nil || !privateJournalMode(info, false) {
		return nil, errJournal
	}
	file, err := os.OpenFile(path, syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, errJournal
	}
	opened, err := file.Stat()
	if err != nil || !privateJournalMode(opened, false) || !os.SameFile(info, opened) {
		file.Close()
		return nil, errJournal
	}
	return file, nil
}

func lockJournalFile(path string) (*os.File, error) {
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0600)
	if err != nil {
		return nil, errJournal
	}
	info, err := file.Stat()
	if err != nil || !privateJournalMode(info, false) {
		file.Close()
		return nil, errJournal
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		file.Close()
		return nil, errors.New("POC intent is locked or journal locking unavailable")
	}
	return file, nil
}
