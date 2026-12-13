package filehelper

import (
	"bytes"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

const testLimit = 16 * 1024 * 1024

func TestLinuxRoundTripAndAtomicReplacement(t *testing.T) {
	root := t.TempDir()
	parent := filepath.Join(root, "目录")
	if err := os.Mkdir(parent, 0700); err != nil {
		t.Fatal(err)
	}
	path := "目录/report"
	for _, content := range [][]byte{nil, {0, 255, '\n'}, bytes.Repeat([]byte{0, 255}, testLimit/2)} {
		result, stdout, stderr := invoke(root, "write", path, bytes.NewReader(content))
		if result != 0 || stdout != "written\n" || stderr != "" {
			t.Fatalf("write returned %d, %q, %q", result, stdout, stderr)
		}
		info, err := os.Stat(filepath.Join(root, path))
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0600 {
			t.Fatalf("file mode is %o", info.Mode().Perm())
		}
		result, stdout, stderr = invoke(root, "read", path, strings.NewReader(""))
		if result != 0 || !bytes.Equal([]byte(stdout), content) || stderr != "" {
			t.Fatalf("read returned %d, %d bytes, %q", result, len(stdout), stderr)
		}
	}
	entries, err := os.ReadDir(parent)
	if err != nil || len(entries) != 1 || entries[0].Name() != "report" {
		t.Fatalf("unexpected workspace entries %v (%v)", entries, err)
	}
}

func TestLinuxRejectsUnsafeObjects(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "original")
	mustSucceed(t, os.WriteFile(target, []byte("unchanged"), 0600))
	mustSucceed(t, os.Symlink("original", filepath.Join(root, "symlink")))
	mustSucceed(t, os.Link(target, filepath.Join(root, "hardlink")))
	mustSucceed(t, unix.Mkfifo(filepath.Join(root, "fifo"), 0600))
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: filepath.Join(root, "socket"), Net: "unix"})
	mustSucceed(t, err)
	defer listener.Close()
	mustSucceed(t, os.Mkdir(filepath.Join(root, "directory"), 0700))
	mustSucceed(t, os.Symlink("directory", filepath.Join(root, "parentlink")))
	mustSucceed(t, os.Mkdir(filepath.Join(root, "shared"), 0700))
	mustSucceed(t, os.Chmod(filepath.Join(root, "shared"), 0770))
	mustSucceed(t, os.WriteFile(filepath.Join(root, "writable"), []byte("private"), 0600))
	mustSucceed(t, os.Chmod(filepath.Join(root, "writable"), 0660))
	mustSucceed(t, os.WriteFile(filepath.Join(root, "special"), nil, 0600))
	mustSucceed(t, unix.Chmod(filepath.Join(root, "special"), 04600))
	for _, path := range []string{"symlink", "hardlink", "fifo", "socket", "directory", "parentlink/file", "shared/file", "writable", "special"} {
		for _, op := range []string{"read", "write"} {
			if exit, stdout, stderr := invoke(root, op, path, strings.NewReader("replacement")); exit != 1 || stdout != "" || stderr == "" {
				t.Errorf("%s %s returned %d, %q, %q", op, path, exit, stdout, stderr)
			}
		}
	}
	data, err := os.ReadFile(target)
	if err != nil || string(data) != "unchanged" {
		t.Fatalf("existing data changed: %q, %v", data, err)
	}
	alias := filepath.Join(t.TempDir(), "alias")
	mustSucceed(t, os.Symlink(root, alias))
	if exit, _, _ := invoke(alias, "write", "new", strings.NewReader("data")); exit == 0 {
		t.Fatal("accepted a workspace root symlink")
	}
}

func TestLinuxPreCommitErrorsKeepOldData(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "report")
	mustSucceed(t, os.WriteFile(file, []byte("prior"), 0600))
	for _, tc := range []struct {
		src  io.Reader
		want string
	}{
		{io.LimitReader(zeroReader{}, testLimit+1), "E_LIMIT\n"},
		{io.MultiReader(strings.NewReader("partial"), failedReader{}), "E_IO\n"},
	} {
		exit, stdout, stderr := invoke(root, "write", "report", tc.src)
		if exit != 1 || stdout != "" || stderr != tc.want {
			t.Errorf("pre-commit failure returned %d, %q, %q", exit, stdout, stderr)
		}
		data, err := os.ReadFile(file)
		if err != nil || string(data) != "prior" {
			t.Fatalf("original was not preserved: %q, %v", data, err)
		}
		entries, err := os.ReadDir(root)
		if err != nil || len(entries) != 1 {
			t.Fatalf("unexpected workspace entries %v (%v)", entries, err)
		}
	}
	mustSucceed(t, os.Truncate(file, testLimit+1))
	if exit, stdout, stderr := invoke(root, "read", "report", strings.NewReader("")); exit != 1 || stdout != "" || stderr != "E_LIMIT\n" {
		t.Errorf("oversize read returned %d, %q, %q", exit, stdout, stderr)
	}
}

func TestLinuxAcknowledgementFailureReportsCommit(t *testing.T) {
	root := t.TempDir()
	var stderr bytes.Buffer
	exit := runAt(root, []string{"write", "report"}, strings.NewReader("saved"), shortWriter{}, &stderr)
	if exit != 2 || stderr.String() != "E_COMMITTED\n" {
		t.Fatalf("got exit %d and stderr %q after commit", exit, stderr.String())
	}
	data, err := os.ReadFile(filepath.Join(root, "report"))
	if err != nil || string(data) != "saved" {
		t.Fatalf("committed contents: %q, %v", data, err)
	}
}

