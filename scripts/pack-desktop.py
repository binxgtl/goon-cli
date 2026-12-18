#!/usr/bin/env python3
"""Create or verify a Windows x64 portable Studio preview. Python 3.9+, stdlib only."""
import argparse
from hashlib import sha256
import json
from pathlib import Path
import re
import struct
import subprocess
import sys
import tempfile
import zipfile

ROOT = Path(__file__).resolve().parent.parent
STUDIO, CLI = "Goon-Studio.exe", "goon.exe"
REQUIRED = {
    STUDIO, CLI, "GET-STARTED.txt", "BUILD.json", "LICENSE.txt", "NOTICE.md",
    "licenses/RUST-DEPENDENCIES.txt", "licenses/GO-LICENSE.txt",
    "licenses/GO-PATENTS.txt", "licenses/CODEX-APACHE-2.0.txt",
}
MAX_FILE = 160 * 1024 * 1024
MAX_TOTAL = 260 * 1024 * 1024
# Portable preview contains exactly two executables and no sidecar DLLs. New OS
# components should be reviewed before being added to this conservative list.
SYSTEM_DLLS = set("""
advapi32 bcrypt bcryptprimitives comctl32 comdlg32 crypt32 dbghelp dnsapi dwmapi
gdi32 imm32 iphlpapi kernel32 kernelbase msvcrt ncrypt netapi32 ntdll ole32
oleaut32 powrprof propsys psapi rpcrt4 secur32 setupapi shell32 shlwapi
synchronization ucrtbase user32 userenv uxtheme version winhttp wininet winmm
ws2_32 wtsapi32
""".split())


