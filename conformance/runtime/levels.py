#!/usr/bin/env python3
"""Compares what `compression` and `compression_params::level` do. One collector sends the same request through an
exporter for every coding and level. What arrives has to decode to the same bytes from every one of them, a level
that Go tells apart from its neighbor has to be told apart here, and no level may give up more size than ALLOWED.
usage: python3 -I levels.py --go BIN --blood BIN --tool OTLPLOAD    (Python 3.14 or later, for zstd)"""
import argparse
import gzip
import http.server
import json
import os
import subprocess
import sys
import tempfile
import threading
import time
import zlib
from compression import zstd

GRPC, SINK = 14317, 24318
LEVELS = {"gzip": range(-2, 10), "zlib": range(-2, 10), "deflate": (-2, 1, 9), "zstd": (-7, 0, 1, 2, 3, 5, 6, 9, 10, 19, 22), "snappy": (0,), "x-snappy-framed": (0,), "lz4": (0,), "none": (0,)}
DECODE = {"gzip": gzip.decompress, "zlib": zlib.decompress, "deflate": zlib.decompress, "zstd": zstd.decompress, "none": bytes}
ALLOWED = 1.1


class Sink(http.server.BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"
    got = {}

    def do_POST(self):
        body = self.rfile.read(int(self.headers["Content-Length"])) if self.headers["Content-Length"] else self.chunks()
        Sink.got[self.path.split("/")[1]] = (self.headers["Content-Encoding"], body)
        self.send_response(200)
        self.send_header("Content-Type", "application/x-protobuf")
        self.send_header("Content-Length", "0")
        self.end_headers()

    def chunks(self):
        out = b""
        while size := int(self.rfile.readline(), 16):
            out += self.rfile.read(size)
            self.rfile.readline()
        self.rfile.readline()
        return out

    def log_message(self, *_):
        pass


def run(binary, tool, folder, spans):
    names = [(c, n) for c, ns in LEVELS.items() for n in ns]
    exporters = "".join(f"  otlp_http/{c}_{n + 100}: {{endpoint: 'http://127.0.0.1:{SINK}/{c}_{n}', compression: {c}{f', compression_params: {{level: {n}}}' if n else ''}, sending_queue: {{enabled: false}}}}\n" for c, n in names)
    config = os.path.join(folder, "c.yaml")
    with open(config, "w") as f:
        f.write(f"receivers: {{otlp: {{protocols: {{grpc: {{endpoint: 127.0.0.1:{GRPC}, max_recv_msg_size_mib: 64}}}}}}}}\nexporters:\n{exporters}"
                f"service: {{telemetry: {{logs: {{level: error}}, metrics: {{level: none}}}}, pipelines: {{traces: {{receivers: [otlp], exporters: [{', '.join(f'otlp_http/{c}_{n + 100}' for c, n in names)}]}}}}}}\n")
    Sink.got = {}
    c = subprocess.Popen([binary, "--config", config])
    time.sleep(1)
    r = json.loads(subprocess.run([tool, "load", "-proto", "grpc", "-addr", f"127.0.0.1:{GRPC}", "-c", "1", "-spans", str(spans), "-rate", "1", "-t", "100ms"], capture_output=True, text=True, check=True).stdout)
    end = time.time() + 20
    while len(Sink.got) < len(names) and time.time() < end:
        time.sleep(0.05)
    c.terminate()
    c.wait()
    if r["errors"] or len(Sink.got) != len(names):
        raise SystemExit(f"{binary}: {r}, {len(Sink.got)} of {len(names)} exporters delivered")
    return Sink.got


def main():
    p = argparse.ArgumentParser()
    for name in ("--go", "--blood", "--tool"):
        p.add_argument(name, required=True)
    a = p.parse_args()
    server = http.server.ThreadingHTTPServer(("127.0.0.1", SINK), Sink)
    threading.Thread(target=server.serve_forever, daemon=True).start()
    cases = bad = 0
    with tempfile.TemporaryDirectory(prefix="otelcol-levels-") as folder:
        for spans in (100, 5000):
            go, blood = (run(b, a.tool, folder, spans) for b in (a.go, a.blood))
            for c, ns in LEVELS.items():
                last = None
                for n in ns:
                    cases += 1
                    k = f"{c}_{n}"
                    size = {who: len(got[k][1]) for who, got in (("go", go), ("blood", blood))}
                    wrong = []
                    if go[k][0] != blood[k][0]:
                        wrong.append(f"Content-Encoding {go[k][0]} and {blood[k][0]}")
                    if c in DECODE and DECODE[c](blood[k][1]) != blood["none_0"][1]:
                        wrong.append("decodes to something else")
                    if size["blood"] > size["go"] * ALLOWED:
                        wrong.append("larger than Go's")
                    if last and (last["go"] == size["go"]) != (last["blood"] == size["blood"]):
                        wrong.append("told apart from the level before in one of them only")
                    last = size
                    bad += bool(wrong)
                    print(f"{'! ' if wrong else '  '}{spans} spans, {c} {n}: Go {size['go']}, Blood {size['blood']} {'; '.join(wrong)}")
    server.shutdown()
    print(f"{cases} levels, {bad} differ")
    return 1 if bad else 0


sys.exit(main())
