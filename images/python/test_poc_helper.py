import io
import os
import tempfile
import unittest

import poc_helper as h


class HelperTests(unittest.TestCase):
    def setUp(self):
        self.tmp = tempfile.TemporaryDirectory()
        self.addCleanup(self.tmp.cleanup)
        self.root = self.tmp.name

    def test_binary_roundtrip_and_atomic_replace(self):
        for data in (b"\x00\xff\n", b"replacement"):
            h.write_file(self.root, "data", io.BytesIO(data))
            out = io.BytesIO()
            h.read_file(self.root, "data", out)
            self.assertEqual(out.getvalue(), data)
        self.assertEqual(os.listdir(self.root), ["data"])

    def test_negative(self):
        h.write_file(self.root, "data", io.BytesIO(b"safe"))
        os.link(self.root + "/data", self.root + "/hard")
        os.symlink("/etc/passwd", self.root + "/sym")
        os.symlink("/etc", self.root + "/parent")
        os.mkfifo(self.root + "/fifo")
        for path in ("", "/etc/passwd", "../x", "a//b", "sym", "parent/passwd", "hard", "fifo", "data"):
            for op in (lambda: h.read_file(self.root, path, io.BytesIO()), lambda: h.write_file(self.root, path, io.BytesIO(b"x"))):
                with self.subTest(path=path), self.assertRaises((ValueError, OSError)):
                    op()

    def test_oversize_preserves_previous(self):
        h.write_file(self.root, "data", io.BytesIO(b"old"))
        with self.assertRaises(ValueError):
            h.write_file(self.root, "data", io.BytesIO(b"x" * (h.LIMIT + 1)))
        with open(self.root + "/data", "rb") as f:
            self.assertEqual(f.read(), b"old")
        self.assertEqual(os.listdir(self.root), ["data"])

    def test_writable_parent_rejected(self):
        os.mkdir(self.root + "/unsafe", 0o700)
        os.chmod(self.root + "/unsafe", 0o777)
        with self.assertRaises(ValueError):
            h.write_file(self.root, "unsafe/x", io.BytesIO(b"data"))
        self.assertEqual(os.listdir(self.root + "/unsafe"), [])

    def test_nested(self):
        os.mkdir(self.root + "/sub")
        h.write_file(self.root, "sub/x", io.BytesIO(b"data"))
        b = io.BytesIO()
        h.read_file(self.root, "sub/x", b)
        self.assertEqual(b.getvalue(), b"data")


if __name__ == "__main__":
    unittest.main()
