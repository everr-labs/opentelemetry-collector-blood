#!/usr/bin/env python3
"""Compares the Go collector with the port on the same configuration files.

usage: python3 -I bench.py --go BIN --blood BIN --tool OTLPLOAD [--repeat N] [--seconds N] [--only NAME,...] [--out FILE]

The two take turns, one collector at a time, on the same ports with the same file. A run starts a
collector and a sink, warms up for a second, sends load, and waits until the sink has every span
that was accepted; a run that loses or repeats a span is an error. CPU time is the collector's own,
from the first request to the last delivery. The load generator, the sink and the collector share
the machine, so throughput is what this machine gives the three together.
"""
import argparse
import json
import os
import platform
import re
import shutil
import statistics
import subprocess
import sys
import tempfile
import threading
import time

GRPC, HTTP, SINK_GRPC, SINK_HTTP = 14317, 14318, 24317, 24318
RECEIVER = f"receivers: {{otlp: {{protocols: {{grpc: {{endpoint: 127.0.0.1:{GRPC}}}, http: {{endpoint: 127.0.0.1:{HTTP}}}}}}}}}\n"
QUEUE = "sending_queue: {sizer: items, queue_size: 500000, block_on_overflow: true, num_consumers: 10, batch: {min_size: 8192, flush_timeout: 200ms}}"
QUIET = "telemetry: {logs: {level: error}, metrics: {level: none}}"


def to_grpc(compression):
    return RECEIVER + f"exporters: {{otlp_grpc: {{endpoint: 127.0.0.1:{SINK_GRPC}, tls: {{insecure: true}}, compression: {compression}, {QUEUE}}}}}\nservice: {{{QUIET}, pipelines: {{traces: {{receivers: [otlp], exporters: [otlp_grpc]}}}}}}\n"


def to_http(compression):
    return RECEIVER + f"exporters: {{otlp_http: {{endpoint: 'http://127.0.0.1:{SINK_HTTP}', compression: {compression}, {QUEUE}}}}}\nservice: {{{QUIET}, pipelines: {{traces: {{receivers: [otlp], exporters: [otlp_http]}}}}}}\n"


# The queue counts batches of 8,192 spans. It is short, so that a full one slows the senders down before the memory
# limiter has to refuse data: compression is slower than the load, for both collectors.
CLASSIC = RECEIVER + f"processors: {{memory_limiter: {{check_interval: 1s, limit_mib: 4000}}, batch: }}\nexporters: {{otlp_grpc: {{endpoint: 127.0.0.1:{SINK_GRPC}, tls: {{insecure: true}}, sending_queue: {{queue_size: 50, block_on_overflow: true}}}}}}\n" \
    f"service: {{telemetry: {{logs: {{level: error}}}}, pipelines: {{traces: {{receivers: [otlp], processors: [memory_limiter, batch], exporters: [otlp_grpc]}}}}}}\n"
RECEIVE = RECEIVER + f"exporters: {{nop: }}\nservice: {{{QUIET}, pipelines: {{traces: {{receivers: [otlp], exporters: [nop]}}}}}}\n"
DEBUG = RECEIVER + f"exporters: {{debug: {{verbosity: detailed, use_internal_logger: false, sampling_initial: 100000000}}}}\nservice: {{{QUIET}, pipelines: {{traces: {{receivers: [otlp], exporters: [debug]}}}}}}\n"

# name: title, configuration, load options, whether a sink counts
RUNS = {
    "receive_grpc": ("Receive gRPC, discard", RECEIVE, ["-proto", "grpc"], False),
    "receive_http": ("Receive HTTP/protobuf, discard", RECEIVE, ["-proto", "http"], False),
    "receive_json": ("Receive HTTP/JSON, discard", RECEIVE, ["-proto", "json"], False),
    "grpc_grpc": ("gRPC in, batch, gRPC out", to_grpc("none"), ["-proto", "grpc"], True),
    "http_http": ("HTTP in, batch, HTTP out", to_http("none"), ["-proto", "http"], True),
    "json_grpc": ("JSON in, batch, gRPC out", to_grpc("none"), ["-proto", "json"], True),
    "gzip_gzip": ("gRPC gzip in, batch, gRPC gzip out", to_grpc("gzip"), ["-proto", "grpc", "-gzip"], True),
    "classic": ("Typical file: memory_limiter, batch, gzip out, metrics on", CLASSIC, ["-proto", "grpc"], True),
    "debug": ("gRPC in, detailed debug text", DEBUG, ["-proto", "grpc"], False),
    "steady": ("Typical file at 1,000 requests/s (100,000 spans/s)", CLASSIC, ["-proto", "grpc", "-rate", "1000"], True),
}


