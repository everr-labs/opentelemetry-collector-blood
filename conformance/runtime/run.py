#!/usr/bin/env python3
"""Sends the same requests to the Go collector and to the port and compares what comes back.

usage: python3 -I run.py --go BIN --blood BIN --tool OTLPLOAD [--count N] [--seed N] [--show N]

Compared: HTTP status, headers and body; gRPC code, message, metadata and body; the detailed debug
output of everything the pipelines took in; the receiver and exporter counters.
"""
import argparse
import base64
import collections
import gzip
import http.client
import json
import os
import random
import re
import signal
import subprocess
import tempfile
import time
import urllib.request
import zlib

CONFIG = """
receivers:
  otlp:
    protocols:
      grpc: {{endpoint: 127.0.0.1:{grpc}, max_recv_msg_size_mib: 1}}
      http: {{endpoint: 127.0.0.1:{http}, max_request_body_size: 200000, cors: {{allowed_origins: ["http://a.*"], max_age: 9}}, response_headers: {{x-one: two}}}}
exporters:
  debug: {{verbosity: detailed, use_internal_logger: false, output_paths: [{out}], sampling_initial: 1000000}}
service:
  telemetry: {{logs: {{level: error}}, metrics: {{readers: [{{pull: {{exporter: {{prometheus: {{host: 127.0.0.1, port: {metrics}}}}}}}}}]}}}}
  pipelines:
    traces: {{receivers: [otlp], exporters: [debug]}}
    metrics: {{receivers: [otlp], exporters: [debug]}}
    logs: {{receivers: [otlp], exporters: [debug]}}
"""

SERVICES = {
    "traces": "/opentelemetry.proto.collector.trace.v1.TraceService/Export",
    "metrics": "/opentelemetry.proto.collector.metrics.v1.MetricsService/Export",
    "logs": "/opentelemetry.proto.collector.logs.v1.LogsService/Export",
}


