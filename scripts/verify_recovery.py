#!/usr/bin/env python3
"""Validate a SQLite V1 upgrade and restore through the real backup CLI."""

import argparse
import json
from pathlib import Path
import sqlite3
import subprocess
from tempfile import TemporaryDirectory


def backup(binary, source, target):
    subprocess.run([binary, "-data", str(source), "-backup", str(target)], check=True)
    if target.stat().st_mode & 0o077:
        raise RuntimeError("backup permissions are too broad")


def verify(baseline, current):
    with TemporaryDirectory(prefix="flowlab-recovery-") as temporary:
        directory = Path(temporary)
        source, upgraded, restored = (directory / name for name in ("v1.db", "upgraded.db", "restored.db"))
        backup(baseline, directory / "initial.db", source)
        workflow = json.dumps({
            "id": "fixture", "name": "Pedido A-042", "schema": 1, "revision": 1,
            "nodes": [{"id": "manual", "type": "manual", "config": {}, "x": 0, "y": 0}],
            "edges": [],
        }).encode()
        with sqlite3.connect(source) as db:
            db.execute("INSERT INTO workflows VALUES('fixture',1,?)", (workflow,))
            db.executemany("INSERT INTO runs VALUES(?, 'fixture', ?, ?, '2026-12-01T00:00:00Z')",
                           [("finished", "completed", workflow), ("stopped", "running", workflow)])
        backup(current, source, upgraded)
        backup(current, upgraded, restored)
        with sqlite3.connect(restored) as db:
            checks = [
                (db.execute("PRAGMA integrity_check").fetchone(), ("ok",)),
                (db.execute("PRAGMA user_version").fetchone(), (2,)),
                (db.execute("SELECT body FROM workflow_revisions").fetchone(), (workflow,)),
                (db.execute("SELECT state FROM runs ORDER BY id").fetchall(), [("completed",), ("interrupted",)]),
                (db.execute("SELECT state FROM events WHERE run='stopped'").fetchall(), [("interrupted",)]),
            ]
            for actual, expected in checks:
                if actual != expected:
                    raise RuntimeError(f"restore mismatch: {actual!r}, expected {expected!r}")
    print("V1 migration, interrupted-run recovery, backup and isolated restoration passed.")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("baseline", type=lambda name: str(Path(name).resolve()))
    parser.add_argument("current", type=lambda name: str(Path(name).resolve()))
    options = parser.parse_args()
    verify(options.baseline, options.current)
