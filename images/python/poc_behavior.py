"""Fixed, bounded Phase 0 behavior probes; run only inside approved POC fixture.

No external destinations or caller-defined commands. Pressure checks are opt-in
on a dedicated disposable node, after the basic isolation and limit probes.
"""
import errno
import io
import os
import select
import sys
import time

from poc_helper import require, limits, cgroup_root, write_file, read_file, WORKSPACE


def other_pids(root='/proc', current=None):
    current = os.getpid() if current is None else current
    # Conservatively treat every PID except the expected init and this probe as
    # an unexpected process (including zombies). Do not silently skip unreadable
    # entries or decide by process names, which are caller-controlled.
    require(os.path.isdir(os.path.join(root, '1')), 'PID namespace init missing')
    require(os.path.isdir(os.path.join(root, str(current))), 'probe PID missing')
    require(current != 1, 'probe must not be PID 1')
    return sorted(int(p) for p in os.listdir(root) if p.isascii() and p.isdecimal()
                  and int(p) not in (1, current))


def process_identity(pid, root="/proc"):
    with open(os.path.join(root, str(pid), "stat"), encoding="ascii") as f:
        raw = f.read()
    # Linux comm may contain spaces and parentheses; split after the final ).
    fields = raw[raw.rindex(")") + 2:].split()
    return int(fields[1]), int(fields[3]), int(fields[19])  # PPID, session, starttime


def idle():
    require(not other_pids(), 'unexpected residual process')
    print('idle-ok')


def background_fixture():
    # Child signals readiness after setsid and stdio close. Bounded lifetime
    # even if the caller disconnects; no filesystem/network activity.
    r, w = os.pipe()
    pid = os.fork()
    if pid == 0:
        try:
            os.close(r)
            os.setsid()
            fd = os.open('/dev/null', os.O_RDWR)
            for n in (0, 1, 2):
                os.dup2(fd, n)
            if fd > 2:
                os.close(fd)
            os.write(w, b'1')
            os.close(w)
            time.sleep(12)
        finally:
            os._exit(0)
    os.close(w)
    try:
        require(os.read(r, 1) == b'1', 'background fixture did not start')
    finally:
        os.close(r)
    _, session, started = process_identity(pid)
    require(session == pid, 'fixture did not create its own session')
    write_file(WORKSPACE, 'background.identity', io.BytesIO(f'{pid} {started}'.encode('ascii')))
    print('background-started')


def background_detect():
    data = io.BytesIO()
    read_file(WORKSPACE, 'background.identity', data)
    pid, started = map(int, data.getvalue().split())
    require(pid in other_pids(), 'expected background process not detected')
    ppid, session, observed = process_identity(pid)
    require(ppid == 1 and session == pid and observed == started, 'detached child identity/reparenting mismatch')
    print('background-detected')


def tmpfs_pressure():
    # /tmp alone (32 MiB), no unbounded writes, no writes to host storage.
    limits(emit=False)
    path = '/tmp/hulane-pressure.bin'
    fd = os.open(path, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, 0o600)
    exhausted = False
    written = 0
    try:
        chunk = b'\x01' * (1 << 20)
        while written < 33 << 20:
            try:
                n = os.write(fd, chunk[:min(len(chunk), (33 << 20) - written)])
            except OSError as e:
                if e.errno != errno.ENOSPC:
                    raise
                exhausted = True
                break
            require(n > 0, 'zero progress writing tmpfs')
            written += n
        require(exhausted and 0 < written <= 32 << 20, 'tmpfs ENOSPC boundary not enforced')
    finally:
        os.close(fd)
        os.unlink(path)
    print('tmpfs-pressure-ok')


def counter(name, key):
    with open(os.path.join(cgroup_root(), name), encoding='ascii') as f:
        values = dict(line.split() for line in f)
    return int(values[key])


def cpu_pressure():
    # Two bounded workers; verify cgroup throttle counter, not just elapsed time.
    limits(emit=False)
    before = counter('cpu.stat', 'nr_throttled')
    children = []
    try:
        for _ in range(2):
            pid = os.fork()
            if pid == 0:
                try:
                    end = time.monotonic() + 1.0
                    while time.monotonic() < end:
                        pass
                finally:
                    os._exit(0)
            children.append(pid)
    finally:
        for pid in children:
            _, status = os.waitpid(pid, 0)
            require(os.WIFEXITED(status) and os.WEXITSTATUS(status) == 0, 'CPU worker failed')
    require(counter('cpu.stat', 'nr_throttled') > before, 'CPU throttling not observed; verify node capacity')
    print('cpu-pressure-ok')


def pid_pressure():
    # Finite upper bound; this is deliberately not a fork bomb. All children
    # wait on one pipe, with an independent 4 s lifetime, and are reaped.
    limits(emit=False)
    before = counter('pids.events', 'max')
    r, w = os.pipe()
    children = []
    rejected = False
    try:
        for _ in range(128):
            try:
                pid = os.fork()
            except OSError as e:
                if e.errno != errno.EAGAIN:
                    raise
                rejected = True
                break
            if pid == 0:
                try:
                    os.close(w)
                    select.select([r], [], [], 4)
                finally:
                    os._exit(0)
            children.append(pid)
        require(rejected and counter('pids.events', 'max') > before, 'PID limit rejection not observed')
    finally:
        os.close(w)
        os.close(r)
        for pid in children:
            os.waitpid(pid, 0)
    print('pid-pressure-ok')


if __name__ == '__main__':
    commands = {'idle': idle, 'background-fixture': background_fixture,
                'background-detect': background_detect, 'tmpfs-pressure': tmpfs_pressure,
                'cpu-pressure': cpu_pressure, 'pid-pressure': pid_pressure}
    try:
        require(len(sys.argv) == 2 and sys.argv[1] in commands, 'invalid behavior command')
        commands[sys.argv[1]]()
    except (ValueError, OSError, RuntimeError, KeyError, StopIteration) as exc:
        print(str(exc), file=sys.stderr)
        sys.exit(1)
