"""Phase 0 fixture only; not an approved production supervisor."""
import os
import signal
import time


def reap():
    while True:
        try:
            pid, _ = os.waitpid(-1, os.WNOHANG)
            if not pid:
                return
        except ChildProcessError:
            return


if __name__ == "__main__":
    signal.signal(signal.SIGTERM, lambda *_: exit(0))
    while True:
        reap()
        time.sleep(0.1)