def cpu_seconds(pid):
    text = subprocess.run(["ps", "-o", "cputime=", "-p", str(pid)], capture_output=True, text=True).stdout.strip()
    total = 0.0
    days, _, rest = text.rpartition("-")
    for part in rest.split(":"):
        total = total * 60 + float(part)
    return total + (int(days) * 86400 if days else 0)


def rss_mib(pid):
    text = subprocess.run(["ps", "-o", "rss=", "-p", str(pid)], capture_output=True, text=True).stdout.strip()
    return int(text or 0) / 1024


class Collector:
    def __init__(self, binary, config, folder):
        path = os.path.join(folder, "config.yaml")
        with open(path, "w") as f:
            f.write(config)
        self.log = open(os.path.join(folder, "collector.log"), "w+b")
        # What it prints on standard output goes into a pipe that is emptied; Go cannot sync /dev/null.
        drain = subprocess.Popen(["cat"], stdin=subprocess.PIPE, stdout=subprocess.DEVNULL)
        self.started = time.perf_counter()
        self.process = subprocess.Popen([binary, "--config", path], stdout=drain.stdin, stderr=self.log)
        drain.stdin.close()
        self.pid = self.process.pid

    def wait_port(self, port):
        import socket
        while True:
            try:
                socket.create_connection(("127.0.0.1", port), 1).close()
                return (time.perf_counter() - self.started) * 1000
            except OSError:
                if self.process.poll() is not None:
                    raise SystemExit("the collector stopped: " + open(self.log.name).read())

    def stop(self):
        """Ends it and gives back its peak memory in MiB."""
        self.process.terminate()
        _, code, usage = os.wait4(self.pid, 0)
        self.process.returncode = code
        self.log.close()
        if code:
            raise SystemExit(f"exit code {code}: " + open(self.log.name).read()[:2000])
        text = open(self.log.name).read()
        if text.strip():
            print("    logged:", text.strip()[:300], file=sys.stderr)
        return usage.ru_maxrss / (1 << 20 if sys.platform == "darwin" else 1 << 10)


class Sink:
    def __init__(self, tool):
        self.process = subprocess.Popen([tool, "sink", "-grpc", f"127.0.0.1:{SINK_GRPC}", "-http", f"127.0.0.1:{SINK_HTTP}"], stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True)
        self.process.stdout.readline()

    def totals(self):
        self.process.stdin.write("\n")
        self.process.stdin.flush()
        return json.loads(self.process.stdout.readline())

    def wait(self, spans, seconds=30):
        end = time.time() + seconds
        while True:
            t = self.totals()
            if t["spans"] >= spans or time.time() > end:
                return t
            time.sleep(0.01)

    def stop(self):
        self.process.terminate()
        self.process.wait()


def one(binary, a, config, options, counted, folder):
    sink = Sink(a.tool) if counted else None
    c = Collector(binary, config, folder)
    c.wait_port(GRPC)
    c.wait_port(HTTP)
    port = GRPC if "grpc" in options else HTTP
    base = [a.tool, "load", "-addr", f"127.0.0.1:{port}", "-c", str(a.calls), "-body", a.json, *options]
    warm = json.loads(subprocess.run([*base, "-t", "1s"], capture_output=True, text=True, check=True).stdout)
    sent = warm["spans"]
    if sink:
        sink.wait(sent)
    before = cpu_seconds(c.pid)
    seen, done = [], threading.Event()

    def watch():
        while not done.wait(0.25):
            seen.append(rss_mib(c.pid))
    t = threading.Thread(target=watch)
    t.start()
    begin = time.perf_counter()
    r = json.loads(subprocess.run([*base, "-t", f"{a.seconds}s"], capture_output=True, text=True, check=True).stdout)
    sent += r["spans"]
    if sink:
        got = sink.wait(sent)
    took = time.perf_counter() - begin
    cpu = cpu_seconds(c.pid) - before
    done.set()
    t.join()
    if sink:
        time.sleep(0.3)
        got = sink.totals()
        sink.stop()
        if got["spans"] != sent:
            raise SystemExit(f"sent {sent} spans, the sink has {got['spans']}")
    peak = c.stop()
    if r["errors"]:
        raise SystemExit(f"{r['errors']} failed requests: {r.get('last_error')}")
    return {"spans_per_s": r["spans"] / (took if sink else r["seconds"]), "cpu_us_per_request": cpu / r["requests"] * 1e6, "cores": cpu / took, "p50_ms": r["p50_ms"], "p99_ms": r["p99_ms"],
            "rss_mib": statistics.median(seen) if seen else 0, "peak_rss_mib": peak, "requests": r["requests"]}


