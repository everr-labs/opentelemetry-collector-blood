#!/usr/bin/env python3
"""Compares what `read_buffer_size` and `write_buffer_size` do: how much one read of a socket asks for and how
much one write hands over, in the receiver and in both exporters. Without the settings each program chooses for
itself. Go hands HTTP bodies over in pieces of 32 KiB whatever is set; the port must stay within the setting.
usage: python3 -I buffers.py --go BIN --blood BIN --tool OTLPLOAD    (macOS only, needs cc)"""
import argparse
import collections
import json
import os
import subprocess
import sys
import tempfile
import time

here = os.path.dirname(os.path.abspath(__file__))
GRPC, HTTP, SINK_GRPC, SINK_HTTP = 14317, 14318, 24317, 24318


def run(binary, tool, spy, folder, read, write, body):
    """The largest read and write of each connection kind, by who talks to whom."""
    sizes = "".join(f", {k}: {v}" for k, v in (("read_buffer_size", read), ("write_buffer_size", write)) if v is not None)
    config = os.path.join(folder, "c.yaml")
    with open(config, "w") as f:
        f.write(f"""receivers: {{otlp: {{protocols: {{grpc: {{endpoint: 127.0.0.1:{GRPC}, max_recv_msg_size_mib: 64{sizes}}}}}}}}}
exporters:
  otlp_grpc: {{endpoint: 127.0.0.1:{SINK_GRPC}, compression: none, tls: {{insecure: true}}{sizes}}}
  otlp_http: {{endpoint: 'http://127.0.0.1:{SINK_HTTP}', compression: none{sizes}}}
service: {{telemetry: {{logs: {{level: error}}, metrics: {{level: none}}}}, pipelines: {{traces: {{receivers: [otlp], exporters: [otlp_grpc, otlp_http]}}}}}}
""")
    log = os.path.join(folder, "log")
    if os.path.exists(log):
        os.remove(log)
    sink = subprocess.Popen([tool, "sink", "-grpc", f"127.0.0.1:{SINK_GRPC}", "-http", f"127.0.0.1:{SINK_HTTP}"], stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True)
    sink.stdout.readline()
    c = subprocess.Popen([binary, "--config", config], env={**os.environ, "DYLD_INSERT_LIBRARIES": spy, "SPY_OUT": log})
    time.sleep(1)
    r = json.loads(subprocess.run([tool, "load", "-proto", "grpc", "-addr", f"127.0.0.1:{GRPC}", "-c", "1", "-spans", str(body), "-rate", "10", "-t", "1s"], capture_output=True, text=True, check=True).stdout)
    end = time.time() + 60
    while True:
        sink.stdin.write("\n")
        sink.stdin.flush()
        got = json.loads(sink.stdout.readline())
        if got["spans"] >= 2 * r["spans"] or time.time() > end:
            break
        time.sleep(0.05)
    for p in (c, sink):
        p.terminate()
        p.wait()
    if r["errors"] or got["spans"] != 2 * r["spans"]:
        raise SystemExit(f"{binary}: sent {r}, the sink got {got}")
    most = collections.defaultdict(int)
    for line in open(log):
        what, near, far, asked, _ = line.split()
        who = {GRPC: "receiver"}.get(int(near)) or {SINK_GRPC: "gRPC exporter", SINK_HTTP: "HTTP exporter"}.get(int(far))
        if who:
            most[who, "read" if what == "r" else "write"] = max(most[who, "read" if what == "r" else "write"], int(asked))
    return most


def main():
    p = argparse.ArgumentParser()
    for name in ("--go", "--blood", "--tool"):
        p.add_argument(name, required=True)
    a = p.parse_args()
    bad = cases = 0
    with tempfile.TemporaryDirectory(prefix="otelcol-buffers-") as folder:
        spy = os.path.join(folder, "spy.dylib")
        subprocess.run(["cc", "-dynamiclib", "-o", spy, os.path.join(here, "spy.c")], check=True)
        for read, write in ((65536, 65536), (1 << 20, 20000), (32768, 1000), (100, 100)):
            go, blood = (run(b, a.tool, spy, folder, read, write, 5000) for b in (a.go, a.blood))
            for k in sorted(set(go) | set(blood)):
                cases += 1
                same = blood[k] == write if k == ("HTTP exporter", "write") else go[k] == blood[k]
                if k == ("receiver", "read") and read < 16384:
                    same = go[k] > read and blood[k] == 16384  # both read what is left of a frame in one go
                if k == ("receiver", "write"):
                    same = max(go[k], blood[k]) <= min(write, 200)  # answers are short; which frames share a write varies
                bad += not same
                print(f"{'  ' if same else '! '}read {read} write {write}: {k[0]} {k[1]}: Go {go[k]}, Blood {blood[k]}")
    print(f"{cases} sizes, {bad} differ")
    return 1 if bad else 0


sys.exit(main())