class Gen:
    def __init__(self, seed):
        self.r = random.Random(seed)

    def pick(self, *options):
        return self.r.choice(options)

    def value(self, depth=0):
        kind = self.r.randrange(8 if depth < 3 else 5)
        if kind == 0:
            return {"stringValue": self.pick("", "x", "a b", "\u00e9\u20ac", "\"q\"\n", "\u0007")}
        if kind == 1:
            return {"intValue": self.pick("7", 7, "-1", str(2**63 - 1))}
        if kind == 2:
            return {"doubleValue": self.pick(1.5, 0, -2e300, "NaN", "Infinity", 3)}
        if kind == 3:
            return {"boolValue": self.pick(True, False)}
        if kind == 4:
            return {"bytesValue": self.pick("", "AQID", "/w==")}
        if kind in (5, 6):
            return {"arrayValue": {"values": [self.value(depth + 1) for _ in range(self.r.randrange(3))]}}
        return {"kvlistValue": {"values": self.attributes(depth + 1)}}

    def attributes(self, depth=0):
        return [{"key": self.pick("a", "b.c", "service.name", ""), "value": self.value(depth)} for _ in range(self.r.randrange(4))]

    def when(self):
        return self.pick("0", "1544712660000000000", 1544712660123456789, "1")

    def ids(self, n):
        return "".join(self.r.choice("0123456789abcdefABCDEF") for _ in range(n)) if self.r.random() < 0.95 else self.pick("", "zz", "abc")

    def some(self, pairs):
        return {k: v for k, v in pairs if self.r.random() < 0.6}

    def span(self):
        return self.some([
            ("traceId", self.ids(32)), ("spanId", self.ids(16)), ("parentSpanId", self.ids(16)), ("name", self.pick("x", "op")),
            ("kind", self.pick(0, 1, 2, 5, 9, "SPAN_KIND_CLIENT")), ("startTimeUnixNano", self.when()), ("endTimeUnixNano", self.when()),
            ("attributes", self.attributes()), ("traceState", "k=v"), ("flags", 257), ("droppedAttributesCount", 3),
            ("events", [self.some([("name", "e"), ("timeUnixNano", self.when()), ("attributes", self.attributes())]) for _ in range(self.r.randrange(3))]),
            ("links", [self.some([("traceId", self.ids(32)), ("spanId", self.ids(16)), ("attributes", self.attributes())])]),
            ("status", self.some([("code", self.pick(0, 1, 2, 3)), ("message", "bad")])), ("unknown", {"x": [1]}),
        ])

    def log(self):
        return self.some([
            ("timeUnixNano", self.when()), ("observedTimeUnixNano", self.when()), ("severityNumber", self.pick(0, 9, 17, 99)),
            ("severityText", "Info"), ("body", self.value()), ("attributes", self.attributes()), ("traceId", self.ids(32)),
            ("spanId", self.ids(16)), ("flags", 1), ("eventName", "ev"),
        ])

    def point(self):
        return self.some([("attributes", self.attributes()), ("startTimeUnixNano", self.when()), ("timeUnixNano", self.when()),
                          self.pick(("asDouble", 1.25), ("asInt", "12")), ("flags", self.pick(0, 1))])

    def metric(self):
        points = [self.point() for _ in range(self.r.randrange(3))]
        hist = [self.some([("count", "3"), ("sum", 4.5), ("bucketCounts", ["1", "2"]), ("explicitBounds", [1.0]), ("min", 0.5), ("max", 9), ("timeUnixNano", self.when())])]
        expo = [self.some([("count", 3), ("scale", 2), ("zeroCount", 1), ("positive", {"offset": 1, "bucketCounts": [1, 2]}), ("sum", 1)])]
        summary = [self.some([("count", 3), ("sum", 4), ("quantileValues", [{"quantile": 0.5, "value": 2}])])]
        kind = self.pick(("gauge", {"dataPoints": points}), ("sum", {"dataPoints": points, "aggregationTemporality": 2, "isMonotonic": True}),
                         ("histogram", {"dataPoints": hist, "aggregationTemporality": 1}), ("exponentialHistogram", {"dataPoints": expo}), ("summary", {"dataPoints": summary}))
        return dict(self.some([("name", "m"), ("description", "d"), ("unit", "By")]), **dict([kind]))

    def doc(self, signal):
        names = {"traces": ("resourceSpans", "scopeSpans", "spans", self.span), "logs": ("resourceLogs", "scopeLogs", "logRecords", self.log),
                 "metrics": ("resourceMetrics", "scopeMetrics", "metrics", self.metric)}[signal]
        scopes = lambda: [dict(self.some([("scope", self.some([("name", "s"), ("version", "1"), ("attributes", self.attributes())])), ("schemaUrl", "u")]),
                               **{names[2]: [names[3]() for _ in range(self.r.randrange(4))]}) for _ in range(self.r.randrange(3))]
        return {names[0]: [dict(self.some([("resource", {"attributes": self.attributes()}), ("schemaUrl", "http://s")]), **{names[1]: scopes()})
                           for _ in range(self.r.randrange(1, 3))]}

    def damage(self, b):
        b = bytearray(b)
        for _ in range(self.r.randrange(1, 4)):
            if not b:
                break
            at = self.r.randrange(len(b))
            how = self.r.randrange(4)
            if how == 0:
                b[at] = self.r.randrange(256)
            elif how == 1:
                del b[at:at + self.r.randrange(1, 9)]
            elif how == 2:
                b[at:at] = bytes(self.r.randrange(256) for _ in range(self.r.randrange(1, 4)))
            else:
                b = b[:at]
        return bytes(b)


def varint(v):
    out = bytearray()
    while v > 127:
        out.append(v & 127 | 128)
        v >>= 7
    out.append(v)
    return bytes(out)


def field(n, b):
    return varint(n << 3 | 2) + varint(len(b)) + b


