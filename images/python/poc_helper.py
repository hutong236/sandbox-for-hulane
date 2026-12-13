"""Fixed Phase 0 fixture. Not a general Agent endpoint or production security review.

Linux-only FD-relative file operations; assume serialized requests and no other
user process. Refuse nonregular files, symlinks and multi-linked files. Read or
write no more than LIMIT bytes, never interpret user archives.
"""
import errno
import io
import os
import secrets
import socket
import stat
import sys

LIMIT = 16 * 1024 * 1024
WORKSPACE = "/workspace"


def components(path):
    if not path or len(path.encode()) > 1024 or "\0" in path or "\\" in path:
        raise ValueError("invalid path")
    parts = path.split("/")
    if any(p in ("", ".", "..") or len(p.encode()) > 255 for p in parts):
        raise ValueError("invalid path component")
    return parts


def checked_directory(fd, device=None):
    info = os.fstat(fd)
    if (not stat.S_ISDIR(info.st_mode) or info.st_uid != os.getuid()
            or info.st_mode & 0o022 or (device is not None and info.st_dev != device)):
        raise ValueError("unsafe directory owner, permissions or filesystem")
    return info.st_dev


def parent_fd(root, path):
    parts = components(path)
    flags = os.O_RDONLY | os.O_DIRECTORY | os.O_NOFOLLOW | os.O_CLOEXEC
    fd = os.open(root, flags)
    try:
        device = checked_directory(fd)
        for part in parts[:-1]:
            new_fd = os.open(part, flags, dir_fd=fd)
            os.close(fd)
            fd = new_fd
            checked_directory(fd, device)
        return fd, parts[-1]
    except BaseException:
        os.close(fd)
        raise


def regular(info, device=None):
    if not stat.S_ISREG(info.st_mode) or info.st_nlink != 1 or info.st_uid != os.getuid():
        raise ValueError("not an owned, single-link regular file")
    if device is not None and info.st_dev != device:
        raise ValueError("file crosses filesystem boundary")
    if info.st_mode & (stat.S_ISUID | stat.S_ISGID | stat.S_ISVTX):
        raise ValueError("special file mode")
    if info.st_size > LIMIT:
        raise ValueError("file too large")


def read_file(root, path, output):
    parent, name = parent_fd(root, path)
    try:
        device = os.fstat(parent).st_dev
        before = os.stat(name, dir_fd=parent, follow_symlinks=False)
        regular(before, device)
        fd = os.open(name, os.O_RDONLY | os.O_NOFOLLOW | os.O_NONBLOCK | os.O_CLOEXEC, dir_fd=parent)
        with os.fdopen(fd, "rb") as src:
            opened = os.fstat(src.fileno())
            regular(opened, device)
            if (opened.st_dev, opened.st_ino) != (before.st_dev, before.st_ino):
                raise ValueError("file changed during open")
            data = src.read(LIMIT + 1)
            if len(data) > LIMIT:
                raise ValueError("file too large")
            output.write(data)
    finally:
        os.close(parent)


def write_file(root, path, source):
    parent, name = parent_fd(root, path)
    tmp = ".hulane-" + secrets.token_hex(16)
    made = False
    try:
        device = os.fstat(parent).st_dev
        try:
            regular(os.stat(name, dir_fd=parent, follow_symlinks=False), device)
        except FileNotFoundError:
            pass
        fd = os.open(tmp, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW | os.O_CLOEXEC, 0o600, dir_fd=parent)
        made = True
        with os.fdopen(fd, "wb") as out:
            total = 0
            while True:
                data = source.read(min(65536, LIMIT + 1 - total))
                if not data:
                    break
                total += len(data)
                if total > LIMIT:
                    raise ValueError("file too large")
                out.write(data)
            out.flush()
            os.fsync(out.fileno())
            temp_info = os.fstat(out.fileno())
            regular(temp_info, device)
        # No symlink following in rename; reject unexpected destination at
        # the boundary. Concurrent hostile writers are outside this fixture.
        try:
            regular(os.stat(name, dir_fd=parent, follow_symlinks=False), device)
        except FileNotFoundError:
            pass
        observed = os.stat(tmp, dir_fd=parent, follow_symlinks=False)
        regular(observed, device)
        if (observed.st_dev, observed.st_ino) != (temp_info.st_dev, temp_info.st_ino):
            raise ValueError("temporary file changed before rename")
        os.rename(tmp, name, src_dir_fd=parent, dst_dir_fd=parent)
        made = False
    finally:
        try:
            if made:
                os.unlink(tmp, dir_fd=parent)
        finally:
            os.close(parent)


def require(condition, description):
    if not condition:
        raise RuntimeError(description)


def mounts():
    with open("/proc/self/mountinfo", encoding="utf-8") as f:
        rows = [line.split() for line in f]
    return {row[4]: (set(row[5].split(",")), row[row.index("-") + 1]) for row in rows}


