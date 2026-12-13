import os
import tempfile
import unittest

import poc_behavior as behavior
from poc_behavior import other_pids, process_identity


class BehaviorTests(unittest.TestCase):
    def test_idle_and_residual(self):
        with tempfile.TemporaryDirectory() as proc:
            for name in ('1', '20', 'self', 'status'):
                os.mkdir(os.path.join(proc, name))
            self.assertEqual(other_pids(proc, 20), [])
            for name in ('5', '100'):
                os.mkdir(os.path.join(proc, name))
            self.assertEqual(other_pids(proc, 20), [5, 100])

    def test_missing_identity_is_not_idle(self):
        with tempfile.TemporaryDirectory() as proc:
            with self.assertRaises(RuntimeError):
                other_pids(proc, 20)
            os.mkdir(os.path.join(proc, '1'))
            with self.assertRaises(RuntimeError):
                other_pids(proc, 20)

    def test_proc_identity_with_parentheses(self):
        with tempfile.TemporaryDirectory() as proc:
            os.mkdir(os.path.join(proc, '20'))
            fields = ['S', '1', '20', '20'] + ['0'] * 15 + ['12345']
            with open(os.path.join(proc, '20', 'stat'), 'w', encoding='ascii') as f:
                f.write('20 (test (comm)) ' + ' '.join(fields))
            self.assertEqual(process_identity(20, proc), (1, 20, 12345))


class MemoryPressureParsingTests(unittest.TestCase):
    def test_strict_cgroup_event_values(self):
        values = behavior.parse_memory_events("max 4\nfoo 2\noom 1\noom_kill 0\n", ("max", "oom", "oom_kill"))
        self.assertEqual(values, {"max": 4, "oom": 1, "oom_kill": 0})
        for lines in (
            "max 4\nmax 9\noom 1\noom_kill 0\n",
            "max 4\noom 1\n",
            "max -4\noom 1\noom_kill 0\n",
            "max 18446744073709551616\noom 1\noom_kill 0\n",
        ):
            with self.subTest(lines=lines):
                with self.assertRaises(RuntimeError):
                    behavior.parse_memory_events(lines, ("max", "oom", "oom_kill"))

    def test_guest_swap_entries_distinguish_available_and_absent(self):
        header = "Filename Type Size Used Priority\n"
        self.assertFalse(behavior.active_guest_swap(header))
        self.assertTrue(behavior.active_guest_swap(header + "/swapfile file 1000 0 -2\n"))
        with self.assertRaises(RuntimeError):
            behavior.active_guest_swap("unexpected\n")

    def test_cgroup_membership_and_limits_checked_before_snapshot(self):
        files = {
            "cgroup.procs": "42\n",
            "memory.current": "17000000\n",
            "memory.max": "536870912\n",
            "memory.events.local": "max 0\noom 0\noom_kill 0\n",
            "memory.swap.current": "0\n",
            "memory.swap.max": "0\n",
            "memory.swap.peak": "0\n",
            "memory.swap.events": "high 0\nmax 0\nfail 0\n",
        }
        snapshot = behavior.memory_snapshot(files.__getitem__, 42, True)
        self.assertEqual(snapshot["current"], 17000000)
        self.assertEqual(snapshot["swap_peak"], 0)
        files["cgroup.procs"] = "45\n"
        with self.assertRaises(RuntimeError):
            behavior.memory_snapshot(files.__getitem__, 42, True)
        files["cgroup.procs"] = "42\n"
        files["memory.swap.max"] = "max\n"
        with self.assertRaises(RuntimeError):
            behavior.memory_snapshot(files.__getitem__, 42, True)