def protobuf(g):
    """A small request that is valid for every signal: resources with attributes and empty records."""
    text = g.pick(b"x", "\u00e9".encode(), b"\xff", b"")
    attr = field(1, b"k") + field(2, field(1, text))
    record = b"".join(field(g.pick(1, 2, 5, 9, 15, 77), g.pick(b"", b"a", attr, b"0123456789abcdef")) for _ in range(g.r.randrange(3)))
    scope = b"".join(field(2, record if g.r.random() < 0.3 else b"") for _ in range(g.r.randrange(4)))
    return b"".join(field(1, field(1, field(1, attr)) + field(2, scope)) for _ in range(g.r.randrange(3)))


class Side:
    def __init__(self, name, binary, tool, folder, base):
        self.name = name
        self.ports = {"grpc": base, "http": base + 1, "metrics": base + 2}
        self.out = os.path.join(folder, name + ".out")
        config = os.path.join(folder, name + ".yaml")
        with open(config, "w") as f:
            f.write(CONFIG.format(out=self.out, **self.ports))
        self.line = None
        self.err = open(os.path.join(folder, name + ".err"), "wb")
        self.process = subprocess.Popen([binary, "--config", config], stdout=self.err, stderr=self.err)
        for _ in range(100):
            time.sleep(0.05)
            try:
                urllib.request.urlopen(f"http://127.0.0.1:{self.ports['metrics']}/metrics").read()
                break
            except OSError:
                pass
        self.caller = subprocess.Popen([tool, "call", "-addr", f"127.0.0.1:{self.ports['grpc']}"], stdin=subprocess.PIPE, stdout=subprocess.PIPE)

    def http(self, method, path, headers, body):
        """Uses one connection for as long as the server keeps it open."""
        fresh = self.line is None
        c = self.line or http.client.HTTPConnection("127.0.0.1", self.ports["http"], timeout=10)
        self.line = None
        try:
            c.putrequest(method, path, skip_accept_encoding=True)
            for k, v in headers:
                c.putheader(k, v)
            c.putheader("Content-Length", str(len(body)))
            c.endheaders()
            try:
                c.send(body)
            except OSError:
                pass
            r = c.getresponse()
            kept = sorted((k, v) for k, v in r.getheaders() if k != "Date")
            text = r.read().decode("latin-1")
            # Go puts a space here or not, by a checksum of the program.
            if re.match(r'\{"code":\d+, "message"', text):
                text = text.replace(", ", ",", 1)
                kept = [(k, str(int(v) - 1) if k == "Content-Length" else v) for k, v in kept]
            answer = [r.status, r.reason, kept, text]
            if c.sock is not None:
                self.line = c
            return answer
        except (OSError, http.client.HTTPException) as e:
            c.close()
            return ["failed", type(e).__name__, "new connection" if fresh else "kept connection"]

    def grpc(self, call):
        self.caller.stdin.write(json.dumps(call).encode() + b"\n")
        self.caller.stdin.flush()
        return json.loads(self.caller.stdout.readline())

    def counters(self):
        text = urllib.request.urlopen(f"http://127.0.0.1:{self.ports['metrics']}/metrics").read().decode()
        return [x for x in text.splitlines() if re.match(r"otelcol_(receiver|exporter)", x)]

    def stop(self):
        self.caller.stdin.close()
        self.caller.wait()
        self.process.send_signal(signal.SIGTERM)
        code = self.process.wait(30)
        with open(self.out, "rb") as f:
            return code, f.read()