def isolation(emit=True):
    require(os.getuid() == 1000 and os.getgid() == 1000, "uid/gid mismatch")
    with open("/proc/self/status", encoding="utf-8") as f:
        fields = dict(line.rstrip().split(":", 1) for line in f if ":" in line)
    for key in ("CapInh", "CapPrm", "CapEff", "CapBnd", "CapAmb"):
        require(int(fields[key].strip(), 16) == 0, key + " not zero")
    require(fields["NoNewPrivs"].strip() == "1", "no_new_privs absent")
    require(fields["Seccomp"].strip() == "2", "seccomp filter absent")
    try:
        fd = os.open("/readonly-probe/write-test", os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600)
    except OSError as e:
        require(e.errno == errno.EROFS, "expected EROFS, not just permissions")
    else:
        os.close(fd)
        raise RuntimeError("root filesystem writable")
    require({name for _, name in socket.if_nameindex()} == {"lo"}, "non-loopback network present")
    with open("/proc/net/route", encoding="utf-8") as f:
        require(len(f.readlines()) == 1, "unexpected IPv4 route")
    for path in ("/var/run/docker.sock", "/run/docker.sock", "/run/host-services/ssh-auth.sock"):
        require(not os.path.lexists(path), "unexpected runtime/SSH socket")
    m = mounts()
    require("ro" in m["/"][0], "root mount not read-only")
    for path in ("/Users", "/host", "/run/host-services"):
        require(not any(p == path or p.startswith(path + "/") for p in m), "host mount present")
    if emit:
        print("isolation-ok")


def cgroup_root():
    # Kiri uses cgroup v2; inaccessible/missing controls are a blocking result.
    with open("/proc/self/cgroup", encoding="utf-8") as f:
        groups = [line.strip().split(":", 2) for line in f]
    rel = next(g[2] for g in groups if g[:2] == ["0", ""])
    require(rel.startswith("/") and ".." not in rel.split("/"), "invalid cgroup path")
    return os.path.join("/sys/fs/cgroup", rel.lstrip("/"))


def limits(emit=True):
    root = cgroup_root()
    def cg(name):
        with open(os.path.join(root, name), encoding="utf-8") as f:
            return f.read().strip()
    require(cg("memory.max") == str(512 << 20), "memory limit mismatch")
    require(cg("memory.swap.max") == "0", "swap limit mismatch")
    require(cg("pids.max") == "128", "PID limit mismatch")
    quota, period = cg("cpu.max").split()
    require(int(quota) == int(period) and int(period) > 0, "CPU limit mismatch")
    m = mounts()
    for path, size, required in (
        ("/workspace", 128, {"rw", "nosuid", "nodev"}),
        ("/tmp", 32, {"rw", "nosuid", "nodev", "noexec"}),
        ("/home/sandbox", 16, {"rw", "nosuid", "nodev", "noexec"}),
    ):
        flags, kind = m[path]
        require(kind == "tmpfs" and required <= flags, "tmpfs flags mismatch: " + path)
        info = os.statvfs(path)
        require(info.f_blocks * info.f_frsize == size << 20, "tmpfs capacity mismatch: " + path)
    require(os.stat("/workspace").st_uid == 1000 and os.stat("/home/sandbox").st_uid == 1000, "tmpfs ownership mismatch")
    require(stat.S_IMODE(os.stat("/workspace").st_mode) == 0o700, "workspace mode mismatch")
    if emit:
        print("limits-ok")


def negative():
    root = WORKSPACE
    good = os.path.join(root, "roundtrip.bin")
    # Fixed synthetic fixtures, never caller-supplied paths.
    os.symlink("/etc/passwd", os.path.join(root, "symlink"))
    os.link(good, os.path.join(root, "hardlink"))
    os.mkfifo(os.path.join(root, "fifo"), 0o600)
    os.symlink("/etc", os.path.join(root, "parentlink"))
    try:
        for path in ("../outside", "/etc/passwd", "a//b", "symlink", "hardlink", "fifo", "parentlink/passwd"):
            for op in (lambda: read_file(root, path, io.BytesIO()), lambda: write_file(root, path, io.BytesIO(b"x"))):
                try:
                    op()
                except (ValueError, OSError):
                    pass
                else:
                    raise RuntimeError("negative path accepted: " + path)
        try:
            write_file(root, "oversize", io.BytesIO(b"x" * (LIMIT + 1)))
        except ValueError:
            require(not os.path.exists(os.path.join(root, "oversize")), "partial file remained")
        else:
            raise RuntimeError("oversize accepted")
    finally:
        for name in ("symlink", "hardlink", "fifo", "parentlink"):
            os.unlink(os.path.join(root, name))
    print("negative-ok")


if __name__ == "__main__":
    try:
        args = sys.argv[1:]
        if args == ["isolation"]:
            isolation()
        elif args == ["limits"]:
            limits()
        elif args == ["negative"]:
            negative()
        elif len(args) == 2 and args[0] == "read":
            read_file(WORKSPACE, args[1], sys.stdout.buffer)
        elif len(args) == 2 and args[0] == "write":
            write_file(WORKSPACE, args[1], sys.stdin.buffer)
            print("written")
        else:
            raise ValueError("invalid fixture command")
    except (ValueError, OSError, RuntimeError, KeyError, StopIteration) as exc:
        print(str(exc), file=sys.stderr)
        sys.exit(1)