def checked_pe(data, expected_subsystem, label):
    """Catch wrong platform, architecture or linker subsystem before distribution."""
    if len(data) < 0x40 or data[:2] != b"MZ":
        raise ValueError(f"{label}: not a Windows PE executable")
    header = struct.unpack_from("<I", data, 0x3C)[0]
    if header < 0x40 or header + 24 + 112 > len(data) or data[header:header+4] != b"PE\0\0":
        raise ValueError(f"{label}: invalid PE header")
    machine, sections, _, _, _, opt_size, flags = struct.unpack_from("<HHIIIHH", data, header + 4)
    if machine != 0x8664 or not sections or not (flags & 2) or flags & 0x2000:
        raise ValueError(f"{label}: expected a Windows x64 executable (not a DLL)")
    opt = header + 24
    if opt_size < 112 or opt + opt_size + 40 * sections > len(data):
        raise ValueError(f"{label}: truncated optional or section headers")
    if struct.unpack_from("<H", data, opt)[0] != 0x20B:
        raise ValueError(f"{label}: expected PE32+")
    if struct.unpack_from("<H", data, opt + 68)[0] != expected_subsystem:
        raise ValueError(f"{label}: wrong subsystem (expected {expected_subsystem})")
    # Direct imports only. Runtime LoadLibrary calls cannot be inferred from a PE
    # import table. Read-only structural check; never execute an incoming binary.
    if struct.unpack_from("<I", data, opt + 108)[0] < 2:
        return []
    if opt_size < 128:
        raise ValueError(f"{label}: incomplete import directory")
    import_rva, import_len = struct.unpack_from("<II", data, opt + 120)
    if import_rva == 0 and import_len == 0:
        return []
    section = opt + opt_size

    def offset(rva, size):
        for pos in range(section, section + 40 * sections, 40):
            start, raw_size, raw_off = struct.unpack_from("<III", data, pos + 12)
            pos_in_section = rva - start
            if 0 <= pos_in_section and pos_in_section + size <= raw_size:
                result = raw_off + pos_in_section
                if result + size <= len(data):
                    return result
        raise ValueError(f"{label}: import directory is outside the PE sections")

    dlls = set()
    for i in range(min(1024, import_len // 20)):
        pos = offset(import_rva + 20 * i, 20)
        desc = struct.unpack_from("<IIIII", data, pos)
        if not any(desc):
            return sorted(dlls)
        name_start = offset(desc[3], 1)
        name_end = data.find(b"\x00", name_start, name_start + 256)
        if name_end < 0:
            raise ValueError(f"{label}: invalid DLL import name")
        name = data[name_start:name_end].decode("ascii").lower()
        if not (name.removesuffix(".dll") in SYSTEM_DLLS and name.endswith(".dll")
                or re.fullmatch(r"(?:api|ext)-ms-win-[a-z0-9-]+\.dll", name)):
            raise ValueError(f"{label}: unexpected DLL dependency {name!r}; the portable ZIP does not bundle it")
        dlls.add(name)
    raise ValueError(f"{label}: truncated or oversized PE import directory")


def read_file(path):
    if not path.is_file():
        raise ValueError(f"missing file: {path}")
    if not 0 < path.stat().st_size <= MAX_FILE:
        raise ValueError(f"empty or oversized file: {path}")
    return path.read_bytes()


def lines(data):
    return data.replace(b"\r\n", b"\n")


def checksums(files):
    return "".join(f"{sha256(data).hexdigest()}  {name}\n"
                   for name, data in sorted(files.items())).encode()


def verify(path):
    with zipfile.ZipFile(path) as archive:
        infos = archive.infolist()
        names = {i.filename for i in infos}
        if len(names) != len(infos) or len(names) > 100 or not REQUIRED | {"SHA256SUMS.txt"} <= names:
            raise ValueError("missing or duplicate portable package entries")
        # Never extract the archive or execute a binary to verify the package.
        if any(name not in REQUIRED | {"SHA256SUMS.txt"} and
               not re.fullmatch(r"licenses/[A-Za-z0-9_.-]+\.txt", name) for name in names):
            raise ValueError("unexpected file in portable package")
        if any(not 0 < i.file_size <= MAX_FILE for i in infos) or sum(i.file_size for i in infos) > MAX_TOTAL:
            raise ValueError("empty or oversized portable package entries")
        files = {i.filename: archive.read(i) for i in infos}
    expected = files.pop("SHA256SUMS.txt")
    if checksums(files) != expected:
        raise ValueError("portable package checksum mismatch")
    imports = {STUDIO: checked_pe(files[STUDIO], 2, STUDIO), CLI: checked_pe(files[CLI], 3, CLI)}
    build = json.loads(files["BUILD.json"])
    if (not isinstance(build, dict) or build.get("schema") != 1 or build.get("target") != "windows-x64"
            or build.get("directDllImports") != imports
            or not re.fullmatch(r"[a-f0-9]{40}(?:[a-f0-9]{24})?", build.get("sourceRevision", ""))
            or not re.fullmatch(r"[0-9]+\.[0-9]+\.[0-9]+", build.get("cliVersion", ""))):
        raise ValueError("invalid build metadata")
    return build


def pack(args):
    root = ROOT
    revision = args.revision or subprocess.check_output(
        ["git", "rev-parse", "--verify", "HEAD"], cwd=root, text=True).strip()
    if not re.fullmatch(r"[a-f0-9]{40}(?:[a-f0-9]{24})?", revision):
        raise ValueError("specify a full Git commit hash with --revision")
    version = json.loads((root / "package.json").read_text(encoding="utf-8"))["version"]
    if not re.fullmatch(r"[0-9]+\.[0-9]+\.[0-9]+", version):
        raise ValueError("unexpected CLI package version")
    goroot = args.go_root
    if not goroot:
        goroot = Path(subprocess.check_output(["go", "env", "GOROOT"], cwd=root, text=True).strip())
    files = {
        STUDIO: read_file(args.studio), CLI: read_file(args.cli),
        "LICENSE.txt": lines(read_file(root / "LICENSE")),
        "NOTICE.md": lines(read_file(root / "NOTICE.md")),
        "licenses/CODEX-APACHE-2.0.txt": lines(read_file(root / "licenses" / "CODEX-APACHE-2.0.txt")),
        "licenses/RUST-DEPENDENCIES.txt": lines(read_file(args.notices)),
        "licenses/GO-LICENSE.txt": lines(read_file(goroot / "LICENSE")),
        "licenses/GO-PATENTS.txt": lines(read_file(goroot / "PATENTS")),
        "GET-STARTED.txt": lines(read_file(root / "docs" / "STUDIO-QUICKSTART.txt")).replace(b"\n", b"\r\n"),
    }
    imports = {STUDIO: checked_pe(files[STUDIO], 2, STUDIO), CLI: checked_pe(files[CLI], 3, CLI)}
    for license_file in sorted((goroot / "src" / "vendor").rglob("LICENSE")):
        rel = license_file.relative_to(goroot / "src" / "vendor")
        name = "licenses/GO-VENDOR-" + "-".join(rel.parts[:-1]) + ".txt"
        if not re.fullmatch(r"licenses/[A-Za-z0-9_.-]+\.txt", name) or name in files:
            raise ValueError(f"unexpected Go vendor license path: {rel}")
        files[name] = lines(read_file(license_file))
    if args.runtime_notice:
        files["licenses/TOOLCHAIN-RUNTIME.txt"] = lines(read_file(args.runtime_notice))
    metadata = {"schema": 1, "target": "windows-x64", "cliVersion": version,
                "sourceRevision": revision, "distribution": "portable-preview", "directDllImports": imports}
    files["BUILD.json"] = (json.dumps(metadata, indent=2, sort_keys=True) + "\n").encode()
    files["SHA256SUMS.txt"] = checksums(files)
    args.out.mkdir(parents=True, exist_ok=True)
    path = args.out / f"Goon-Studio-{version}-{revision[:12]}-windows-x64.zip"
    # Build and verify a temporary archive before replacing any previous artifact.
    with tempfile.TemporaryDirectory(prefix=".goon-pack-", dir=args.out) as temp:
        staged = Path(temp) / path.name
        with zipfile.ZipFile(staged, "w") as archive:
            for name, data in sorted(files.items()):
                entry = zipfile.ZipInfo(name, (1980, 1, 1, 0, 0, 0))
                entry.create_system = 3
                entry.external_attr = (0o100755 if name in {CLI, STUDIO} else 0o100644) << 16
                archive.writestr(entry, data, compress_type=zipfile.ZIP_DEFLATED, compresslevel=9)
        verify(staged)
        digest = sha256(staged.read_bytes()).hexdigest()
        sidecar = Path(temp) / (path.name + ".sha256")
        sidecar.write_bytes(f"{digest}  {path.name}\n".encode())
        staged.replace(path)
        sidecar.replace(args.out / sidecar.name)
    return path


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    subs = parser.add_subparsers(required=True, dest="command")
    create = subs.add_parser("pack", help="pack already-built Studio and CLI binaries")
    create.add_argument("--studio", required=True, type=Path, help="Windows x64 GUI executable")
    create.add_argument("--cli", required=True, type=Path, help="matching Windows x64 CLI executable")
    create.add_argument("--go-root", type=Path, help="Go SDK used for Studio (default: go env GOROOT)")
    create.add_argument("--notices", type=Path, default=ROOT / "THIRD-PARTY-NOTICES.txt")
    create.add_argument("--runtime-notice", type=Path, help="additional linked toolchain runtime notice")
    create.add_argument("--revision", help="full Git commit used to build the executables (default: HEAD)")
    create.add_argument("--out", type=Path, default=ROOT / "dist" / "studio")
    check = subs.add_parser("verify", help="check archive integrity, architecture and required contents")
    check.add_argument("zip", type=Path)
    args = parser.parse_args()
    try:
        print(pack(args) if args.command == "pack" else json.dumps(verify(args.zip), sort_keys=True))
    except (OSError, ValueError, KeyError, zipfile.BadZipFile, subprocess.CalledProcessError) as err:
        parser.exit(1, f"pack-desktop: {err}\n")


if __name__ == "__main__":
    main()