def request(g):
    """One HTTP request: method, path, headers, body."""
    signal_name = g.pick("traces", "metrics", "logs")
    json_body = g.r.random() < 0.6
    body = json.dumps(g.doc(signal_name), ensure_ascii=g.pick(True, False)).encode() if json_body else protobuf(g)
    if g.r.random() < 0.25:
        body = g.damage(body)
    if g.r.random() < 0.02:
        body = b" " * g.pick(199_999, 200_001, 300_000) + body
    kind = "application/json" if json_body else "application/x-protobuf"
    if g.r.random() < 0.08:
        kind = g.pick("application/json; charset=utf-8", "APPLICATION/JSON", "text/plain", "", "application/json;;", "application/x-protobuf; a", "application/protobuf", "application/json; a=\"b\\\"c\"")
    headers = [("Content-Type", kind)]
    how = g.r.random()
    if how < 0.1:
        body = gzip.compress(body, mtime=0)
        headers.append(("Content-Encoding", "gzip"))
    elif how < 0.14:
        body = zlib.compress(body)
        headers.append(("Content-Encoding", g.pick("zlib", "deflate")))
    elif how < 0.2:
        headers.append(("Content-Encoding", g.pick("gzip", "zstd", "snappy", "lz4", "identity", "br", "x-snappy-framed", "")))
    if g.r.random() < 0.05:
        headers.append(("Origin", g.pick("http://a.b", "http://c")))
    method = "POST" if g.r.random() < 0.94 else g.pick("GET", "PUT", "HEAD", "OPTIONS", "DELETE")
    path = "/v1/" + signal_name if g.r.random() < 0.95 else g.pick("/", "/v1/traces/", "//v1/logs", "/v1/../v1/logs?a=b", "/v1/%74races", "/v1development/profiles", "/v1")
    return method, path, headers, body


def call(g):
    signal_name = g.pick("traces", "metrics", "logs")
    body = protobuf(g)
    if g.r.random() < 0.3:
        body = g.damage(body)
    if g.r.random() < 0.02:
        body += field(77, b"x" * g.pick(1_048_000, 1_100_000))
    method = SERVICES[signal_name] if g.r.random() < 0.97 else g.pick("/a.B/C", SERVICES["logs"] + "x", "/opentelemetry.proto.collector.trace.v1.TraceService/Get")
    return {"method": method, "body": base64.b64encode(body).decode(), "gzip": g.r.random() < 0.2, "metadata": {"x-a": "b"}}


def main():
    p = argparse.ArgumentParser()
    for name in ("--go", "--blood", "--tool"):
        p.add_argument(name, required=True)
    p.add_argument("--count", type=int, default=3000)
    p.add_argument("--seed", type=int, default=1)
    p.add_argument("--show", type=int, default=5)
    a = p.parse_args()
    folder = tempfile.mkdtemp(prefix="otelcol-runtime-")
    sides = [Side("go", a.go, a.tool, folder, 21310), Side("blood", a.blood, a.tool, folder, 21320)]
    g = Gen(a.seed)
    seen = collections.Counter()
    bad = 0

    def compare(what, results):
        nonlocal bad
        if results[0] == results[1]:
            return True
        bad += 1
        if bad <= a.show:
            print("=" * 80, f"\n{what}\n  go:    {str(results[0])[:900]}\n  blood: {str(results[1])[:900]}")
        return False

    for i in range(a.count):
        if g.r.random() < 0.7:
            r = request(g)
            results = [s.http(*r) for s in sides]
            compare(f"{i}: {r[0]} {r[1]} {r[2]} {r[3][:300]!r}", results)
            seen["http " + str(results[0][0])] += 1
        else:
            c = call(g)
            results = [s.grpc(c) for s in sides]
            compare(f"{i}: gRPC {str(c)[:400]}", results)
            seen["grpc " + str(results[0]["code"])] += 1
    counters = [s.counters() for s in sides]
    compare("counters", counters)
    ends = [s.stop() for s in sides]
    compare("exit code", [e[0] for e in ends])
    # The port keeps text as valid UTF-8, so bytes that are not are compared as replacement characters.
    texts = [e[1].decode("utf-8", "replace") for e in ends]
    if texts[0] != texts[1]:
        lines = [t.split("\n") for t in texts]
        at = next((i for i, (x, y) in enumerate(zip(*lines)) if x != y), min(map(len, lines)))
        compare(f"debug output, line {at} of {len(lines[0])}", ["\n".join(x[max(at - 3, 0):at + 5]) for x in lines])
    for s in sides:
        s.err.close()
        with open(s.err.name) as f:
            text = f.read()
        if text:
            print(f"{s.name} logged: {text[:600]}")
    print(dict(sorted(seen.items())), f"debug output {len(ends[0][1])} bytes")
    print(f"{a.count} requests, {bad} differences; files in {folder}")
    raise SystemExit(bad > 0)


main()