func TestLinuxMetadataRejectsWrongOwnerAndNonRegularTypes(t *testing.T) {
	uid := uint32(os.Getuid())
	good := unix.Stat_t{Mode: unix.S_IFREG | 0600, Uid: uid, Nlink: 1, Dev: 5}
	for _, mode := range []uint32{unix.S_IFBLK, unix.S_IFCHR} {
		info := good
		info.Mode = mode | 0600
		if err := checkRegular(info, 5); err == nil {
			t.Errorf("accepted synthetic device with mode %o", mode)
		}
	}
	info := good
	info.Uid++
	if err := checkRegular(info, 5); err == nil {
		t.Error("accepted file owned by a different UID")
	}
	if err := checkRegular(good, 6); err == nil {
		t.Error("accepted file from a different filesystem")
	}
}

func TestLinuxRejectsWorkspaceChangeBeforeCommit(t *testing.T) {
	root := t.TempDir()
	t.Run("destination changed", func(t *testing.T) {
		path := filepath.Join(root, "destination")
		mustSucceed(t, os.WriteFile(path, []byte("original"), 0600))
		src := changeReader(func() {
			mustSucceed(t, os.WriteFile(path, []byte("newer input"), 0600))
		})
		if exit, stdout, stderr := invoke(root, "write", "destination", src); exit != 1 || stdout != "" || stderr != "E_CHANGED\n" {
			t.Fatalf("changed destination returned %d, %q, %q", exit, stdout, stderr)
		}
		data, err := os.ReadFile(path)
		if err != nil || string(data) != "newer input" {
			t.Fatalf("changed destination was overwritten: %q, %v", data, err)
		}
	})
	t.Run("directory changed", func(t *testing.T) {
		parent := filepath.Join(root, "parent")
		mustSucceed(t, os.Mkdir(parent, 0700))
		src := changeReader(func() {
			mustSucceed(t, os.Rename(parent, filepath.Join(root, "moved")))
			mustSucceed(t, os.Mkdir(parent, 0700))
		})
		if exit, stdout, stderr := invoke(root, "write", "parent/file", src); exit != 1 || stdout != "" || stderr != "E_CHANGED\n" {
			t.Fatalf("changed parent returned %d, %q, %q", exit, stdout, stderr)
		}
		for _, path := range []string{"parent", "moved"} {
			entries, err := os.ReadDir(filepath.Join(root, path))
			if err != nil || len(entries) != 0 {
				t.Fatalf("unexpected files in %s: %v, %v", path, entries, err)
			}
		}
	})
}

func invoke(root, op, path string, src io.Reader) (int, string, string) {
	var stdout, stderr bytes.Buffer
	exit := runAt(root, []string{op, path}, src, &stdout, &stderr)
	return exit, stdout.String(), stderr.String()
}

func mustSucceed(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

type zeroReader struct{}

func (zeroReader) Read(p []byte) (int, error) {
	clear(p)
	return len(p), nil
}

type failedReader struct{}

func (failedReader) Read([]byte) (int, error) {
	return 0, errors.New("internal source error")
}

type changeReader func()

func (f changeReader) Read([]byte) (int, error) {
	f()
	return 0, io.EOF
}

func TestLinuxLeavesAnUnrelatedTemporaryNameUntouched(t *testing.T) {
	root := t.TempDir()
	var unrelated string
	src := changeReader(func() {
		entries, err := os.ReadDir(root)
		mustSucceed(t, err)
		if len(entries) != 1 {
			t.Fatalf("expected one helper temporary file, got %v", entries)
		}
		unrelated = filepath.Join(root, entries[0].Name())
		mustSucceed(t, os.Rename(unrelated, filepath.Join(root, "moved")))
		mustSucceed(t, os.WriteFile(unrelated, []byte("unrelated"), 0600))
	})
	if exit, stdout, stderr := invoke(root, "write", "report", src); exit != 1 || stdout != "" || stderr != "E_CHANGED\n" {
		t.Fatalf("changed temporary path returned %d, %q, %q", exit, stdout, stderr)
	}
	contents, err := os.ReadFile(unrelated)
	if err != nil || string(contents) != "unrelated" {
		t.Fatalf("unrelated file was changed or removed: %q, %v", contents, err)
	}
	if _, err := os.Stat(filepath.Join(root, "report")); !os.IsNotExist(err) {
		t.Fatalf("unexpected destination: %v", err)
	}
}

func TestLinuxPublishReportsDirectorySyncFailure(t *testing.T) {
	root := t.TempDir()
	mustSucceed(t, os.WriteFile(filepath.Join(root, "staged"), []byte("saved"), 0600))
	// An O_PATH directory descriptor permits renameat2 but cannot be fsynced.
	fd, err := unix.Open(root, unix.O_PATH|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	mustSucceed(t, err)
	defer unix.Close(fd)
	committed, err := publish(fd, "staged", "report", false)
	if !committed || !errors.Is(err, errCommitted) {
		t.Fatalf("committed=%t, error=%v", committed, err)
	}
	data, err := os.ReadFile(filepath.Join(root, "report"))
	if err != nil || string(data) != "saved" {
		t.Fatalf("published data: %q, %v", data, err)
	}
}

func TestLinuxPublishRenameFailureKeepsOldFile(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "report")
	mustSucceed(t, os.WriteFile(target, []byte("existing"), 0600))
	fd, err := unix.Open(root, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	mustSucceed(t, err)
	defer unix.Close(fd)
	committed, err := publish(fd, "missing-staged-file", "report", true)
	if committed || !errors.Is(err, unix.ENOENT) {
		t.Fatalf("committed=%t, error=%v", committed, err)
	}
	data, err := os.ReadFile(target)
	if err != nil || string(data) != "existing" {
		t.Fatalf("prior data: %q, %v", data, err)
	}
}
