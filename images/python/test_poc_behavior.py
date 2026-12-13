import os
import tempfile
import unittest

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
