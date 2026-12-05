#!/usr/bin/env python3
"""Measure a FlowLab binary with isolated SQLite and a loopback HTTP server."""

import argparse
import concurrent.futures
import gzip
import json
import math
import os
from pathlib import Path
import socket
import subprocess
import tempfile
import time
import urllib.error
import urllib.request


def percentile(samples, fraction):
    return round(sorted(samples)[math.ceil(len(samples) * fraction) - 1], 2)


def distribution(samples):
    return {"p50_ms": percentile(samples, 0.5), "p95_ms": percentile(samples, 0.95)}


def process_sample(pid):
    prefix = Path(f"/proc/{pid}")
    memory = (prefix / "smaps_rollup").read_text().splitlines()
    stat = (prefix / "stat").read_text().rsplit(")", 1)[1].split()
    return {
        **{name.lower() + "_kib": int(next(line.split()[1] for line in memory if line.startswith(name + ":")))
           for name in ("Rss", "Pss")},
        "cpu_ticks": int(stat[11]) + int(stat[12]),
    }


def graph(count, name):
    nodes = [{"id": f"node-{i}", "type": "manual" if i == 0 else "log", "config": {}, "x": i * 12, "y": 0}
             for i in range(count)]
    edges = [{"source": nodes[i - 1]["id"], "target": nodes[i]["id"], "port": "out"}
             for i in range(1, count)]
    return {"name": name, "schema": 1, "nodes": nodes, "edges": edges}


def measure(args, directory):
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        port = sock.getsockname()[1]
    base = f"http://127.0.0.1:{port}"
    path = directory / "benchmark.db"
    command = [str(args.binary), "-port", str(port), "-data", str(path), "-frontend", str(args.assets)]
    with (directory / "server.log").open("w") as log:
        process = subprocess.Popen(command, stdout=log, stderr=log)
        try:
            for _ in range(100):
                try:
                    with urllib.request.urlopen(base + "/api/session", timeout=0.5) as response:
                        cookie = response.headers["Set-Cookie"].split(";")[0]
                        csrf = json.load(response)["csrf"]
                    break
                except OSError:
                    if process.poll() is not None:
                        raise RuntimeError("FlowLab failed to start")
                    time.sleep(0.025)
            else:
                raise RuntimeError("FlowLab did not become ready")

            def request(route, body=None, stream=False):
                headers = {"Cookie": cookie}
                if body is not None:
                    headers.update({"Content-Type": "application/json", "Origin": base, "X-FlowLab-CSRF": csrf})
                call = urllib.request.Request(base + route, None if body is None else json.dumps(body).encode(), headers)
                response = urllib.request.urlopen(call, timeout=5)
                if stream:
                    return response
                with response:
                    return json.load(response)

            def runtime():
                try:
                    return request("/api/runtime")
                except (urllib.error.HTTPError, ValueError):
                    return None

            report = {
                "idle": process_sample(process.pid), "runtime_idle": runtime(),
                "cpu_ticks_per_second": os.sysconf("SC_CLK_TCK"), "graphs": {},
            }

            def run(workflow):
                started = time.monotonic()
                execution = request(f"/api/workflows/{workflow}/runs", {"sample": "FL-202"})
                route = f"/api/runs/{execution['id']}/events"
                with request(route, stream=True) as response:
                    for line in response:
                        if line.startswith(b"data: "):
                            event = json.loads(line[6:])
                            if not event.get("node") and event.get("state") == "completed":
                                elapsed = (time.monotonic() - started) * 1000
                                break
                    else:
                        raise RuntimeError("missing terminal event")
                results = request(f"/api/runs/{execution['id']}/results")
                return elapsed, len(results)

            workflows = []
            for count in args.sizes:
                workflow = graph(count, f"Benchmark fictício {count}")
                validates = []
                for _ in range(args.runs):
                    started = time.monotonic()
                    issues = request("/api/validate", workflow)
                    validates.append((time.monotonic() - started) * 1000)
                if any(not issue["warning"] for issue in issues):
                    report["graphs"][count] = {"rejected": issues, "validation": distribution(validates)}
                    continue
                saved = request("/api/workflows", workflow)
                workflows.append(saved["id"])
                elapsed = []
                for _ in range(args.runs):
                    latency, blocks = run(saved["id"])
                    if blocks != count:
                        raise RuntimeError(f"expected {count} blocks, got {blocks}")
                    elapsed.append(latency)
                report["graphs"][count] = {"validation": distribution(validates), "terminal_observed": distribution(elapsed)}
            if len(workflows) >= 2:
                concurrent_workflows = []
                for index in range(2):
                    probe = graph(2, f"Concorrência fictícia {index + 1}")
                    probe["nodes"][1].update(type="wait", config={"milliseconds": 800})
                    concurrent_workflows.append(request("/api/workflows", probe)["id"])
                with concurrent.futures.ThreadPoolExecutor(2) as pool:
                    futures = [pool.submit(run, workflow) for workflow in concurrent_workflows]
                    for _ in range(40):
                        sample = runtime()
                        if sample is None or sample["activeRuns"] == sample["sseClients"] == 2:
                            break
                        time.sleep(0.015)
                    report["runtime_during"] = sample
                    report["process_during"] = process_sample(process.pid)
                    report["simultaneous_terminal_ms"] = [round(future.result()[0], 2) for future in futures]
            time.sleep(0.4)
            report["after"] = process_sample(process.pid)
            report["runtime_after"] = runtime()
            report["sqlite_bytes"] = path.stat().st_size
            report["wal_bytes"] = path.with_name(path.name + "-wal").stat().st_size
            report["binary_bytes"] = args.binary.stat().st_size
            files = [file for file in args.assets.rglob("*") if file.is_file()]
            report["assets_bytes"] = sum(file.stat().st_size for file in files)
            report["assets_gzip_bytes"] = sum(len(gzip.compress(file.read_bytes(), mtime=0)) for file in files)
            return report
        finally:
            process.terminate()
            process.wait(timeout=8)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", type=lambda path: Path(path).resolve())
    parser.add_argument("--assets", default=Path("frontend/dist"), type=Path)
    parser.add_argument("--sizes", nargs="+", type=int, default=[10, 50, 200])
    parser.add_argument("--runs", type=int, choices=range(3, 21), default=10)
    args = parser.parse_args()
    with tempfile.TemporaryDirectory(prefix="flowlab-benchmark-") as temporary:
        print(json.dumps(measure(args, Path(temporary)), indent=2))


if __name__ == "__main__":
    main()
