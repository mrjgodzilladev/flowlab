#!/usr/bin/env python3
"""Package the working source tree and the compiled Linux distribution."""

import argparse
import hashlib
from pathlib import Path
import stat
import subprocess
from zipfile import ZIP_DEFLATED, ZipFile, ZipInfo


def package(binary, output):
    tracked = subprocess.check_output(["git", "ls-files", "-z", "--cached", "--others", "--exclude-standard"])
    sources = {Path(name.decode()) for name in tracked.split(b"\0") if name}
    sources = {
        file for file in sources
        if file.is_file() and not file.is_symlink()
        and file.parts[0] not in {".git", ".aws", ".agents", ".codex"}
        and not file.name.startswith((".env", "flowlab-v"))
        and not any(part in {"node_modules", "test-results"} for part in file.parts)
        and ".db" not in file.suffixes and file.suffix != ".zip"
    }
    assets = {file for file in Path("frontend/dist").rglob("*") if file.is_file()}
    if Path("frontend/dist/index.html") not in assets:
        raise RuntimeError("build the frontend before packaging")
    if binary.read_bytes()[:4] != b"\x7fELF":
        raise RuntimeError("expected a compiled Linux ELF executable")
    files = {path: path for path in sources | assets}
    files[Path("bin/flowlab")] = binary
    with ZipFile(output, "x", compression=ZIP_DEFLATED, compresslevel=9) as archive:
        for name, path in sorted(files.items()):
            member = ZipInfo(f"flowlab-v0.2.0/{name.as_posix()}")
            member.create_system = 3
            member.external_attr = (stat.S_IFREG | (0o755 if name == Path("bin/flowlab") or path.stat().st_mode & 0o111 else 0o644)) << 16
            archive.writestr(member, path.read_bytes(), compress_type=ZIP_DEFLATED, compresslevel=9)
    with ZipFile(output) as archive:
        if archive.testzip() is not None or len(archive.namelist()) != len(files):
            raise RuntimeError("archive verification failed")
    with output.open("rb") as bundle:
        digest = hashlib.file_digest(bundle, "sha256").hexdigest()
    print(f"{digest}  {output.name}")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", type=Path)
    parser.add_argument("zip", type=Path)
    args = parser.parse_args()
    package(args.binary, args.zip)
