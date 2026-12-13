"""Fixed, bounded Phase 0 behavior probes; run only inside approved POC fixture.

No external destinations or caller-defined commands. Pressure checks are opt-in
on a dedicated disposable node, after the basic isolation and limit probes.
"""
import errno
import io
import json
import os
import select
import signal
import sys
import time

from poc_helper import require, isolation, limits, cgroup_root, write_file, read_file, WORKSPACE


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



MEMORY_MAX = 512 << 20
WORKER_BYTES = 520 << 20


def read_small(path):
    with open(path, encoding="ascii") as source:
        raw = source.read(16385)
    require(len(raw) <= 16384, "oversize cgroup or proc reading")
    return raw


def metric_uint(raw):
    require(0 < len(raw) <= 20 and raw.isascii() and raw.isdecimal(),
            "invalid integer metric")
    result = int(raw)
    require(result < 1 << 64, "out-of-range integer metric")
    return result


def parse_memory_events(raw, required):
    parsed = {}
    for row in raw.splitlines():
        fields = row.split()
        require(len(fields) == 2 and fields[0] not in parsed,
                "malformed or duplicate event counter")
        name, value = fields
        parsed[name] = metric_uint(value)
    require(all(name in parsed for name in required), "missing event counter")
    return {name: parsed[name] for name in required}


def active_guest_swap(raw):
    rows = raw.splitlines()
    require(rows and rows[0].split() == ["Filename", "Type", "Size", "Used", "Priority"],
            "unrecognized guest swap table")
    for row in rows[1:]:
        fields = row.split()
        require(len(fields) == 5 and metric_uint(fields[2]) > 0,
                "unrecognized guest swap entry")
    return len(rows) > 1


def memory_snapshot(read_metric, pid, active_swap):
    occupants = [metric_uint(line) for line in read_metric("cgroup.procs").split()]
    require(pid in occupants, "probe PID absent from reported cgroup")
    memory = parse_memory_events(read_metric("memory.events.local"), ("max", "oom", "oom_kill"))
    swap = parse_memory_events(read_metric("memory.swap.events"), ("high", "max", "fail"))
    limit = metric_uint(read_metric("memory.max").strip())
    swap_limit = metric_uint(read_metric("memory.swap.max").strip())
    require(limit == MEMORY_MAX and swap_limit == 0, "memory or swap limit mismatch")
    try:
        swap_peak = metric_uint(read_metric("memory.swap.peak").strip())
    except FileNotFoundError:
        swap_peak = None
    return {
        "current": metric_uint(read_metric("memory.current").strip()),
        "max": limit,
        "max_events": memory["max"],
        "oom": memory["oom"],
        "oom_kill": memory["oom_kill"],
        "swap_current": metric_uint(read_metric("memory.swap.current").strip()),
        "swap_max": swap_limit,
        "swap_peak": swap_peak,
        "swap_high_events": swap["high"],
        "swap_max_events": swap["max"],
        "swap_fail_events": swap["fail"],
        "active_swap": active_swap,
    }


def memory_worker():
    deadline = time.monotonic() + 4
    block_size = 2 << 20
    page_size = os.sysconf("SC_PAGESIZE")
    blocks = []
    for _ in range(WORKER_BYTES // block_size):
        if time.monotonic() >= deadline:
            return 3
        block = bytearray(block_size)
        for offset in range(0, block_size, page_size):
            block[offset] = 1
        blocks.append(block)
    return 0


def stop_memory_worker(pid):
    try:
        os.kill(pid, signal.SIGKILL)
    except ProcessLookupError:
        pass
    return os.waitpid(pid, 0)[1]


def emit_memory_evidence(before, after, status, peak, abort=None):
    worker_signal = os.WTERMSIG(status) if os.WIFSIGNALED(status) else 0
    evidence = {"before": before, "after": after, "worker_signal": worker_signal,
                "sampled_swap_max": peak}
    if abort is not None:
        evidence["abort"] = abort
    print(json.dumps(evidence, separators=(",", ":")))


def memory_pressure():
    isolation(emit=False)
    limits(emit=False)
    require(not other_pids(), "memory probe requires an idle fixture")
    available = [line.split() for line in read_small("/proc/meminfo").splitlines()
                 if line.startswith("MemAvailable:")]
    require(len(available) == 1 and len(available[0]) == 3 and available[0][2] == "kB"
            and metric_uint(available[0][1]) >= 1024 * 1024, "guest memory headroom unverified")
    root = cgroup_root()
    original = os.stat(root)
    def read_metric(name):
        require(os.path.samestat(original, os.stat(root)), "probe cgroup changed")
        return read_small(os.path.join(root, name))

    before = memory_snapshot(read_metric, os.getpid(), active_guest_swap(read_small("/proc/swaps")))
    if before["swap_current"] or before["swap_peak"]:
        emit_memory_evidence(before, before, 0, before["swap_current"], "swap_observed")
        return
    require(before["current"] <= 128 << 20, "memory probe baseline too high")
    max_swap_seen = 0
    child = os.fork()
    if child == 0:
        code = 4
        try:
            code = memory_worker()
        finally:
            os._exit(code)

    status = None
    abort = None
    deadline = time.monotonic() + 6
    try:
        while time.monotonic() < deadline:
            sampled_swap = metric_uint(read_metric("memory.swap.current").strip())
            max_swap_seen = max(max_swap_seen, sampled_swap)
            if sampled_swap:
                abort = "swap_observed"
                status = stop_memory_worker(child)
                break
            observed = metric_uint(read_metric("memory.current").strip())
            require(observed <= MEMORY_MAX + (16 << 20),
                    "pressure exceeded the approved observable limit")
            done, state = os.waitpid(child, os.WNOHANG)
            if done == child:
                status = state
                break
            time.sleep(0.025)
        require(status is not None, "memory worker deadline expired")
        require(not other_pids(), "memory probe left residual processes")
        after = memory_snapshot(read_metric, os.getpid(), active_guest_swap(read_small("/proc/swaps")))
        emit_memory_evidence(before, after, status, max_swap_seen, abort)
    finally:
        if status is None:
            stop_memory_worker(child)

if __name__ == '__main__':
    commands = {'idle': idle, 'background-fixture': background_fixture,
                'background-detect': background_detect, 'tmpfs-pressure': tmpfs_pressure,
                'cpu-pressure': cpu_pressure, 'pid-pressure': pid_pressure,
                'memory-pressure': memory_pressure}
    try:
        require(len(sys.argv) == 2 and sys.argv[1] in commands, 'invalid behavior command')
        commands[sys.argv[1]]()
    except (ValueError, OSError, RuntimeError, KeyError, StopIteration) as exc:
        print(str(exc), file=sys.stderr)
        sys.exit(1)