def small(binary, folder):
    """Figures without load: start-up, validation, idle memory."""
    path = os.path.join(folder, "small.yaml")
    with open(path, "w") as f:
        f.write(CLASSIC)
    start = time.perf_counter()
    subprocess.run([binary, "validate", "--config", path], check=True, capture_output=True)
    validate = (time.perf_counter() - start) * 1000
    c = Collector(binary, CLASSIC, folder)
    ready = c.wait_port(GRPC)
    time.sleep(2)
    idle, before = rss_mib(c.pid), cpu_seconds(c.pid)
    time.sleep(3)
    busy = (cpu_seconds(c.pid) - before) / 3 * 100
    c.stop()
    return {"ready_ms": ready, "validate_ms": validate, "idle_rss_mib": idle, "idle_cpu_percent": busy, "binary_mib": os.path.getsize(binary) / (1 << 20)}


def main():
    p = argparse.ArgumentParser()
    for name in ("--go", "--blood", "--tool"):
        p.add_argument(name, required=True)
    p.add_argument("--json", default=os.path.join(os.path.dirname(os.path.abspath(__file__)), "request.json"), help="the request of the JSON runs, the same 100 spans as the protobuf one")
    p.add_argument("--repeat", type=int, default=5)
    p.add_argument("--seconds", type=int, default=8)
    p.add_argument("--calls", type=int, default=64)
    p.add_argument("--only", default="")
    p.add_argument("--out", default="results.json")
    p.add_argument("--note", default="", help="what the reader of the report should know about this run")
    a = p.parse_args()
    a.json = os.path.abspath(a.json)
    names = [n for n in RUNS if not a.only or n in a.only.split(",")]
    chip = subprocess.run(["sysctl", "-n", "machdep.cpu.brand_string"], capture_output=True, text=True).stdout.strip() or platform.processor()
    made = subprocess.run(["go", "version", a.go], capture_output=True, text=True).stdout.split()
    blood = subprocess.run(["blood", "--version"], capture_output=True, text=True).stdout.split() if shutil.which("blood") else []
    out = {"date": time.strftime("%Y-%m-%d"), "go_version": made[-1] if made else "go", "blood_version": blood[1] if len(blood) > 1 else "0.0.25", "machine": f"{chip}, {os.cpu_count()} cores, {platform.system()} {platform.release()}", "seconds": a.seconds, "repeat": a.repeat, "calls": a.calls, "note": a.note, "runs": {}, "small": {}}
    sides = (("go", a.go), ("blood", a.blood))
    with tempfile.TemporaryDirectory(prefix="otelcol-bench-") as folder:
        if not a.only or "small" in a.only.split(","):
            rows = {who: [] for who, _ in sides}
            for i in range(a.repeat + 1):
                for who, binary in sides if i % 2 else sides[::-1]:
                    got = small(os.path.abspath(binary), folder)
                    if i:
                        rows[who].append(got)  # the first round reads the binaries from disk
            out["small"] = {who: {k: statistics.median(r[k] for r in rs) for k in rs[0]} for who, rs in rows.items()}
            print("small", json.dumps(out["small"]))
        for name in names:
            title, config, options, counted = RUNS[name]
            rows = {who: [] for who, _ in sides}
            for i in range(a.repeat):
                for who, binary in sides if i % 2 else sides[::-1]:
                    rows[who].append(one(os.path.abspath(binary), a, config, options, counted, folder))
            mid = {who: {k: statistics.median(r[k] for r in rs) for k in rs[0]} for who, rs in rows.items()}
            spread = {who: {k: [min(r[k] for r in rs), max(r[k] for r in rs)] for k in rs[0]} for who, rs in rows.items()}
            out["runs"][name] = {"title": title, "median": mid, "range": spread}
            print(f"{title}")
            for who in mid:
                m = mid[who]
                print(f"  {who:6} {m['spans_per_s']:12,.0f} spans/s  {m['cpu_us_per_request']:8.1f} µs CPU/request  {m['cores']:5.2f} cores  p50 {m['p50_ms']:7.2f} ms  p99 {m['p99_ms']:7.2f} ms  RSS {m['rss_mib']:7.1f} MiB  peak {m['peak_rss_mib']:7.1f}", flush=True)
            with open(a.out, "w") as f:
                json.dump(out, f, indent=1)
    with open(a.out, "w") as f:
        json.dump(out, f, indent=1)


main()
