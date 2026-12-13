package filehelper

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"slices"

	"golang.org/x/sys/unix"
)

const (
	directoryFlags = unix.O_RDONLY | unix.O_DIRECTORY | unix.O_NOFOLLOW | unix.O_CLOEXEC
	metadataFlags  = unix.O_PATH | unix.O_NOFOLLOW | unix.O_CLOEXEC
	unsafeMode     = unix.S_ISUID | unix.S_ISGID | unix.S_ISVTX | 0022
)

type identity struct {
	device uint64
	inode  uint64
}

func fileIdentity(info unix.Stat_t) identity {
	return identity{device: uint64(info.Dev), inode: uint64(info.Ino)}
}

type workspaceDir struct {
	root        string
	parts       []string
	directories []identity
	dirFD       int
}

func operate(root, op string, parts []string, src io.Reader) ([]byte, error) {
	if unix.Getuid() != unix.Geteuid() {
		return nil, errUnsafe
	}
	parent, err := openParent(root, parts[:len(parts)-1])
	if err != nil {
		return nil, err
	}
	defer unix.Close(parent.dirFD)
	name := parts[len(parts)-1]
	initial, exists, err := parent.inspect(name)
	if err != nil {
		return nil, err
	}
	if op == "write" {
		return nil, parent.write(name, initial, exists, src)
	}
	if !exists {
		return nil, errMissing
	}
	return parent.read(name, initial)
}

func openParent(root string, parts []string) (workspaceDir, error) {
	fd, err := unix.Open(root, directoryFlags, 0)
	if err != nil {
		return workspaceDir{}, err
	}
	info, err := checkedDir(fd)
	if err != nil {
		unix.Close(fd)
		return workspaceDir{}, err
	}
	dir := workspaceDir{root: root, parts: parts, directories: []identity{fileIdentity(info)}, dirFD: fd}
	for _, part := range parts {
		next, err := openUnder(dir.dirFD, part, directoryFlags, 0)
		unix.Close(dir.dirFD)
		if err != nil {
			return workspaceDir{}, err
		}
		info, err := checkedDir(next)
		if err != nil || uint64(info.Dev) != dir.device() {
			unix.Close(next)
			if err != nil {
				return workspaceDir{}, err
			}
			return workspaceDir{}, errUnsafe
		}
		dir.dirFD = next
		dir.directories = append(dir.directories, fileIdentity(info))
	}
	return dir, nil
}

func openUnder(dirFD int, name string, flags int, mode uint64) (int, error) {
	fd, err := unix.Openat2(dirFD, name, &unix.OpenHow{
		Flags: uint64(flags), Mode: mode,
		Resolve: unix.RESOLVE_BENEATH | unix.RESOLVE_NO_SYMLINKS | unix.RESOLVE_NO_MAGICLINKS | unix.RESOLVE_NO_XDEV,
	})
	switch {
	case errors.Is(err, unix.ENOSYS), errors.Is(err, unix.EINVAL), errors.Is(err, unix.EPERM):
		return -1, errUnsupported
	case errors.Is(err, unix.EXDEV), errors.Is(err, unix.ELOOP), errors.Is(err, unix.ENOTDIR):
		return -1, errUnsafe
	default:
		return fd, err
	}
}

func stat(fd int) (unix.Stat_t, error) {
	var info unix.Stat_t
	err := unix.Fstat(fd, &info)
	return info, err
}

func checkedDir(fd int) (unix.Stat_t, error) {
	info, err := stat(fd)
	if err == nil && (info.Mode&unix.S_IFMT != unix.S_IFDIR || info.Uid != uint32(unix.Getuid()) || info.Mode&unsafeMode != 0) {
		err = errUnsafe
	}
	return info, err
}

func checkRegular(info unix.Stat_t, device uint64) error {
	if info.Mode&unix.S_IFMT != unix.S_IFREG || info.Uid != uint32(unix.Getuid()) ||
		info.Mode&unsafeMode != 0 || info.Nlink != 1 || uint64(info.Dev) != device {
		return errUnsafe
	}
	if info.Size < 0 || info.Size > maxBytes {
		return errLimit
	}
	return nil
}

func sameFile(before, after unix.Stat_t) bool {
	return fileIdentity(before) == fileIdentity(after) &&
		before.Mode == after.Mode && before.Uid == after.Uid && before.Gid == after.Gid &&
		before.Nlink == after.Nlink && before.Size == after.Size &&
		before.Mtim == after.Mtim && before.Ctim == after.Ctim
}

func (d workspaceDir) device() uint64 {
	return d.directories[0].device
}

