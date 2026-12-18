"""Offline, stdlib-only unit tests of the Windows portable packaging boundary."""
import argparse
import importlib.util
import json
from pathlib import Path
import struct
import tempfile
import unittest
from unittest.mock import patch
import zipfile

ROOT = Path(__file__).resolve().parents[1]
SPEC = importlib.util.spec_from_file_location("studio_pack", ROOT / "scripts" / "pack-desktop.py")
packager = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(packager)


def fixture_pe(subsystem, architecture=0x8664):
    """Structural fixture only; tests never run it or ship it."""
    data = bytearray(512)
    data[:2] = b"MZ"
    struct.pack_into("<I", data, 0x3C, 128)
    data[128:132] = b"PE\0\0"
    struct.pack_into("<HHIIIHH", data, 132, architecture, 1, 0, 0, 0, 240, 2)
    struct.pack_into("<H", data, 152, 0x20B)
    struct.pack_into("<H", data, 220, subsystem)
    return data


class PortablePackaging(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.tmp = Path(tmp.name)
        go = self.tmp / "sdk"
        go.mkdir()
        (go / "LICENSE").write_bytes(b"go license\n")
        (go / "PATENTS").write_bytes(b"go patents\n")
        vendor = go / "src/vendor/example.org/test"
        vendor.mkdir(parents=True)
        (vendor / "LICENSE").write_bytes(b"vendor license\n")
        self.args = argparse.Namespace(studio=self.tmp / "studio.bin", cli=self.tmp / "cli.bin",
                                       notices=self.tmp / "notices", go_root=go,
                                       out=self.tmp / "out", runtime_notice=None, revision="a"*40)
        self.args.studio.write_bytes(fixture_pe(2))
        self.args.cli.write_bytes(fixture_pe(3))
        self.args.notices.write_bytes(b"test notices\n")

    def test_roundtrip_and_reproducible(self):
        path = packager.pack(self.args)
        data = path.read_bytes()
        digest = packager.sha256(data).hexdigest()
        self.assertEqual(path.with_suffix(".zip.sha256").read_text(), f"{digest}  {path.name}\n")
        self.assertEqual(packager.verify(path)["sourceRevision"], self.args.revision)
        self.assertEqual(packager.pack(self.args).read_bytes(), data)
        with zipfile.ZipFile(path) as zipped:
            self.assertEqual("windows-x64", json.loads(zipped.read("BUILD.json"))["target"])
            self.assertIn("licenses/GO-VENDOR-example.org-test.txt", zipped.namelist())
            self.assertNotIn("target/", zipped.namelist())

    def test_refuses_wrong_target_or_subsystem(self):
        for binary in [b"ELF", fixture_pe(3, 0xAA64), fixture_pe(2), fixture_pe(3)[:150]]:
            with self.subTest():
                self.args.cli.write_bytes(binary)
                with self.assertRaises(ValueError):
                    packager.pack(self.args)
                self.assertFalse(any(self.args.out.glob("*.zip")))

    def test_lists_system_imports_and_rejects_unshipped_runtime_dlls(self):
        def imported(name):
            data = fixture_pe(3) + bytearray(512)
            opt = 152
            struct.pack_into("<I", data, opt + 108, 16)
            struct.pack_into("<II", data, opt + 120, 0x1000, 40)
            struct.pack_into("<IIII", data, opt + 240 + 8, 256, 0x1000, 256, 512)
            struct.pack_into("<IIIII", data, 512, 0, 0, 0, 0x1040, 0)
            data[576:576+len(name)] = name
            return data
        self.args.cli.write_bytes(imported(b"KERNEL32.dll"))
        meta = packager.verify(packager.pack(self.args))
        self.assertEqual(meta["directDllImports"]["goon.exe"], ["kernel32.dll"])
        self.args.cli.write_bytes(imported(b"libgcc_s_seh-1.dll"))
        with self.assertRaisesRegex(ValueError, "unexpected DLL dependency"):
            packager.pack(self.args)

    def test_requires_both_executables_notices_and_full_revision(self):
        for field in ["cli", "studio", "notices"]:
            with self.subTest(field=field), patch.object(self.args, field, self.tmp / "missing"):
                with self.assertRaisesRegex(ValueError, "missing file"):
                    packager.pack(self.args)
        self.args.revision = "deadbee"
        with self.assertRaisesRegex(ValueError, "full Git commit"):
            packager.pack(self.args)

    def test_verifier_rejects_tampering_or_extra_paths(self):
        path = packager.pack(self.args)
        for extra in [False, True]:
            with self.subTest(extra=extra):
                other = self.tmp / "different.zip"
                with zipfile.ZipFile(path) as base, zipfile.ZipFile(other, "w") as modified:
                    for name in base.namelist():
                        modified.writestr(name, base.read(name) + (b"edited" if name == "GET-STARTED.txt" and not extra else b""))
                    if extra:
                        modified.writestr("../not-part-of-the-bundle", b"text")
                with self.assertRaisesRegex(ValueError, "unexpected|checksum"):
                    packager.verify(other)


if __name__ == "__main__":
    unittest.main()
