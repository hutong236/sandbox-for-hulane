//go:build !darwin && !linux

package kiri

import "os"

func privateJournalMode(os.FileInfo, bool) bool      { return false }
func openPrivateJournalDir(string) (*os.File, error) { return nil, errJournal }
func openJournalRecord(string) (*os.File, error)     { return nil, errJournal }
func lockJournalFile(string) (*os.File, error)       { return nil, errJournal }