func (d workspaceDir) inspect(name string) (unix.Stat_t, bool, error) {
	fd, err := openUnder(d.dirFD, name, metadataFlags, 0)
	if errors.Is(err, unix.ENOENT) {
		return unix.Stat_t{}, false, nil
	}
	if err != nil {
		return unix.Stat_t{}, false, err
	}
	defer unix.Close(fd)
	info, err := stat(fd)
	if err != nil {
		return unix.Stat_t{}, false, err
	}
	return info, true, checkRegular(info, d.device())
}

func (d workspaceDir) recheckPath(name string, before unix.Stat_t, existed bool) error {
	current, err := openParent(d.root, d.parts)
	if err != nil {
		return errChanged
	}
	defer unix.Close(current.dirFD)
	if !slices.Equal(d.directories, current.directories) {
		return errChanged
	}
	now, exists, err := current.inspect(name)
	if err != nil || exists != existed || (exists && !sameFile(before, now)) {
		return errChanged
	}
	return nil
}

func (d workspaceDir) read(name string, initial unix.Stat_t) ([]byte, error) {
	fd, err := openUnder(d.dirFD, name, unix.O_RDONLY|unix.O_NONBLOCK|unix.O_NOCTTY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	file := os.NewFile(uintptr(fd), name)
	defer file.Close()
	opened, err := stat(fd)
	if err != nil {
		return nil, err
	}
	if err := checkRegular(opened, d.device()); err != nil {
		return nil, err
	}
	if !sameFile(initial, opened) {
		return nil, errChanged
	}
	data, err := io.ReadAll(io.LimitReader(file, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxBytes {
		return nil, errLimit
	}
	last, err := stat(fd)
	if err != nil {
		return nil, err
	}
	if int64(len(data)) != opened.Size || !sameFile(opened, last) {
		return nil, errChanged
	}
	if err := d.recheckPath(name, opened, true); err != nil {
		return nil, err
	}
	return data, nil
}

func (d workspaceDir) write(name string, initial unix.Stat_t, existed bool, src io.Reader) (result error) {
	var suffix [16]byte
	if _, err := rand.Read(suffix[:]); err != nil {
		return err
	}
	tempName := tempPrefix + hex.EncodeToString(suffix[:])
	fd, err := openUnder(d.dirFD, tempName, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0600)
	if err != nil {
		return err
	}
	file := os.NewFile(uintptr(fd), tempName)
	committed := false
	defer func() {
		if !committed {
			d.removeTemp(tempName, fd)
		}
		if err := file.Close(); err != nil && committed {
			result = errCommitted
		}
	}()
	if err := unix.Fchmod(fd, 0600); err != nil {
		return err
	}
	written, err := io.Copy(file, io.LimitReader(src, maxBytes+1))
	if err != nil {
		return err
	}
	if written > maxBytes {
		return errLimit
	}
	if err := file.Sync(); err != nil {
		return err
	}
	temp, err := stat(fd)
	if err != nil {
		return err
	}
	if err := d.recheckPath(name, initial, existed); err != nil {
		return err
	}
	onDisk, exists, err := d.inspect(tempName)
	if err != nil || !exists || !sameFile(temp, onDisk) || temp.Size != written || temp.Mode&0777 != 0600 {
		return errChanged
	}
	committed, err = publish(d.dirFD, tempName, name, existed)
	return err
}

func publish(dirFD int, tempName, name string, existed bool) (bool, error) {
	var err error
	if existed {
		err = unix.Renameat(dirFD, tempName, dirFD, name)
	} else {
		err = unix.Renameat2(dirFD, tempName, dirFD, name, unix.RENAME_NOREPLACE)
	}
	if errors.Is(err, unix.EEXIST) {
		return false, errChanged
	}
	if errors.Is(err, unix.ENOSYS) || errors.Is(err, unix.EINVAL) || errors.Is(err, unix.EOPNOTSUPP) {
		return false, errUnsupported
	}
	if err != nil {
		return false, err
	}
	if err := unix.Fsync(dirFD); err != nil {
		return true, errCommitted
	}
	return true, nil
}

func (d workspaceDir) removeTemp(name string, fd int) {
	openInfo, err := stat(fd)
	if err != nil {
		return
	}
	// A partial or oversized temporary file still belongs to this operation.
	// Only the identity matters for removing this name.
	nameFD, err := openUnder(d.dirFD, name, metadataFlags, 0)
	if err != nil {
		return
	}
	defer unix.Close(nameFD)
	info, err := stat(nameFD)
	if err == nil && fileIdentity(openInfo) == fileIdentity(info) {
		_ = unix.Unlinkat(d.dirFD, name, 0)
	}
}
