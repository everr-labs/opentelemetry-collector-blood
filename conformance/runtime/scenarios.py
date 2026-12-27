#!/usr/bin/env python3
"""Runs whole collectors, Go's and the port, through the same scenarios and compares what they do.

usage: python3 -I scenarios.py --go BIN --blood BIN --tool OTLPLOAD [--only NAME,...] [--show N] [--list]

Each scenario is a configuration and a function that uses the collector. Compared: what the function
returns, the debug exporter's output, the log, and the exit code. Log lines are compared without
order, since Go starts and stops independent components in the order of a map.
"""
import argparse
import base64
import collections
import difflib
import gzip
import json
import os
import re
import http.client
import io
import signal
import zipfile
import hashlib
import socket
import ssl
import struct
import subprocess
import sys
import tempfile
import time
import urllib.error
import urllib.request
import warnings

SCENARIOS = {}
CERTS = ""


def page(answer):
    """An HTML answer as one line per tag, without the space between tags."""
    answer[2] = re.sub(r"\d{4}-\d\d-\d\d[ T][^<]*", "TIME", re.sub(r"<b>(Go|Blood)</b>", "<b>LANGUAGE</b>", re.sub(r"\bgo1\.[\d.]+|\b0\.0\.25\b", "LANGUAGE", str(answer[2])))) if len(answer) > 2 else ""
    return answer[:2] + [re.sub(r"\s+", " ", x).strip() for x in re.split(r"(?=<)|(?<=>)", str(answer[2])) if x.strip()]


def scenario(config, **options):
    def add(run):
        SCENARIOS[run.__name__] = (config, run, options)
        return run
    return add


def spans(n, name="s", resources=1):
    return {"resourceSpans": [{"resource": {"attributes": [{"key": "service.name", "value": {"stringValue": f"r{r}"}}]},
                               "scopeSpans": [{"scope": {"name": "lib"}, "spans": [
                                   {"traceId": "%032x" % (i + 1), "spanId": "%016x" % (i + 1), "name": f"{name}{r}.{i}", "startTimeUnixNano": "1544712660000000000",
                                    "endTimeUnixNano": "1544712661000000000", "kind": 2} for i in range(n)]}]} for r in range(resources)]}


def logs(n):
    return {"resourceLogs": [{"scopeLogs": [{"logRecords": [{"body": {"stringValue": f"line {i}"}, "severityNumber": 9} for i in range(n)]}]}]}


def metrics(n):
    points = [{"asInt": str(i), "timeUnixNano": "1544712660000000000"} for i in range(n)]
    return {"resourceMetrics": [{"scopeMetrics": [{"metrics": [
        {"name": "g", "gauge": {"dataPoints": points}}, {"name": "c", "unit": "1", "sum": {"isMonotonic": True, "aggregationTemporality": 2, "dataPoints": points}}]}]}]}


class Side:
    def __init__(self, name, binary, tool, folder, base, config, options):
        self.name, self.binary, self.tool, self.folder, self.base = name, binary, tool, folder, base
        self.out = os.path.join(folder, name + ".out")
        self.path = os.path.join(folder, name + ".yaml")
        self.err_path = os.path.join(folder, name + ".err")
        open(self.out, "w").close()
        self.write(config)
        self.recorder = None
        if "answers" in options:
            script = [dict(a, Body=base64.b64encode(a["Body"]).decode()) if "Body" in a else a for a in options["answers"]]
            script = [dict(a, Details=base64.b64encode(a["Details"]).decode()) if "Details" in a else a for a in script]
            more = [os.path.join(CERTS, x) if x.endswith(".pem") else x for x in options.get("tls", [])]
            self.records = open(os.path.join(folder, name + ".records"), "w+")
            self.recorder = subprocess.Popen([tool, "record", "-grpc", f"127.0.0.1:{base + 4}", "-http", f"127.0.0.1:{base + 5}", "-answers", json.dumps(script), *more],
                                             stdout=self.records, stderr=subprocess.PIPE)
            self.recorder.stderr.readline()
        self.err = open(self.err_path, "wb")
        self.process = subprocess.Popen([binary, "--config", self.path, *options.get("args", [])], stdout=self.err, stderr=self.err,
                                        env=dict(os.environ, **options.get("env", {})))
        self.ready = self.wait_log("Everything is ready", options.get("ready", 5))

    def write(self, config):
        text = config
        for k, v in {"$GRPC": self.base, "$HTTP": self.base + 1, "$METRICS": self.base + 2, "$ZPAGES": self.base + 3, "$SINKG": self.base + 4, "$SINKH": self.base + 5,
                     "$OUT": self.out, "$CERTS": CERTS, "$DIR": self.folder}.items():
            text = text.replace(k, str(v))
        with open(self.path, "w") as f:
            f.write(text)

    def log(self):
        with open(self.err_path) as f:
            return f.read()

    def wait_log(self, text, seconds=5, count=1):
        end = time.time() + seconds
        while time.time() < end and self.process.poll() is None:
            if self.log().count(text) >= count:
                return True
            time.sleep(0.02)
        return self.log().count(text) >= count

    def wait_out(self, text, seconds=5, count=1):
        end = time.time() + seconds
        while time.time() < end:
            with open(self.out) as f:
                if f.read().count(text) >= count:
                    return True
            time.sleep(0.02)
        return False

    def url(self, url, data=None, headers={}, method=None):
        r = urllib.request.Request(url, data=data, headers=dict(headers), method=method)
        try:
            with urllib.request.urlopen(r, timeout=20) as a:
                return [a.status, sorted((k, v) for k, v in a.getheaders() if k not in FRAMING), a.read().decode("utf-8", "replace")]
        except urllib.error.HTTPError as e:
            return [e.code, sorted((k, v) for k, v in e.headers.items() if k not in FRAMING), e.read().decode("utf-8", "replace")]
        except OSError as e:
            return ["failed", type(getattr(e, "reason", e)).__name__]

    def recorded(self, count=0, seconds=8):
        """Waits for `count` requests to the recorder and gives back all it got."""
        end = time.time() + seconds
        while True:
            with open(self.records.name) as f:
                lines = [json.loads(x) for x in f if x.endswith("\n")]
            if len(lines) >= count or time.time() > end:
                return lines
            time.sleep(0.02)

    def post(self, doc, headers={}, path=None):
        kind = {"resourceSpans": "traces", "resourceLogs": "logs", "resourceMetrics": "metrics"}[next(iter(doc))]
        return self.url(f"http://127.0.0.1:{self.base + 1}{path or '/v1/' + kind}", json.dumps(doc).encode(), {"Content-Type": "application/json", **headers})

    def metrics(self, pattern=""):
        text = self.url(f"http://127.0.0.1:{self.base + 2}/metrics")
        if text[0] != 200:
            return [f"status {text[0]}", *(str(x) for x in text[1:])]
        return [x for x in text[2].splitlines() if re.search(pattern, x)]

    def stop(self, how=signal.SIGTERM):
        if self.process.poll() is None:
            self.process.send_signal(how)
        try:
            code = self.process.wait(20)
        except subprocess.TimeoutExpired:
            self.process.kill()
            code = "did not stop"
        self.err.close()
        if self.recorder:
            self.recorder.kill()
            self.recorder.wait()
            self.records.close()
        with open(self.out, encoding="utf-8", errors="replace") as f:
            return code, f.read()


HTTP = "receivers: {otlp: {protocols: {http: {endpoint: 127.0.0.1:$HTTP, include_metadata: true}}}}\n"
BOTH = "receivers: {otlp: {protocols: {grpc: {endpoint: 127.0.0.1:$GRPC}, http: {endpoint: 127.0.0.1:$HTTP}}}}\n"
DEBUG = "exporters: {debug: {verbosity: normal, use_internal_logger: false, output_paths: [$OUT]}, nop: }\n"
READER = "metrics: {level: detailed, readers: [{pull: {exporter: {prometheus: {host: 127.0.0.1, port: $METRICS}}}}]}"
TELEMETRY = "telemetry: {logs: {encoding: json, level: debug}, " + READER + "}"
COUNTS = r"^otelcol_(processor|exporter|receiver|connector)(?!.*(duration|bytes))"


def batching(settings):
    return HTTP + DEBUG + f"processors: {{batch: {settings}}}\nservice: {{{TELEMETRY}, pipelines: {{traces: {{receivers: [otlp], processors: [batch], exporters: [debug]}}, logs: {{receivers: [otlp], processors: [batch], exporters: [debug]}}, metrics: {{receivers: [otlp], processors: [batch], exporters: [debug]}}}}}}\n"


@scenario(batching("{send_batch_size: 10, send_batch_max_size: 12, timeout: 30s}"))
def batch_sizes(s):
    got = [s.post(spans(n, f"p{i}-", 1 + i % 3)) for i, n in enumerate([3, 3, 3, 3, 20, 1, 2, 9])]
    got += [s.post(logs(n)) for n in (4, 7, 30)] + [s.post(metrics(n)) for n in (4, 7, 30)]
    time.sleep(0.3)
    return got + [s.metrics(COUNTS)]


@scenario(batching("{send_batch_size: 5, timeout: 0s}"))
def batch_no_timeout(s):
    return [s.post(spans(n)) for n in (1, 2, 9)] + [s.metrics(COUNTS)]


@scenario(batching("{send_batch_size: 0, send_batch_max_size: 4, timeout: 30s}"))
def batch_no_size(s):
    return [s.post(spans(n)) for n in (1, 2, 9)] + [s.metrics(COUNTS)]


@scenario(batching("{timeout: 150ms}"))
def batch_by_time(s):
    got = []
    for n in (1, 2, 5):
        got.append(s.post(spans(n, resources=2)))
        time.sleep(0.4)
    return got + [s.metrics(COUNTS)]


@scenario(batching("{timeout: 30s, metadata_keys: [X-Tenant, other], metadata_cardinality_limit: 2}"), unordered=True)
def batch_by_metadata(s):
    got = [s.post(spans(2, h.get("X-Tenant", "none")), h) for h in ({"X-Tenant": "a"}, {"x-tenant": "b"}, {"X-Tenant": "a"}, {"X-Tenant": "c"}, {}, {"X-Tenant": "b", "Other": "z"})]
    return got + [s.metrics(COUNTS)]


@scenario(BOTH + DEBUG + "processors: {memory_limiter: {check_interval: 100ms, limit_mib: 1}}\nservice: {" + TELEMETRY + ", pipelines: {traces: {receivers: [otlp], processors: [memory_limiter], exporters: [debug]}, metrics: {receivers: [otlp], processors: [memory_limiter], exporters: [debug]}}}\n", figures=True)
def limiter_refuses(s):
    s.wait_log("Refusing data", 3)
    return [s.post(spans(2)), s.post(metrics(2)), s.metrics(COUNTS)]


@scenario(BOTH + DEBUG + "processors: {memory_limiter: {check_interval: 100ms, limit_mib: 4000, spike_limit_mib: 100}}\nservice: {" + TELEMETRY + ", pipelines: {traces: {receivers: [otlp], processors: [memory_limiter], exporters: [debug]}, metrics: {receivers: [otlp], processors: [memory_limiter], exporters: [debug]}}}\n", figures=True)
def limiter_accepts(s):
    return [s.post(spans(2)), s.post(metrics(2)), s.metrics(COUNTS)]


@scenario("receivers: {otlp: {protocols: {grpc: {endpoint: 127.0.0.1:$GRPC, middlewares: [{id: memory_limiter}]}, http: {endpoint: 127.0.0.1:$HTTP, middlewares: [{id: memory_limiter}]}}}}\n" + DEBUG
          + "extensions: {memory_limiter: {check_interval: 100ms, limit_mib: 1}}\nservice: {extensions: [memory_limiter], " + TELEMETRY + ", pipelines: {traces: {receivers: [otlp], exporters: [debug]}}}\n", figures=True)
def limiter_extension(s):
    s.wait_log("Refusing data", 3)
    call = {"method": "/opentelemetry.proto.collector.trace.v1.TraceService/Export", "body": base64.b64encode(b"").decode()}
    out = subprocess.run([s.tool, "call", "-addr", f"127.0.0.1:{s.base}"], input=json.dumps(call).encode() + b"\n", capture_output=True).stdout
    return [s.post(spans(2)), json.loads(out), s.metrics(COUNTS)]


@scenario(HTTP + DEBUG.replace("nop: ", "nop: , debug/b: {verbosity: basic, use_internal_logger: false, output_paths: [$OUT]}, debug/c: {verbosity: detailed, use_internal_logger: false, output_paths: [$OUT]}")
          + "connectors: {forward: , forward/x: }\nprocessors: {batch: {send_batch_size: 1, timeout: 1s}}\nservice: {" + TELEMETRY + ", pipelines: {traces/in: {receivers: [otlp], exporters: [forward]}, traces/mid: {receivers: [forward], processors: [batch], exporters: [debug, forward/x]},"
          " traces/out: {receivers: [forward/x], exporters: [debug/b]}, traces/out2: {receivers: [forward/x, forward], exporters: [debug/c, nop]}, logs: {receivers: [otlp], exporters: [debug]}}}\n", unordered=True)
def connectors(s):
    got = [s.post(spans(2, resources=2)), s.post(logs(3))]
    s.wait_out("Span #", 5, 8)
    return got + [s.metrics(COUNTS)]


def queueing(settings):
    return HTTP + DEBUG + f"processors: {{queue_batch: {settings}}}\nservice: {{{TELEMETRY}, pipelines: {{traces: {{receivers: [otlp], processors: [queue_batch], exporters: [debug]}}, logs: {{receivers: [otlp], processors: [queue_batch], exporters: [debug]}}}}}}\n"


@scenario(queueing("{num_consumers: 1, sizer: items, queue_size: 1000, batch: {flush_timeout: 30s, min_size: 10, max_size: 12}}"))
def queue_batch_sizes(s):
    got = []
    for i, n in enumerate([3, 3, 3, 3, 20, 1, 2, 9]):
        got.append(s.post(spans(n, f"p{i}-", 1 + i % 3)))
        time.sleep(0.05)
    for n in (4, 7, 30):
        got.append(s.post(logs(n)))
        time.sleep(0.05)
    time.sleep(0.3)
    return got + [s.metrics(COUNTS)]


@scenario(queueing("{num_consumers: 1, batch: {flush_timeout: 100ms, min_size: 100, partition: {metadata_keys: [X-Tenant]}}}"))
def queue_batch_partitions(s):
    got = []
    for h in ({"X-Tenant": "a"}, {"X-Tenant": "b"}, {}, {"X-Tenant": "a"}):
        got.append(s.post(spans(2, h.get("X-Tenant", "none")), h))
        time.sleep(0.3)
    return got + [s.metrics(COUNTS)]


@scenario(queueing("{num_consumers: 1, sizer: items, queue_size: 5, batch: {min_size: 1, max_size: 4, flush_timeout: 50ms}}"))
def queue_batch_too_large(s):
    got = [s.post(spans(n)) for n in (5, 6, 0)]
    time.sleep(0.2)
    return got + [s.metrics(COUNTS)]


@scenario(HTTP + "exporters: {debug: {verbosity: normal, use_internal_logger: false, output_paths: [$OUT], sending_queue: {num_consumers: 1, wait_for_result: true, sizer: bytes, queue_size: 100000, batch: {min_size: 1, max_size: 200, flush_timeout: 50ms}}}}\n"
          "service: {" + TELEMETRY + ", pipelines: {traces: {receivers: [otlp], exporters: [debug]}, logs: {receivers: [otlp], exporters: [debug]}, metrics: {receivers: [otlp], exporters: [debug]}}}\n")
def exporter_queue_by_bytes(s):
    return [s.post(spans(1)), s.post(spans(9)), s.post(logs(20)), s.post(metrics(20)), s.metrics(COUNTS)]


@scenario(HTTP + "exporters: {debug: {verbosity: detailed}, debug/n: {verbosity: normal, sampling_initial: 2, sampling_thereafter: 3}, debug/b: }\nservice: {telemetry: {logs: {encoding: json}, metrics: {level: none}}, pipelines: {traces: {receivers: [otlp], exporters: [debug]},"
          " traces/n: {receivers: [otlp], exporters: [debug/n]}, traces/b: {receivers: [otlp], exporters: [debug/b]}, logs: {receivers: [otlp], exporters: [debug, debug/n]}, metrics: {receivers: [otlp], exporters: [debug, debug/n, debug/b]}}}\n")
def debug_through_the_log(s):
    return [s.post(spans(1)) for _ in range(7)] + [s.post(logs(2)), s.post(metrics(2))]


@scenario(HTTP + DEBUG + "service: {telemetry: {logs: {encoding: json}, " + READER + "}, pipelines: {traces: {receivers: [otlp], exporters: [debug]}}}\n", unordered=True)
def reload(s):
    got = [s.post(spans(1, "one"))]
    s.write(HTTP + DEBUG.replace("normal", "basic") + "processors: {batch: {timeout: 50ms}}\nservice: {telemetry: {logs: {encoding: json}, " + READER + "}, pipelines: {traces: {receivers: [otlp], processors: [batch], exporters: [debug]}}}\n")
    s.process.send_signal(signal.SIGHUP)
    s.wait_log("Everything is ready", 5, 2)
    got.append(s.post(spans(2, "two")))
    s.wait_out('"spans": 2')
    time.sleep(0.2)
    return got + [s.metrics(COUNTS)]


@scenario(HTTP + DEBUG + "service: {telemetry: {logs: {encoding: json}, metrics: {level: none}}, pipelines: {traces: {receivers: [otlp], exporters: [debug]}}}\n")
def reload_broken(s):
    got = [s.post(spans(1, "one"))]
    s.write(HTTP + DEBUG + "service: {telemetry: {logs: {encoding: json}}, pipelines: {traces: {receivers: [otlp], exporters: [debug, missing]}}}\n")
    s.process.send_signal(signal.SIGHUP)
    try:
        s.process.wait(5)
    except subprocess.TimeoutExpired:
        got.append("still running")
    return got


@scenario(BOTH + DEBUG + "processors: {batch: , memory_limiter: {check_interval: 1s, limit_mib: 4000}}\nconnectors: {forward: }\nextensions: {zpages: {endpoint: 127.0.0.1:$ZPAGES}}\nservice: {extensions: [zpages], " + TELEMETRY
          + ", pipelines: {traces: {receivers: [otlp], processors: [memory_limiter, batch], exporters: [forward]}, traces/2: {receivers: [forward], exporters: [nop]}, logs: {receivers: [otlp], exporters: [debug]}}}\n", figures=True)
def zpages(s):
    base = f"http://127.0.0.1:{s.base + 3}"
    paths = ["/debug/servicez", "/debug/pipelinez", "/debug/extensionz", "/debug/featurez", "/debug/servicez/", "/debug", "/", "/debug/pipelinez?pipelinenamez=traces&componentnamez=batch&componentkindz=processor",
             "/debug/extensionz?extensionnamez=zpages", "/debug/pipelinez?pipelinenamez=a%3Cb&componentnamez=x&componentkindz=receiver"]
    return [page(s.url(base + p)) for p in paths] + [page(s.url(base + "/debug/servicez", b"x", method="POST"))]


@scenario(BOTH + DEBUG + "processors: {batch: }\nservice: {" + TELEMETRY + ", pipelines: {traces: {receivers: [otlp], processors: [batch], exporters: [debug]}}}\n")
def every_metric(s):
    s.post(spans(3))
    return [s.url(f"http://127.0.0.1:{s.base + 2}/metrics")[:2], [re.sub(r" [-+0-9.e]+$", " N", x) for x in s.metrics()]]


def field(number, body):
    """One length-delimited protobuf field; the bodies here stay short."""
    body = body.encode() if isinstance(body, str) else body
    size = bytes([len(body)]) if len(body) < 128 else bytes([len(body) & 127 | 128, len(body) >> 7])
    return bytes([number << 3 | 2]) + size + body


def pair(number, key, value):
    return field(number, field(1, key) + field(2, field(1, value)))


def odd_text():
    """Requests of three signals with text that is not UTF-8 in several places, among good items."""
    span = lambda name, more=b"": field(2, field(1, b"\1" * 16) + field(2, b"\2" * 8) + field(5, name) + more)
    trace = lambda resource, scope, *all_spans: field(1, field(1, resource) + field(2, field(1, scope) + b"".join(all_spans)))
    yield "traces", trace(b"", field(1, "lib"), span("good"), span(b"b\xffd"), span("attribute", pair(9, "k", b"v\xc3")), span("key", pair(9, b"\xe2\x82", "v")),
                          span("event", field(11, field(2, b"e\xf0\x9f\x98"))), span("status", field(15, field(2, b"\xed\xa0\x80"))))
    yield "traces", trace(pair(1, "service.name", b"\xfe"), field(1, "lib"), span("in a bad resource"), span("too"))
    yield "traces", trace(b"", field(1, b"\xc0\x80"), span("in a bad scope")) + trace(b"", field(1, "ok"), span("fine"))
    yield "traces", trace(b"", field(1, "lib"), span(b"\xff"))
    record = lambda body, more=b"": field(2, field(5, body) + more)
    yield "logs", field(1, field(2, record(field(1, "good")) + record(field(1, b"\xff\xfe")) + record(field(5, field(1, field(1, b"\x80")))) + record(field(1, "severity"), field(3, b"I\xffO"))))
    points = field(5, field(1, pair(7, "a", b"\xff")) + field(1, pair(7, "a", "b")))
    yield "metrics", field(1, field(2, field(2, field(1, "good") + points) + field(2, field(1, b"\xffname") + field(5, field(1, pair(7, "a", "b")))) + field(2, field(1, "unit") + field(3, b"\xff") + field(5, field(1, b"")))))


PIPES = "{receivers: [otlp], processors: [%s], exporters: [debug]}"


def all_pipes(processors):
    return ", ".join(f"{k}: {PIPES % processors}" for k in ("traces", "metrics", "logs"))


for name, gates in [("rejected", "receiver.otlp.rejectInvalidUTF8"), ("sanitized", "receiver.otlp.sanitizeInvalidUTF8"),
                    ("both", "receiver.otlp.rejectInvalidUTF8,receiver.otlp.sanitizeInvalidUTF8,receiverhelper.newReceiverMetrics")]:
    def odd(s):
        got = [s.url(f"http://127.0.0.1:{s.base + 1}/v1/{kind}", body, {"Content-Type": "application/x-protobuf"}) for kind, body in odd_text()]
        got.append(s.post({"resourceSpans": [{"scopeSpans": [{"spans": [{"name": "json"}]}]}]}))
        time.sleep(0.3)
        return got + [s.metrics(COUNTS)]
    odd.__name__ = "bad_text_" + name
    scenario(BOTH + DEBUG.replace("normal", "detailed") + "service: {" + TELEMETRY + ", pipelines: {" + all_pipes("") + "}}\n", args=["--feature-gates=" + gates])(odd)


@scenario(BOTH + DEBUG + "processors: {memory_limiter: {check_interval: 100ms, limit_mib: 1}}\nservice: {" + TELEMETRY + ", pipelines: {" + all_pipes("memory_limiter") + "}}\n",
          args=["--feature-gates=receiverhelper.newReceiverMetrics"], figures=True)
def refusals_told_apart(s):
    s.wait_log("Refusing data", 3)
    return [s.post(spans(2)), s.post(metrics(2)), s.post(logs(1)), s.post({"resourceSpans": []}), s.metrics(COUNTS)]


for level in ("basic", "normal"):
    def every(s):
        return every_metric(s)
    every.__name__ = "metrics_at_" + level
    scenario(BOTH + DEBUG + "processors: {batch: }\nservice: {" + TELEMETRY.replace("detailed", level) + ", pipelines: {traces: {receivers: [otlp], processors: [batch], exporters: [debug]}}}\n")(every)


def reader(options, views=""):
    return HTTP + DEBUG.replace("[$OUT]}, nop", "[$OUT], sending_queue: {wait_for_result: true, batch: {min_size: 1}}}, nop") + "service: {telemetry: {resource: {service.name: me, team: x, service.instance.id: fixed}, logs: {encoding: json}, metrics: {level: detailed, readers: [{pull: {exporter: {prometheus: {host: 127.0.0.1, port: $METRICS, " + options + "}}}}]" + views + "}}, pipelines: {traces: {receivers: [otlp], exporters: [debug]}}}\n"


for name, options, views in [
    ("plain", "without_scope_info: true, without_type_suffix: true, without_units: true", ""),
    ("labels", "with_resource_constant_labels: {included: [\"service.*\", team], excluded: [service.instance.id]}", ""),
    ("dotted_labels", "without_type_suffix: true, without_units: true, with_resource_constant_labels: {excluded: [team]}", ""),
    ("views_by_kind", "", ", views: [{selector: {instrument_type: histogram}, stream: {aggregation: {explicit_bucket_histogram: {boundaries: [1, 2.5, 100]}}}}, {selector: {instrument_type: up_down_counter}, stream: {aggregation: {drop: }}}, {selector: {unit: '{span}'}, stream: {description: timed}}]"),
    ("views_that_overlap", "", ", views: [{selector: {instrument_name: otelcol_receiver_accepted_spans}, stream: {name: one, attribute_keys: {excluded: [transport]}}}, {selector: {instrument_name: otelcol_receiver_*}, stream: {description: all}}, {selector: {instrument_name: otelcol_e*}, stream: {name: refused}}, {selector: {instrument_name: otelcol_exporter_queue_batch_send_size}, stream: {name: added, aggregation: {sum: }}}, {selector: {meter_name: go.opentelemetry.io/collector/service}, stream: {}}]"),
    ("views", "without_units: true", ", views: [{selector: {instrument_name: otelcol_receiver_accepted_spans}, stream: {name: renamed, description: hello, attribute_keys: {included: [receiver]}}}, {selector: {instrument_name: otelcol_exporter_*}, stream: {aggregation: {drop: }}}]"),
]:
    def shown(s):
        s.post(spans(3))
        s.wait_out("s0.2")
        time.sleep(0.1)
        plain = s.url(f"http://127.0.0.1:{s.base + 2}/metrics", headers={"Accept": "text/plain;version=1.0.0;escaping=allow-utf-8"})
        return [[re.sub(r" [-+0-9.e]+$", " N", x) for x in s.metrics()],
                plain[1], [re.sub(r" [-+0-9.e]+$", " N", x) for x in plain[2].splitlines()]]
    shown.__name__ = "prometheus_" + name
    scenario(reader(options, views))(shown)


@scenario(HTTP + DEBUG + "service: {telemetry: {logs: {level: info, encoding: console, disable_caller: true, initial_fields: {a: 1, b: x}, output_paths: [stdout, $DIR/extra.log]}, metrics: {level: none}}, pipelines: {traces: {receivers: [otlp], exporters: [debug]}}}\n")
def console_log(s):
    return [s.post(spans(1))]


@scenario(HTTP + DEBUG + "service: {telemetry: {logs: {encoding: json, development: true, sampling: {enabled: false}}, metrics: {level: none}}, pipelines: {traces: {receivers: [otlp], exporters: [debug]}}}\n")
def development_log(s):
    return [s.post(spans(1))]


def sending(exporter, settings, signals="traces", more=""):
    pipes = ", ".join(f"{x}: {{receivers: [otlp], exporters: [{exporter}]}}" for x in signals.split(","))
    return HTTP + f"exporters: {{{exporter}: {settings}}}\n{more}service: {{{TELEMETRY}, pipelines: {{{pipes}}}}}\n"


RETRY = "retry_on_failure: {initial_interval: 100ms, randomization_factor: 0, multiplier: 2, max_interval: 300ms, max_elapsed_time: 3s}"
NO_QUEUE = "sending_queue: {enabled: false}"
# google.rpc.RetryInfo with 0.25 s, and google.rpc.Status with code 8.
SOON = b"\x0a\x06\x10\x80\xe5\x9a\x77"
STATUS = b"\x08\x08\x12\x04full"
PARTIAL = b"\x0a\x09\x08\x02\x12\x05a few"


@scenario(sending("otlp_grpc", "{endpoint: 127.0.0.1:$SINKG, tls: {insecure: true}, headers: {x-a: b, Some-Key: 'c d'}, " + NO_QUEUE + "}", "traces,metrics,logs"), answers=[{}])
def grpc_plain(s):
    return [s.post(spans(2)), s.post(metrics(1)), s.post(logs(1)), s.recorded(3), s.metrics(COUNTS)]


for codec in ("none", "gzip", "snappy", "zstd"):
    def compressed(s):
        return [s.post(spans(50)), s.recorded(1), s.metrics(COUNTS)]
    compressed.__name__ = "grpc_compression_" + codec
    scenario(sending("otlp", "{endpoint: 'dns:///127.0.0.1:$SINKG', tls: {insecure: true}, compression: " + codec + ", " + NO_QUEUE + "}"), answers=[{}])(compressed)


@scenario(sending("otlp_grpc", "{endpoint: 127.0.0.1:$SINKG, tls: {insecure: true}, " + RETRY + ", " + NO_QUEUE + "}"),
          answers=[{"Code": 14, "Message": "busy"}, {"Code": 4, "Message": "slow"}, {}, {"Code": 14, "Message": "later", "Details": SOON}, {"Code": 8, "Message": "quota", "Details": SOON}, {}, {"Code": 8, "Message": "no info"}, {"Code": 3, "Message": "bad \u00e9"}, {"Body": PARTIAL}])
def grpc_retries(s):
    return [s.post(spans(1)) for _ in range(5)] + [s.recorded(9), s.metrics(COUNTS)]


@scenario(sending("otlp_grpc", "{endpoint: 127.0.0.1:$SINKG, tls: {insecure: true}, retry_on_failure: {initial_interval: 100ms, randomization_factor: 0, max_interval: 200ms, max_elapsed_time: 400ms}, " + NO_QUEUE + "}"), answers=[{"Code": 14, "Message": "busy"}])
def grpc_gives_up(s):
    return [s.post(spans(1)), s.recorded(3), s.metrics(COUNTS)]


@scenario(sending("otlp_grpc", "{endpoint: 127.0.0.1:$SINKG, tls: {insecure: true}, timeout: 200ms, retry_on_failure: {enabled: false}, " + NO_QUEUE + "}"), answers=[{"Delay": "600ms"}, {}])
def grpc_timeout(s):
    return [s.post(spans(1)), s.post(spans(1)), s.recorded(2), s.metrics(COUNTS)]


@scenario(sending("otlp_grpc", "{endpoint: 127.0.0.1:1, tls: {insecure: true}, retry_on_failure: {enabled: false}, " + NO_QUEUE + "}"))
def grpc_refused(s):
    return [s.post(spans(1)), s.metrics(COUNTS)]


@scenario(sending("otlp_grpc", "{endpoint: 127.0.0.1:$SINKG, tls: {insecure: true}, retry_on_failure: {initial_interval: 30s, randomization_factor: 0}}"), answers=[{"Code": 14, "Message": "busy"}])
def grpc_stops_while_retrying(s):
    got = [s.post(spans(3)), s.recorded(1)]
    s.wait_log("Will retry")
    return got


@scenario(sending("otlp_grpc", "{endpoint: 127.0.0.1:$SINKG, tls: {insecure: true}, sending_queue: {num_consumers: 1, queue_size: 2}}"), answers=[{"Delay": "1500ms"}, {}])
def grpc_queue_overflows(s):
    got = [s.post(spans(1))]
    s.recorded(1)
    got += [s.post(spans(n)) for n in (2, 3, 4, 5)]
    return got + [s.recorded(3), s.metrics(COUNTS)]


@scenario(sending("otlp_grpc", "{endpoint: 127.0.0.1:$SINKG, tls: {insecure: true}, sending_queue: {num_consumers: 1, sizer: items, queue_size: 500, batch: {flush_timeout: 200ms, min_size: 10, max_size: 15}}}"), answers=[{}])
def grpc_batches(s):
    got = [s.post(spans(n)) for n in (4, 5, 8, 40, 3)]
    time.sleep(0.6)
    return got + [s.recorded(5), s.metrics(COUNTS)]


@scenario(sending("otlp_http", "{endpoint: 'http://127.0.0.1:$SINKH', headers: {x-a: b, Some-Key: 'c d'}, " + NO_QUEUE + "}", "traces,metrics,logs"), answers=[{}])
def http_plain(s):
    return [s.post(spans(2)), s.post(metrics(1)), s.post(logs(1)), s.recorded(3), s.metrics(COUNTS)]


@scenario(sending("otlp_http", "{endpoint: 'http://127.0.0.1:$SINKH/base/', encoding: json, compression: none, metrics_endpoint: 'http://u:p@127.0.0.1:$SINKH/m?x=1', " + NO_QUEUE + "}", "traces,metrics,logs"), answers=[{}])
def http_json(s):
    return [s.post(spans(2)), s.post(metrics(1)), s.post(logs(1)), s.recorded(3), s.metrics(COUNTS)]


for codec in ("gzip", "zlib", "deflate", "snappy", "zstd", "lz4", "x-snappy-framed"):
    def compressed(s):
        lines = s.recorded(1) if s.post(spans(50))[0] == 200 else []
        for x in lines:
            if codec_of(x) not in ("gzip", "zlib", "deflate"):
                x["body"] = "compressed"
                x["headers"].pop("Content-Length", None)
        return [lines, s.metrics(COUNTS)]
    compressed.__name__ = "http_compression_" + codec.replace("-", "_")
    scenario(sending("otlphttp", "{endpoint: 'http://127.0.0.1:$SINKH', compression: " + codec + ", " + NO_QUEUE + "}"), answers=[{}])(compressed)


def codec_of(record):
    return record["headers"].get("Content-Encoding", [""])[0]


@scenario(sending("otlp_http", "{endpoint: 'http://127.0.0.1:$SINKH', " + RETRY + ", " + NO_QUEUE + "}"),
          answers=[{"Status": 503}, {"Status": 502}, {}, {"Status": 429, "Headers": {"Retry-After": "1"}, "Body": STATUS}, {}, {"Status": 400, "Body": STATUS}, {"Status": 500, "Body": b"oops"},
                   {"Body": PARTIAL, "Headers": {"Content-Type": "application/x-protobuf"}}, {"Body": b"{\"partialSuccess\":{\"rejectedSpans\":\"3\",\"errorMessage\":\"no\"}}", "Headers": {"Content-Type": "application/json"}},
                   {"Body": b"{", "Headers": {"Content-Type": "application/json"}}, {"Body": b"hello"}, {"Status": 204}, {"Status": 404}])
def http_retries(s):
    return [s.post(spans(1)) for _ in range(11)] + [s.recorded(13), s.metrics(COUNTS)]


@scenario(sending("otlp_http", "{endpoint: 'http://127.0.0.1:$SINKH', timeout: 200ms, retry_on_failure: {enabled: false}, " + NO_QUEUE + "}"), answers=[{"Delay": "600ms"}, {}])
def http_timeout(s):
    return [s.post(spans(1)), s.post(spans(1)), s.recorded(2), s.metrics(COUNTS)]


@scenario(sending("otlp_http", "{endpoint: 'http://127.0.0.1:1', retry_on_failure: {enabled: false}, " + NO_QUEUE + "}"))
def http_refused(s):
    return [s.post(spans(1)), s.metrics(COUNTS)]


@scenario(sending("otlp_http", "{endpoint: 'http://127.0.0.1:$SINKH', retry_on_failure: {enabled: false}, " + NO_QUEUE + "}"), answers=[{"Drop": True}, {}, {"Status": 307, "Headers": {"Location": "/other"}}, {}, {"Status": 301, "Headers": {"Location": "/v1/moved"}}, {}])
def http_odd_servers(s):
    return [s.post(spans(1)) for _ in range(4)] + [s.recorded(5), s.metrics(COUNTS)]


TLS_SERVER = ["-cert", "server.pem", "-key", "server-key.pem"]


@scenario(sending("otlp_grpc", "{endpoint: 127.0.0.1:$SINKG, tls: {ca_file: $CERTS/ca.pem}, retry_on_failure: {enabled: false}, " + NO_QUEUE + "}"), answers=[{}], tls=TLS_SERVER)
def grpc_over_tls(s):
    return [s.post(spans(1)), s.recorded(1)]


@scenario(sending("otlp_grpc", "{endpoint: 127.0.0.1:$SINKG, tls: {ca_file: $CERTS/ca.pem, cert_file: $CERTS/client.pem, key_file: $CERTS/client-key.pem, server_name_override: localhost}, retry_on_failure: {enabled: false}, " + NO_QUEUE + "}"),
          answers=[{}], tls=TLS_SERVER + ["-ca", "ca.pem"])
def grpc_over_mutual_tls(s):
    return [s.post(spans(1)), s.recorded(1)]


@scenario(sending("otlp_grpc", "{endpoint: 127.0.0.1:$SINKG, retry_on_failure: {enabled: false}, " + NO_QUEUE + "}"), answers=[{}], tls=TLS_SERVER)
def grpc_unknown_authority(s):
    return [s.post(spans(1)), s.recorded()]


@scenario(sending("otlp_http", "{endpoint: 'https://127.0.0.1:$SINKH', tls: {ca_file: $CERTS/ca.pem}, retry_on_failure: {enabled: false}, " + NO_QUEUE + "}"), answers=[{}], tls=TLS_SERVER)
def http_over_tls(s):
    return [s.post(spans(1)), s.recorded(1)]


@scenario(sending("otlp_http", "{endpoint: 'https://127.0.0.1:$SINKH', tls: {insecure_skip_verify: true, cert_file: $CERTS/client.pem, key_file: $CERTS/client-key.pem, max_version: '1.2'}, force_attempt_http2: false, retry_on_failure: {enabled: false}, " + NO_QUEUE + "}"),
          answers=[{}], tls=TLS_SERVER + ["-ca", "ca.pem"])
def http_over_mutual_tls(s):
    return [s.post(spans(1)), s.recorded(1)]


@scenario(sending("otlp_http", "{endpoint: 'https://127.0.0.1:$SINKH', retry_on_failure: {enabled: false}, " + NO_QUEUE + "}"), answers=[{}], tls=TLS_SERVER)
def http_unknown_authority(s):
    return [s.post(spans(1)), s.recorded()]


@scenario(sending("otlp_http", "{endpoint: 'https://127.0.0.1:$SINKH', tls: {ca_file: $CERTS/ca.pem, server_name_override: example.org}, retry_on_failure: {enabled: false}, " + NO_QUEUE + "}"), answers=[{}], tls=TLS_SERVER)
def http_wrong_name(s):
    return [s.post(spans(1)), s.recorded()]


@scenario("receivers: {otlp: {protocols: {http: {endpoint: 127.0.0.1:$HTTP, tls: {cert_file: $CERTS/server.pem, key_file: $CERTS/server-key.pem, client_ca_file: $CERTS/ca.pem}}, grpc: {endpoint: 127.0.0.1:$GRPC, tls: {cert_file: $CERTS/server.pem, key_file: $CERTS/server-key.pem}}}}}\n"
          + DEBUG + "service: {" + TELEMETRY + ", pipelines: {traces: {receivers: [otlp], exporters: [debug]}}}\n")
def receiver_over_tls(s):
    def ask(cert, latest):
        c = ssl.create_default_context(cafile=os.path.join(CERTS, "ca.pem"))
        c.maximum_version = latest
        if cert:
            c.load_cert_chain(os.path.join(CERTS, "client.pem"), os.path.join(CERTS, "client-key.pem"))
        try:
            h = http.client.HTTPSConnection("localhost", s.base + 1, context=c, timeout=5)
            h.request("POST", "/v1/traces", json.dumps(spans(1)), {"Content-Type": "application/json"})
            r = h.getresponse()
            return [r.status, r.read().decode(), h.sock.version() if h.sock else ""]
        except OSError as e:
            return ["refused", isinstance(e, ssl.SSLError)]
    return [ask(True, ssl.TLSVersion.TLSv1_3), ask(True, ssl.TLSVersion.TLSv1_2), ask(False, ssl.TLSVersion.TLSv1_2)]


OVER_TLS = "receivers: {otlp: {protocols: {http: {endpoint: 127.0.0.1:$HTTP, read_header_timeout: 1s, tls: {cert_file: $CERTS/server.pem, key_file: $CERTS/server-key.pem, client_ca_file: $CERTS/ca.pem%s}}}}}\n" \
           "exporters: {nop: }\nextensions: {zpages: {endpoint: 127.0.0.1:$ZPAGES, tls: {cert_file: $CERTS/server.pem, key_file: $CERTS/server-key.pem}}}\nservice: {extensions: [zpages], telemetry: {logs: {encoding: json}, metrics: {level: none}}, pipelines: {traces: {receivers: [otlp], exporters: [nop]}}}\n"


def knock(s, port, cert="", ca="ca.pem", least=None, latest=None, protocols=None, send=None):
    """Tries to get in: with a TLS client, or with the bytes `send` and no TLS. Leaves the reason in the collector's log."""
    before = s.log().count("handshake error")
    if send is not None:
        with socket.create_connection(("127.0.0.1", s.base + port), 5) as c:
            c.settimeout(4)
            c.sendall(send)
            if send == b"":
                c.close()
            else:
                try:
                    while c.recv(4096):
                        pass
                except OSError:
                    pass
    else:
        c = ssl.SSLContext(ssl.PROTOCOL_TLS_CLIENT)
        c.set_ciphers("DEFAULT:@SECLEVEL=0")
        if ca:
            c.load_verify_locations(os.path.join(CERTS, ca))
        warnings.simplefilter("ignore", DeprecationWarning)
        if least:
            c.minimum_version = least
        if latest:
            c.maximum_version = latest
        if protocols:
            c.set_alpn_protocols(protocols)
        if cert:
            c.load_cert_chain(os.path.join(CERTS, cert), os.path.join(CERTS, "client-key.pem"))
        try:
            with socket.create_connection(("localhost", s.base + port), 5) as raw, c.wrap_socket(raw, server_hostname="localhost") as x:
                x.sendall(b"GET /none HTTP/1.1\r\nHost: h\r\nConnection: close\r\n\r\n")
                x.recv(100)
        except OSError:
            pass
    s.wait_log("handshake error", 2, before + 1)


@scenario(OVER_TLS % "")
def handshakes_that_fail(s):
    old = ssl.TLSVersion.TLSv1_2
    for cert in ("", "client-old.pem", "client-own.pem"):
        knock(s, 1, cert)
        knock(s, 1, cert, latest=old)
    knock(s, 1, "client.pem", ca="", latest=old)
    knock(s, 1, "client.pem", latest=ssl.TLSVersion.TLSv1_1, least=ssl.TLSVersion.TLSv1)
    # Broken handshakes have texts of their own in OpenSSL, so none of those are here.
    for port in (1, 3):
        for text in (b"", b"GET / HTTP/1.1\r\nHost: h\r\n\r\n", b"smoke and mirrors, not TLS\r\n"):
            knock(s, port, send=text)
    return []


@scenario(OVER_TLS % ", min_version: '1.3'")
def handshakes_that_are_too_old(s):
    knock(s, 1, "client.pem", latest=ssl.TLSVersion.TLSv1_2)
    return []


KEYVALUE = {1: ("key", str), 2: ("value", {1: ("string", str), 2: ("bool", int), 3: ("int", int), 4: ("double", float)})}
KEYVALUE[2][1][5] = ("list", {1: ("values", KEYVALUE[2][1])})
KEYVALUE[2][1][6] = ("map", {1: ("values", KEYVALUE)})
RESOURCE = {1: ("attributes", KEYVALUE)}
SCOPE = {1: ("name", str), 2: ("version", str), 3: ("attributes", KEYVALUE)}
NUMBER = {7: ("attributes", KEYVALUE), 2: ("start", int), 3: ("time", int), 4: ("double", float), 6: ("int", int)}
HISTOGRAM = {9: ("attributes", KEYVALUE), 2: ("start", int), 3: ("time", int), 4: ("count", int), 5: ("sum", float), 6: ("counts", bytes), 7: ("bounds", bytes), 11: ("min", float), 12: ("max", float)}
BUCKETS = {1: ("offset", int), 2: ("counts", bytes)}
EXPONENTIAL = {1: ("attributes", KEYVALUE), 2: ("start", int), 3: ("time", int), 4: ("count", int), 5: ("sum", float), 6: ("scale", int), 7: ("zeros", int), 8: ("above", BUCKETS), 9: ("below", BUCKETS),
               12: ("min", float), 13: ("max", float), 14: ("threshold", float)}
METRIC = {1: ("name", str), 2: ("help", str), 3: ("unit", str), 5: ("gauge", {1: ("points", NUMBER)}),
          7: ("sum", {1: ("points", NUMBER), 2: ("temporality", int), 3: ("monotonic", int)}), 9: ("histogram", {1: ("points", HISTOGRAM), 2: ("temporality", int)}),
          10: ("exponential", {1: ("points", EXPONENTIAL), 2: ("temporality", int)})}
RECORD = {1: ("time", int), 11: ("observed", int), 2: ("number", int), 3: ("severity", str), 5: ("body", KEYVALUE[2][1]), 6: ("attributes", KEYVALUE)}
SPAN = {1: ("trace", bytes), 2: ("id", bytes), 3: ("state", str), 4: ("parent", bytes), 5: ("name", str), 6: ("kind", int), 7: ("start", int), 8: ("end", int), 9: ("attributes", KEYVALUE),
        11: ("events", {1: ("time", int), 2: ("name", str), 3: ("attributes", KEYVALUE)}), 13: ("links", {1: ("trace", bytes), 2: ("id", bytes), 3: ("state", str), 4: ("attributes", KEYVALUE), 6: ("flags", int)}),
        15: ("status", {2: ("message", str), 3: ("code", int)}), 16: ("flags", int)}
REQUESTS = {"metrics": {1: ("resources", {1: ("resource", RESOURCE), 2: ("scopes", {1: ("scope", SCOPE), 2: ("metrics", METRIC)}), 3: ("schema", str)})},
            "logs": {1: ("resources", {1: ("resource", RESOURCE), 2: ("scopes", {1: ("scope", SCOPE), 2: ("records", RECORD)}), 3: ("schema", str)})},
            "traces": {1: ("resources", {1: ("resource", RESOURCE), 2: ("scopes", {1: ("scope", SCOPE), 2: ("spans", SPAN)}), 3: ("schema", str)})}}


def decode(b, schema):
    """A protobuf message as a list of its fields; unknown fields keep their number."""
    out, at = [], 0

    def varint():
        nonlocal at
        n = shift = 0
        while True:
            n |= (b[at] & 127) << shift
            shift += 7
            at += 1
            if b[at - 1] < 128:
                return n
    while at < len(b):
        tag = varint()
        name, kind = schema.get(tag >> 3, (str(tag >> 3), bytes))
        if tag & 7 == 0:
            out.append((name, varint()))
        elif tag & 7 == 1:
            raw, at = b[at:at + 8], at + 8
            out.append((name, struct.unpack("<d", raw)[0] if kind is float else int.from_bytes(raw, "little")))
        else:
            n = varint()
            raw, at = b[at:at + n], at + n
            out.append((name, decode(raw, kind) if isinstance(kind, dict) else raw.decode() if kind is str else raw.hex()))
    return out


def pushed(records, kind):
    """What the collector pushed about itself, one line per metric point or log entry, without times and amounts."""
    out = set()
    pairs = lambda fields: ", ".join(sorted(f"{dict(a)['key']}={'STACK' if 'stacktrace' in dict(a)['key'] else dict(a).get('value')}" for n, a in fields if n == "attributes" and dict(a)["key"] not in ("code.function.name", "code.file.path")))
    for r in records:
        if kind not in r.get("http", r.get("grpc", "")).lower():
            continue
        how = {k: v for k, v in r.items() if k not in ("body", "headers", "chunked", "timed")}
        heads = {k: v for k, v in r["headers"].items() if k not in ("Content-Length", "User-Agent", "user-agent", "grpc-accept-encoding")}
        out.add(f"request {how} {heads}")
        for _, group in decode(base64.b64decode(r["body"]), REQUESTS[kind]):
            g = dict(group)
            out.add(f"resource {pairs(g['resource'])} {g['schema']}")
            for n, part in group:
                if n != "scopes":
                    continue
                scope = dict(part)["scope"]
                for m, item in part:
                    x = dict(item)
                    if m == "records":
                        if "grpc_log" not in pairs(item):
                            out.add(f"log {dict(scope)['name']} {pairs(scope)}: {x['number']} {x['severity']} {x['body']} {pairs(item)} times {sorted(set(x) & {'time', 'observed'})}")
                    elif m == "metrics":
                        shape = next(k for k in ("gauge", "sum", "histogram") if k in x)
                        about = {k: v for k, v in x[shape] if k != "points"}
                        for k, point in x[shape]:
                            if k == "points":
                                seen = {a: v if a == "bounds" else len(v) if a == "counts" else "" for a, v in point if a not in ("attributes", "min", "max")}
                                out.add(f"metric {dict(scope)['name']} {x['name']} {x.get('unit')} {x.get('help')} {shape} {about} {pairs(point)} {seen}")
    return sorted(x for x in out if "total_alloc_bytes" not in x and "Forced GC did not" not in x)


def own_telemetry(logs, metrics, level="detailed"):
    return HTTP + "exporters: {nop: }\nprocessors: {batch: {timeout: 50ms}}\nservice: {telemetry: {resource: {service.instance.id: fixed, team: x}, logs: {processors: [" + logs + "]}, metrics: {level: " + level + ", readers: [" + metrics \
        + "]}}, pipelines: {traces: {receivers: [otlp], processors: [batch], exporters: [nop]}, logs: {receivers: [otlp], exporters: [nop]}}}\n"


@scenario(own_telemetry("{batch: {schedule_delay: 200, exporter: {otlp: {protocol: http/protobuf, endpoint: 'http://127.0.0.1:$SINKH', headers: [{name: a, value: b}]}}}}",
                        "{periodic: {interval: 700, exporter: {otlp: {protocol: grpc, endpoint: 'http://127.0.0.1:$SINKG', headers_list: 'c=d%20e,f=g'}}}}"), answers=[{}])
def own_telemetry_pushed(s):
    got = [s.post(spans(3)), s.post(logs(2))]
    time.sleep(1.2)
    s.process.send_signal(signal.SIGTERM)
    s.process.wait(20)
    return got + [pushed(s.recorded(), "logs"), pushed(s.recorded(), "metrics")]


@scenario(own_telemetry("{simple: {exporter: {otlp: {protocol: grpc, endpoint: '127.0.0.1:$SINKG', insecure: true, compression: gzip}}}}",
                        "{periodic: {interval: 60000, exporter: {otlp: {protocol: http/protobuf, endpoint: 'http://127.0.0.1:$SINKH/x/metrics', compression: gzip, temporality_preference: delta}}}}", "basic"), answers=[{}])
def own_telemetry_pushed_as_delta(s):
    got = [s.post(spans(3))]
    time.sleep(0.3)
    s.process.send_signal(signal.SIGTERM)
    s.process.wait(20)
    return got + [pushed(s.recorded(), "logs"), pushed(s.recorded(), "metrics")]


@scenario(own_telemetry("{simple: {exporter: {console: {}}}}", "{periodic: {interval: 60000, exporter: {console: {}}}}"), figures=True)
def own_telemetry_on_the_console(s):
    got = [s.post(spans(3))]
    s.process.send_signal(signal.SIGTERM)
    s.process.wait(20)
    texts = re.findall(r"^\{\n.*?^\}\n", s.log(), re.S | re.M)
    parts = [re.sub(r'("(?:Value|Sum|Min|Max)": )[\d.e+-]+', r"\1N", re.sub(r'"code.file.path": "[^"]*"', "PATH", t)) for t in texts]
    parts = [re.sub(r'\t\t\{\n\t\t\t"code.function.name": "[^"]*"\n\t\t\},?\n', "", t) for t in parts]
    with open(s.err_path, "w") as f:
        f.write("")
    return got + sorted(re.sub(r",\n(\t\])", r"\n\1", re.sub(r"\d{4}-\d\d-\d\dT[^\"]*", "TIME", t)).splitlines() for t in parts if '"ScopeMetrics"' not in t) + [
        sorted((m["Name"], m["Description"], m["Unit"], str({k: v for k, v in m["Data"].items() if k != "DataPoints"}), str([sorted(p) for p in m["Data"]["DataPoints"]]), str(m["Data"]["DataPoints"][0]["Attributes"]))
               for t in texts if '"ScopeMetrics"' in t for g in json.loads(t)["ScopeMetrics"] for m in g["Metrics"] if "total_alloc" not in m["Name"])]


def failing(logs):
    return (HTTP + "exporters: {otlp_grpc: {endpoint: 127.0.0.1:1, tls: {insecure: true}, retry_on_failure: {enabled: false}}}\nprocessors: {batch: }\n"
            "service: {telemetry: {resource: {service.instance.id: fixed}, logs: {" + logs + "}, metrics: {level: none}}, pipelines: {traces: {receivers: [otlp], processors: [batch], exporters: [otlp_grpc]}}}\n")


def fail_once(s):
    got = [s.post(spans(2))]
    time.sleep(0.8)
    s.process.send_signal(signal.SIGTERM)
    s.process.wait(20)
    return got


for name, settings in {"json": "encoding: json", "console": "encoding: console", "development": "encoding: json, development: true", "development_console": "development: true",
                       "disabled": "encoding: json, disable_stacktrace: true", "disabled_development": "development: true, disable_stacktrace: true"}.items():
    def stacks(s):
        return fail_once(s)
    stacks.__name__ = f"stacks_{name}"
    scenario(failing(settings))(stacks)


@scenario(failing("processors: [{simple: {exporter: {otlp: {protocol: http/protobuf, endpoint: 'http://127.0.0.1:$SINKH'}}}}]"), answers=[{}])
def stacks_pushed(s):
    return fail_once(s) + [pushed(s.recorded(), "logs")]


VIEWS = "[" + ", ".join("{selector: {instrument_name: otelcol_%s}, stream: {name: %s, aggregation: {%s}}}" % v for v in [
    ("exporter_queue_batch_send_size", "fine", "base2_exponential_bucket_histogram: {max_size: 160, max_scale: 20, record_min_max: true}"),
    ("exporter_queue_batch_send_size", "coarse", "base2_exponential_bucket_histogram: {max_size: 4}"),
    ("exporter_queue_batch_send_size", "tight", "base2_exponential_bucket_histogram: {max_size: 3, max_scale: 20, record_min_max: false}"),
    ("exporter_queue_batch_send_size", "tiny", "base2_exponential_bucket_histogram: {max_size: 1, max_scale: 5, record_min_max: true}"),
    ("exporter_queue_batch_send_size", "unsized", "base2_exponential_bucket_histogram: {max_scale: 5}"),
    ("exporter_queue_batch_send_size", "steep", "base2_exponential_bucket_histogram: {max_size: 5, max_scale: 21}"),
    ("exporter_queue_batch_send_size", "ends", "explicit_bucket_histogram: {boundaries: [2, 3], record_min_max: true}"),
    ("exporter_queue_batch_send_size", "mixed", "explicit_bucket_histogram: {boundaries: [3, 2]}"),
    ("exporter_queue_batch_send_size", "edgeless", "explicit_bucket_histogram: {}"),
    ("exporter_queue_batch_send_size", "usual", "default: {}"),
    ("exporter_queue_batch_send_size", "total", "sum: {}"),
    ("receiver_accepted_spans", "counted", "base2_exponential_bucket_histogram: {max_size: 10, max_scale: 20, record_min_max: true}"),
    ("receiver_accepted_spans", "bucketed", "explicit_bucket_histogram: {boundaries: [1, 10], record_min_max: true}"),
    ("exporter_in_flight_requests", "flights", "base2_exponential_bucket_histogram: {max_size: 10, max_scale: 20, record_min_max: true}"),
    ("exporter_in_flight_requests", "flown", "explicit_bucket_histogram: {boundaries: [-1, 0], record_min_max: true}"),
    ("exporter_queue_capacity", "room", "base2_exponential_bucket_histogram: {max_size: 10, max_scale: 20, record_min_max: true}"),
    ("exporter_queue_capacity", "rooms", "explicit_bucket_histogram: {boundaries: [1000]}"),
    ("exporter_queue_size", "last", "last_value: {}"),
]) + "]"


def views_by_push(exporter):
    return HTTP + "exporters: {nop: , debug: {verbosity: normal, use_internal_logger: false, output_paths: [$OUT], sending_queue: {wait_for_result: true, batch: {min_size: 1}}}}\nservice: {telemetry: {resource: {service.instance.id: fixed}, logs: {encoding: json}, metrics: {level: detailed, readers: [{periodic: {interval: 700, exporter: " + exporter + "}}], views: " + VIEWS + "}}, pipelines: {traces: {receivers: [otlp], exporters: [debug]}}}\n"


def measured(records):
    """Every push of the collector's own metrics with all of its figures."""
    out = []
    for r in records:
        push = []
        for _, group in decode(base64.b64decode(r["body"]), REQUESTS["metrics"]):
            for n, part in group:
                for m, item in part if n == "scopes" else []:
                    if m == "metrics" and not re.match(r"otelcol_|http|rpc", dict(item)["name"]):
                        push.append(re.sub(r"\('(start|time)', \d+\)", r"('\1', N)", str(item)))
        out.append(sorted(push))
    return out


for how, preference in (("", "cumulative"), ("_as_delta", "delta")):
    def views_pushed(s):
        time.sleep(0.75)
        got = [s.post(spans(n)) for n in (1, 3, 200, 7)]
        time.sleep(0.7)
        got += [s.post(spans(2))]
        time.sleep(0.7)
        return got + [measured(s.recorded()[:3])]
    views_pushed.__name__ = "views_pushed" + how
    scenario(views_by_push("{otlp: {protocol: http/protobuf, endpoint: 'http://127.0.0.1:$SINKH', temporality_preference: " + preference + "}}"), answers=[{}])(views_pushed)


@scenario(views_by_push("{console: {}}").replace("700", "60000"), figures=True)
def views_on_the_console(s):
    got = [s.post(spans(n)) for n in (1, 3, 200, 7)]
    s.process.send_signal(signal.SIGTERM)
    s.process.wait(20)
    texts = re.findall(r"^\{\n.*?^\}\n", s.log(), re.S | re.M)
    with open(s.err_path, "w") as f:
        f.write("")
    return got + [sorted(re.sub(r"\d{4}-\d\d-\d\dT[^\"]*", "TIME", json.dumps(m)) for t in texts if '"ScopeMetrics"' in t for g in json.loads(t)["ScopeMetrics"] for m in g["Metrics"] if not re.match("otelcol_|http|rpc", m["Name"]))]


@scenario(reader("", ", views: [{selector: {instrument_name: otelcol_exporter_queue_batch_send_size}, stream: {name: flat, aggregation: {base2_exponential_bucket_histogram: {max_size: 5, max_scale: -5}}}}]"))
def views_too_coarse_to_scrape(s):
    got = [s.post(spans(n)) for n in (1, 3)]
    return got + [s.url(f"http://127.0.0.1:{s.base + 2}/metrics") for _ in range(2)]


# Every pipeline has one exporter: Go goes through several in random order.
for gone in ("otlp_http/gone", "otlp_grpc/gone"):
    def counted(s):
        http = f"http://127.0.0.1:{s.base + 1}"
        got = [s.post(x) for n in (1, 200, 1) for x in (spans(n), metrics(n))]
        got += [s.post(logs(1)), s.url(http + "/v1/traces"), s.url(http + "/none"), s.url(http + "/v1/traces", b"{", {"Content-Type": "application/json"}),
                s.url(http + "/v1/traces", b"{", {"Content-Type": "text/x"}), s.url(f"http://127.0.0.1:{s.base + 3}/debug/servicez")[0], s.url(f"http://127.0.0.1:{s.base + 3}/x")[0]]
        got += [call(s, "trace.v1.TraceService/Export", b""), call(s, "trace.v1.TraceService/Export", b"\xff"), call(s, "logs.v1.LogsService/Export", b"")]
        time.sleep(0.1)
        return got + [[re.sub(r"(_duration_(sum|bucket).*|response_body_size_sum.*debug.*) [-+0-9.e]+$", r"\1 N", x) for x in s.metrics() if re.match(r"(# \w+ )?(rpc|http)_", x)]]
    counted.__name__ = "requests_counted_" + gone.split("/")[0]
    off = "retry_on_failure: {enabled: false}, sending_queue: {enabled: false}"
    scenario(BOTH + f"exporters: {{otlp_grpc: {{endpoint: 127.0.0.1:$SINKG, compression: none, tls: {{insecure: true}}, {off}}}, otlp_http: {{endpoint: 'http://127.0.0.1:$SINKH', compression: none, {off}}}, "
             f"otlp_http/gone: {{endpoint: 'http://127.0.0.1:1', {off}}}, otlp_grpc/gone: {{endpoint: 127.0.0.1:1, timeout: 300ms, tls: {{insecure: true}}, {off}}}}}\nextensions: {{zpages: {{endpoint: 127.0.0.1:$ZPAGES}}}}\n"
             "service: {extensions: [zpages], " + TELEMETRY + ", pipelines: {traces: {receivers: [otlp], exporters: [otlp_grpc]}, metrics: {receivers: [otlp], exporters: [otlp_http]}, logs: {receivers: [otlp], exporters: [" + gone + "]}}}\n",
             answers=[{}, {}, {"Code": 3, "Message": "no", "Status": 400}, {"Code": 3, "Message": "no", "Status": 400}, {}])(counted)


@scenario(HTTP + "exporters: {debug: {verbosity: normal, use_internal_logger: false, output_paths: [$OUT], sending_queue: {batch: {min_size: 1, partition: {metadata_keys: [x]}}}}}\nprocessors: {batch: {metadata_keys: [x]}, memory_limiter: {limit_mib: 4000, check_interval: 1s}}\nservice: {telemetry: {metrics: {level: detailed, readers: [{periodic: {interval: 60000, exporter: {otlp: {protocol: http/protobuf, endpoint: 'http://127.0.0.1:$SINKH'}}}}]}}, "
          "pipelines: {traces: {receivers: [otlp], processors: [memory_limiter, batch], exporters: [debug]}}}\n", answers=[{}])
def last_push(s):
    got = [s.post(spans(3))]
    s.process.send_signal(signal.SIGTERM)
    s.process.wait(20)
    parts = [dict(item) for r in s.recorded() for _, group in decode(base64.b64decode(r["body"]), REQUESTS["metrics"]) for n, part in group if n == "scopes" for m, item in part if m == "metrics"]
    return got + [sorted(x["name"] for x in parts if "total_alloc" not in x["name"])]


@scenario(reader("", ", views: " + VIEWS))
def views_scraped(s):
    got = [s.post(spans(n)) for n in (1, 3, 200, 7)]
    page = s.url(f"http://127.0.0.1:{s.base + 2}/metrics")
    return got + [page[:2], [x for x in page[2].splitlines() if not re.match(r"(# \w+ )?(rpc|http|otelcol|target)_", x)]]


def plain(fields):
    """Decoded OTLP attributes as pairs."""
    return [(dict(v)["key"], dict(v)["value"][0][1] if dict(v).get("value") else "") for n, v in fields if n == "attributes"]


def printed_spans(text):
    """The spans that the console exporter printed, in the form `story` reads."""
    out = []
    for x in re.findall(r"^\{\n.*?^\}\n", text, re.S | re.M):
        x = json.loads(x)
        if "SpanContext" not in x:
            continue
        place = lambda c: {"trace": c["TraceID"], "id": c["SpanID"], "state": c["TraceState"], "flags": c["TraceFlags"], "remote": c["Remote"]}
        pairs = lambda a: [next(iter(p.items())) for p in a or []]
        out.append({**place(x["SpanContext"]), "parent": place(x["Parent"]), "name": x["Name"], "kind": x["SpanKind"], "attributes": pairs(x["Attributes"]),
                    "events": [(e["Name"], pairs(e["Attributes"])) for e in x["Events"] or []], "links": [place(n["SpanContext"]) for n in x["Links"] or []],
                    "status": x["Status"], "more": [x["ChildSpanCount"], x["Resource"], x["InstrumentationScope"], list(x), [list(e) for e in x["Events"] or []][:1], [list(n) for n in x["Links"] or []][:1]],
                    "times": x["EndTime"] >= x["StartTime"]})
    return out


def pushed_spans(records):
    """The spans that came to the recorder, and how they came."""
    out, ways = [], set()
    for r in records:
        body = base64.b64decode(r["body"])
        if b"go.opentelemetry.io/contrib" not in body and b"exporterhelper" not in body:
            continue
        ways.add(str({k: v for k, v in r.items() if k not in ("body", "headers", "chunked", "timed")}) + str({k: v for k, v in sorted(r["headers"].items()) if k != "Content-Length"}))
        for _, group in decode(body, REQUESTS["traces"]):
            g = dict(group)
            for n, part in group:
                if n != "scopes":
                    continue
                scope = dict(part)["scope"]
                for m, item in part:
                    if m != "spans":
                        continue
                    x = dict(item)
                    place = lambda c: {"trace": c["trace"], "id": c["id"], "state": c.get("state", ""), "flags": c.get("flags", 0)}
                    out.append({**place(x), "parent": {"trace": x["trace"], "id": x.get("parent", "0" * 16)}, "name": x["name"], "kind": x["kind"], "attributes": plain(item),
                                "events": [(dict(v)["name"], plain(v)) for k, v in item if k == "events"], "links": [place(dict(v)) for k, v in item if k == "links"],
                                "status": x["status"], "more": [plain(g["resource"]), g.get("schema"), dict(scope)["name"], dict(scope).get("version"), plain(scope)], "times": x["end"] >= x["start"]})
    return sorted(ways), out


def story(spans):
    """Spans without what differs from run to run; other spans are named by what they are."""
    names = {x["id"]: x["name"] for x in spans}
    traces = {x["id"]: x["trace"] for x in spans}

    def about(place, own):
        known = names.get(place["id"], place["id"])
        return {**place, "id": known, "trace": "same" if place["trace"] == own else "other" if place["id"] in names else place["trace"]}
    out = []
    for x in spans:
        hide = {"network.peer.port", "interval"}
        root = set(x["parent"]["id"]) == {"0"}
        pairs = lambda a: [(k, "N" if k in hide else v) for k, v in a]
        y = {**x, "id": "", "trace": x["trace"] if x["parent"].get("remote") and not root else "", "parent": about(x["parent"], x["trace"]), "links": [about(n, x["trace"]) for n in x["links"]],
             "attributes": pairs(x["attributes"]), "events": [(n, pairs(a)) for n, a in x["events"]]}
        out.append(json.dumps(y))
    return sorted(out)


def traced(processors, pipelines, exporters, more="", propagators="tracecontext, b3", sampler=""):
    return BOTH + f"exporters: {{{exporters}}}\n{more}service: {{telemetry: {{resource: {{service.instance.id: fixed}}, logs: {{encoding: json}}, metrics: {{level: none}}, traces: {{propagators: [{propagators}], {sampler} processors: [{processors}]}}}}, pipelines: {{{pipelines}}}}}\n"


PARENTS = [{}, {"traceparent": "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01", "tracestate": "a=b,c=d"}, {"traceparent": "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203332-00"},
           {"traceparent": "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203334-03"}, {"traceparent": "bad"}, {"b3": "80f198ee56343ba864fe8b2a57d3eff7-e457b5a2e4d86bd1-1-05e3ac9a4f6e3b90"}, {"b3": "0"},
           {"X-B3-TraceId": "a3ce929d0e0e4736", "X-B3-SpanId": "00f067aa0ba902b7", "X-B3-Sampled": "1"}, {"X-B3-TraceId": "a3ce929d0e0e4736", "X-B3-SpanId": "00f067aa0ba902b8", "X-B3-Sampled": "0"},
           {"X-B3-TraceId": "a3ce929d0e0e4736", "X-B3-SpanId": "00f067aa0ba902b9", "X-B3-Flags": "1"}, {"X-Forwarded-For": "1.2.3.4, 5.6.7.8", "User-Agent": "me/1"}, {"b3": "a3ce929d0e0e4736-00f067aa0ba902ba"}, {"b3": "d"}, {"b3": "a3ce929d0e0e4736-00f067aa0ba902bb-d"}]
CONSOLE = "{simple: {exporter: {console: {}}}}"


def call(s, name, body, headers={}):
    line = json.dumps({"method": f"/opentelemetry.proto.collector.{name}", "body": base64.b64encode(body).decode(), "headers": headers})
    out = subprocess.run([s.tool, "call", "-addr", f"127.0.0.1:{s.base}"], input=line.encode() + b"\n", capture_output=True)
    return json.loads(out.stdout) if out.stdout else out.stderr.decode()


def finish(s, got, wait=0.3):
    """Stops the collector and gives back `got` with the spans it printed; they are taken out of its log."""
    time.sleep(wait)
    s.process.send_signal(signal.SIGTERM)
    s.process.wait(20)
    text = s.log()
    with open(s.err_path, "w") as f:
        f.write(re.sub(r"^\{\n.*?^\}\n", "", text, flags=re.S | re.M))
    return got + [story(printed_spans(text))]


def passports(records):
    """The trace headers of what was recorded, without the ids."""
    return [{k: re.sub(r"[0-9a-f]{16,32}", "ID", str(v)) for k, v in r["headers"].items() if k.lower() in ("traceparent", "tracestate", "b3")} for r in records]


TRACE_BODY = b"\x0a\x23\x12\x21\x12\x1f\x0a\x10" + bytes(range(1, 17)) + b"\x12\x08" + bytes(range(1, 9)) + b"\x2a\x01a"
OUT_BOTH = "otlp_http: {endpoint: 'http://127.0.0.1:$SINKH', compression: none, %s}, otlp_grpc: {endpoint: '127.0.0.1:$SINKG', tls: {insecure: true}, compression: none, %s}"


for name, limits in [("few_attributes", "attribute_count_limit: 3"), ("no_attributes", "attribute_count_limit: 0"), ("short_values", "attribute_value_length_limit: 5"), ("empty_values", "attribute_value_length_limit: 0, attribute_count_limit: 200"),
                     ("other_limits", "event_count_limit: 0, link_count_limit: 0, event_attribute_count_limit: 0, link_attribute_count_limit: 0")]:
    def limited(s):
        got = [s.post(spans(2), {"User-Agent": "m\u00e9\u00e9 \\\"x\\\" and more".encode().decode("latin-1")}), s.post(logs(1)), call(s, "trace.v1.TraceService/Export", TRACE_BODY)]
        s.recorded(3)
        return finish(s, got)
    limited.__name__ = "spans_with_" + name
    scenario(traced(CONSOLE, "traces: {receivers: [otlp], exporters: [otlp_http]}, logs: {receivers: [otlp], exporters: [otlp_grpc]}", OUT_BOTH % (RETRY, RETRY), sampler=f"limits: {{{limits}}},"),
             answers=[{"Status": 503, "Code": 14, "Message": "busy"}, {}])(limited)


@scenario(traced(CONSOLE, "traces: {receivers: [otlp], exporters: [otlp_grpc]}", "otlp_grpc: {endpoint: 'localhost:$SINKG', tls: {insecure: true}, compression: none, %s}" % NO_QUEUE), answers=[{}])
def spans_to_localhost(s):
    return finish(s, [s.post(spans(1))])


@scenario(traced(CONSOLE, "traces: {receivers: [otlp], exporters: [otlp_http]}", "otlp_http: {endpoint: 'http://127.0.0.1:$SINKH', compression: none, sending_queue: {batch: {min_size: 200, max_size: 0, flush_timeout: 30s}}}"), answers=[{}])
def spans_with_many_links(s):
    got = [s.post(spans(1)) for _ in range(200)]
    s.recorded(1)
    return finish(s, got[:1])


@scenario(traced(CONSOLE, "traces: {receivers: [otlp], processors: [memory_limiter], exporters: [otlp_http]}, logs: {receivers: [otlp], exporters: [otlp_grpc]}", OUT_BOTH % (NO_QUEUE, NO_QUEUE),
                 "processors: {memory_limiter: {check_interval: 1s, limit_mib: 4000}}\n"), answers=[{}])
def traces_of_requests(s):
    got = [s.post(spans(2), h) for h in PARENTS] + [s.post(logs(2), h) for h in PARENTS]
    got += [call(s, "trace.v1.TraceService/Export", TRACE_BODY, h) for h in PARENTS[:7]]
    return finish(s, got + [passports(s.recorded(2 * len(PARENTS)))])


@scenario(traced(CONSOLE, "traces: {receivers: [otlp], exporters: [otlp_http]}", "otlp_http: {endpoint: 'http://127.0.0.1:$SINKH', " + NO_QUEUE + "}", propagators=""), answers=[{}])
def traces_without_propagators(s):
    got = [s.post(spans(2), h) for h in PARENTS[:3]]
    return finish(s, got + [passports(s.recorded(3))])


@scenario(traced(CONSOLE, "traces: {receivers: [otlp], exporters: [nop]}", "nop: "))
def traces_of_odd_requests(s):
    base = f"http://127.0.0.1:{s.base + 1}"
    kind = {"Content-Type": "application/json"}
    got = [s.url(base + "/nope"), s.url(base + "/v1/traces"), s.url(base + "/v1/traces", b"{}", {"Content-Type": "text/plain"}), s.url(base + "/v1/traces", b"{", kind), s.url(base + "/v1/traces", b"{}", kind),
           s.url(base + "/v1/traces?x=1", b"{}", {**kind, "Content-Encoding": "gzip"}), s.url(base + "/v1/logs", b"{}", kind), s.url(base + "/v1/traces", b"", {**kind, "User-Agent": ""}, "put"),
           s.url(base + "//v1/traces", b"{}", kind)]
    got += [call(s, "trace.v1.TraceService/Export", b"\x0a\xff"), call(s, "trace.v1.TraceService/Export", b"")]
    return finish(s, got)


@scenario(traced(CONSOLE, "traces: {receivers: [otlp], exporters: [otlp_http]}, logs: {receivers: [otlp], exporters: [otlp_grpc]}", OUT_BOTH % (RETRY, RETRY)),
          answers=[{"Status": 503, "Code": 14, "Message": "busy"}, {"Status": 502, "Code": 14, "Message": "still"}, {}, {"Status": 400, "Code": 3, "Message": "bad"}])
def traces_of_retries(s):
    got = [s.post(spans(2))]
    s.recorded(3)
    got.append(s.post(logs(3)))
    s.recorded(4)
    time.sleep(0.3)
    got += [s.post(spans(1)), s.post(logs(1))]
    s.recorded(6)
    return finish(s, got)


@scenario(traced(CONSOLE, "traces: {receivers: [otlp], exporters: [otlp_http]}, logs: {receivers: [otlp], exporters: [otlp_grpc]}", "otlp_http: {endpoint: 'http://127.0.0.1:1', retry_on_failure: {enabled: false}, " + NO_QUEUE + "}, otlp_grpc: {endpoint: '127.0.0.1:1', tls: {insecure: true}, retry_on_failure: {enabled: false}, " + NO_QUEUE + "}"))
def traces_of_lost_connections(s):
    return finish(s, [s.post(spans(2)), s.post(logs(3))])


@scenario(traced(CONSOLE, "traces: {receivers: [otlp], exporters: [debug]}, logs: {receivers: [otlp], processors: [batch], exporters: [debug]}, metrics: {receivers: [otlp], processors: [queue_batch, memory_limiter], exporters: [debug]}",
                 "debug: {verbosity: normal, use_internal_logger: false, output_paths: [$OUT], sending_queue: {num_consumers: 1, sizer: items, queue_size: 100, batch: {min_size: 6, max_size: 8, flush_timeout: 500ms}}}",
                 "processors: {batch: {timeout: 50ms}, memory_limiter: {check_interval: 1s, limit_mib: 4000}, queue_batch: {num_consumers: 1, batch: {min_size: 1, flush_timeout: 100ms}}}\n"))
def traces_of_batches(s):
    got = []
    for n in (2, 3, 4, 20, 1, 1, 200):
        got.append(s.post(spans(n), PARENTS[1] if n == 3 else {}))
        time.sleep(0.05)
    time.sleep(0.6)
    return finish(s, got + [s.post(logs(2)), s.post(metrics(2))], 1.2)


@scenario(traced(CONSOLE, "traces: {receivers: [otlp], exporters: [debug]}", "debug: {verbosity: basic, use_internal_logger: false, output_paths: [$OUT], sending_queue: {wait_for_result: true}}",
                 "extensions: {memory_limiter: {check_interval: 100ms, limit_mib: 1}}\n").replace("$HTTP}", "$HTTP, middlewares: [{id: memory_limiter}]}").replace("service: {", "service: {extensions: [memory_limiter], "), figures=True)
def traces_of_refusals(s):
    s.wait_log("Refusing data", 3)
    return finish(s, [s.post(spans(2)), call(s, "trace.v1.TraceService/Export", TRACE_BODY)])


for how, processors, sampler in [
    ("grpc", "{batch: {schedule_delay: 100, exporter: {otlp: {protocol: grpc, endpoint: '127.0.0.1:$SINKG', insecure: true, headers_list: 'c=d'}}}}", ""),
    ("http", "{batch: {schedule_delay: 100, max_export_batch_size: 2, exporter: {otlp: {protocol: http/protobuf, endpoint: 'http://127.0.0.1:$SINKH', headers: [{name: a, value: b}]}}}}", ""),
    ("zipped", "{simple: {exporter: {otlp: {protocol: http/protobuf, endpoint: 'http://127.0.0.1:$SINKH/deep/traces', compression: gzip}}}}", ""),
    ("sampled", CONSOLE, "sampler: {parent_based: {root: {always_off: {}}, remote_parent_not_sampled: {always_on: {}}}},"),
    ("sampled_by_ratio", CONSOLE, "sampler: {trace_id_ratio_based: {ratio: 0.55}},"),
    ("sampled_never", CONSOLE, "sampler: {trace_id_ratio_based: {ratio: 0}},"),
    ("sampled_by_ratio_of_one", CONSOLE, "sampler: {parent_based: {root: {trace_id_ratio_based: {}}}},"),
]:
    def push_traces(s, how=how):
        some = PARENTS if how != "sampled_by_ratio" else [h for h in PARENTS if len("".join(h.values())) > 40 and "Forward" not in str(h)]
        got = [s.post(spans(2), h) for h in some] + ([s.post(logs(1))] if some == PARENTS else [])
        if "sampled" in how:
            return finish(s, got)
        time.sleep(0.4)
        s.process.send_signal(signal.SIGTERM)
        s.process.wait(20)
        ways, all_spans = pushed_spans(s.recorded())
        return got + [ways, story(all_spans)]
    push_traces.__name__ = "traces_" + ("" if "sampled" in how else "pushed_") + how
    scenario(traced(processors, "traces: {receivers: [otlp], exporters: [nop]}, logs: {receivers: [otlp], processors: [batch], exporters: [debug]}", "nop: , debug: {verbosity: basic, use_internal_logger: false, output_paths: [$OUT]}",
                    "processors: {batch: {timeout: 50ms}}\n", sampler=sampler), answers=[{}])(push_traces)


@scenario(traced("{batch: {exporter: {otlp: {protocol: http/protobuf, endpoint: 'http://127.0.0.1:$SINKH'}}}}, {simple: {exporter: {otlp: {protocol: grpc, endpoint: 'http://127.0.0.1:$SINKG'}}}}", "traces: {receivers: [otlp], exporters: [nop]}", "nop: "),
          answers=[{"Status": 400, "Code": 3, "Message": "bad", "Body": b"oh no"}])
def traces_refused(s):
    return [s.post(spans(2))]


for name, answer in [("bad", {"Status": 400, "Code": 3, "Message": "bad", "Body": b" oh no\n"}), ("empty", {"Status": 500, "Code": 13}), ("busy", {"Status": 503, "Code": 14, "Message": "busy", "Body": b"wait"}),
                     ("partial", {"Body": PARTIAL, "Headers": {"Content-Type": "application/x-protobuf"}}), ("partial_unnamed", {"Body": PARTIAL}), ("silent", {"Delay": "3s"}), ("gone", {"Drop": True})]:
    for how, exporter in (("grpc", "{otlp: {protocol: grpc, timeout: 700, endpoint: 'http://127.0.0.1:$SINKG'}}"), ("http", "{otlp: {protocol: http/protobuf, timeout: 700, endpoint: 'http://127.0.0.1:$SINKH'}}")):
        def lost(s, name=name):
            s.post(spans(2))
            time.sleep(1.2)
            s.process.send_signal(signal.SIGTERM)
            s.process.wait(20)
            text = s.log()
            with open(s.err_path, "w") as f:
                f.write("")
            text = hide_stacks(text)
            lines = {re.sub(r"127\.0\.0\.1:\d+->127", "PEER->127", re.sub(r'.*"error":', "", x)) for x in text.splitlines() if "internal telemetry error" in x or "shutdown" in x and "msg" not in x}
            # A call that hangs is not cut short at the end: it runs into its timeout.
            return sorted(x for x in lines if name != "silent" or "context canceled" not in x)
        lost.__name__ = f"own_telemetry_{name}_{how}"
        scenario(HTTP + "exporters: {nop: }\nservice: {telemetry: {resource: {service.instance.id: fixed}, logs: {encoding: json, processors: [{batch: {schedule_delay: 300, exporter: " + exporter + "}}]}, metrics: {level: basic, readers: [{periodic: {interval: 500, exporter: " + exporter
                 + "}}]}, traces: {processors: [{batch: {schedule_delay: 300, exporter: " + exporter + "}}]}}, pipelines: {traces: {receivers: [otlp], exporters: [nop]}}}\n", answers=[answer])(lost)


@scenario(traced(CONSOLE, "traces: {receivers: [otlp], exporters: [otlp_http]}", "otlp_http: {endpoint: 'http://127.0.0.1:$SINKH', retry_on_failure: {enabled: false}, " + NO_QUEUE + "}",
                 "extensions: {zpages: {endpoint: 127.0.0.1:$ZPAGES}}\n").replace("service: {", "service: {extensions: [zpages], "), answers=[{}, {"Status": 400}])
def tracez(s):
    base = f"http://127.0.0.1:{s.base + 3}/debug/tracez"
    got = []
    for n in (2, 1, 1):
        # Of the spans that take about as long, the page keeps one a second.
        got.append(s.post(spans(n), PARENTS[1]))
        time.sleep(1.1)
    got.append(s.url(base)[1])
    text = s.url(base)[2]
    rows = {re.search("<td>(.*?)</td>", x).group(1): [int(n) for n in re.findall(r">(\d+)<", x)] for x in text.splitlines() if x.startswith("<tr") and "tracez?" in x}
    got += [re.sub(r"<tr.*tracez.*\n", "", text), {k: [v[0], sum(v[1:-1]), v[-1], len(v)] for k, v in rows.items()}]
    hide = lambda x: re.sub(r"[ \d]{6}\b", "MICROS", re.sub(r"\d{4}/\d\d/\d\d-|\d\d:\d\d:\d\d", "", re.sub(r"[0-9a-f]{16,32}", "ID", re.sub(r"peer.port=\d+", "PORT", x))))
    for name, kinds in (("POST /v1/traces", "12"), ("exporter/otlp_http/traces", "12"), ("GET /debug/tracez", "0"), ("nope<", "0")):
        for kind in kinds:
            texts = [s.url(f"{base}?zspanname={urllib.request.quote(name)}&ztype={kind}&zlatencybucket={b}")[2] for b in range(9 if kind == "1" else 1)]
            texts = [x[x.index("<p><b>Span Name"):] for x in texts]
            got.append(sorted({line for x in texts for line in hide(x).splitlines() if " Requests" not in line}))
    return finish(s, got)[:-1] + [s.url(f"http://127.0.0.1:{s.base + 3}/debug/nope")]


def profile(b):
    """What a profile measures, and whether it has samples with named functions. Go also counts what was allocated
    and freed since the start; the port has no record of that."""
    kind = {1: ("type", int), 2: ("unit", int)}
    p = decode(gzip.decompress(b), {1: ("types", kind), 2: ("samples", {1: ("at", bytes), 2: ("amounts", bytes)}), 3: ("mapping", bytes), 4: ("location", bytes), 5: ("function", {1: ("id", int), 2: ("name", int)}),
                                    6: ("text", str), 9: ("time", int), 11: ("period", kind), 12: ("every", int), 14: ("usual", int)})
    texts = [v for k, v in p if k == "text"]
    names = [texts[dict(v).get("name", 0)] for k, v in p if k == "function"]
    types = [f"{texts[dict(v)['type']]}/{texts[dict(v)['unit']]}" for k, v in p if k == "types"]
    return "\n".join([*(t for t in types if not t.startswith("alloc_")), f"by default {texts[dict(p).get('usual', 0)]!r}", f"time {abs(dict(p)['time'] / 1e9 - time.time()) < 60}",
                      f"samples {any(k == 'samples' for k, _ in p)}", f"names {bool(names) and all(names)}"])


@scenario("receivers: {nop: }\nexporters: {nop: }\nextensions: {zpages: {endpoint: 127.0.0.1:$ZPAGES, support_bundle: {gatherers: {feature_gates: }}}, zpages/b: {endpoint: 127.0.0.1:$HTTP, support_bundle: {archive_name: x.y, gatherers: {pprof: {enabled: false}}}}}\n"
          "service: {extensions: [zpages, zpages/b], telemetry: {logs: {encoding: json}, metrics: {level: none}, resource: {service.instance.id: fixed, team: 'a: b'}}, pipelines: {traces: {receivers: [nop], exporters: [nop]}}}\n")
def support_bundle(s):
    def ask(port, query):
        try:
            a = urllib.request.urlopen(f"http://127.0.0.1:{s.base + port}/debug/v1/supportbundle{query}", timeout=20)
        except urllib.error.HTTPError as e:
            return [e.code, sorted((k, v) for k, v in e.headers.items() if k not in FRAMING), e.read().decode()]
        z = zipfile.ZipFile(io.BytesIO(a.read()))
        heads = sorted((k, re.sub(r"\d{8}T\d{6}Z", "STAMP", v)) for k, v in a.getheaders() if k not in FRAMING)
        files = {}
        for n in z.infolist():
            files[n.filename] = z.read(n).decode("utf-8", "replace") if n.filename.endswith("yaml") else profile(z.read(n))
        checks = [hashlib.sha256(z.read(n)).hexdigest() in z.read(z.infolist()[0]).decode() for n in z.infolist()[1:]]
        root = next(iter(files)).split("/")[0]
        now = abs(time.time() - time.mktime(z.infolist()[0].date_time + (0, 0, -1)) + time.timezone) < 100
        text = files[root + "/manifest.yaml"]
        text = re.sub(r"\d{4}-\d\d-\d\dT[\d:.]+Z", "TIME", re.sub(r"sha256: \w+", "SUM", re.sub(r"go_version: .*", "LANGUAGE", text)))
        text = re.sub(r"(path: pprof/.*\n.*\n.*\n      size_bytes: )\d+", r"\1N", text)
        return [a.status, heads, now, all(checks), text.splitlines(), {k: v.splitlines() for k, v in files.items() if "manifest" not in k}]
    got = [ask(p, q) for p in (3, 1) for q in ("", "?gatherers=nope,feature_gates&gatherers=nope,%20x", "?gatherers=pprof,nope,pprof", "?gatherers=,&x=1", "?gatherers=feature_gates")]
    got += [s.url(f"http://127.0.0.1:{s.base + 3}/debug/v1/supportbundle", b"", method="POST"), s.url(f"http://127.0.0.1:{s.base + 3}/debug/v1/supportbundle/")]
    s.process.send_signal(signal.SIGTERM)
    s.process.wait(20)
    text = s.log()
    with open(s.err_path, "w") as f:
        f.write(re.sub(r'"remote_addr":"[^"]*"', "", text))
    return got


# What only Go's libraries say, and warnings that depend on how much a garbage collection frees.
NOISE = re.compile(r"internal_logging.go|created singleton logger|created signal-agnostic logger|\"grpc_log\": ?true|Forced GC did not reclaim")
FRAMING = {"Date", "Content-Length", "Transfer-Encoding"}


def known(text):
    # Go compresses with other code: the same data in another number of bytes.
    text = re.sub(r'("Content-Encoding": \[\s*"\w+"\s*\],\s*"Content-Length": \[\s*)"\d+"', r'\1"N"', text)
    """Leaves out a metric the port does not have: all bytes its allocator ever gave out."""
    return re.sub(r'\n *"(# \w+ )?otelcol_process_runtime_total_alloc_bytes.*', "", text)


def tidy(text, side, figures):
    # On macOS, Go asks the system about a certificate and prints its words; elsewhere it says this.
    text = re.sub(r"x509: \u201c[^\u201d]*\u201d certificate is not trusted", "x509: certificate signed by unknown authority", text)
    # When a call runs out of time, Go says one or the other, whichever it notices first.
    text = text.replace("stream terminated by RST_STREAM with error code: CANCEL", "context deadline exceeded")
    # Go puts a space here or not, by a checksum of the program.
    text = re.sub(r'(\{\\*"code\\*":\d+), (\\*"message)', r"\1,\2", text)
    for i, name in enumerate(["GRPC", "HTTP", "METRICS", "ZPAGES", "SINKG", "SINKH"]):
        text = re.sub(rf"\b{side.base + i}\b", name, text)
    text = text.replace(side.path, "CONFIG").replace(side.out, "OUT")
    text = re.sub(r"[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}", "UUID", text)
    text = re.sub(r"\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d\.\d+(Z|[-+]\d+:?\d*)", "TIME", text)
    text = re.sub(r"(handshake error from [\d.]+:)\d+", r"\1PORT", text)
    text = re.sub(r"(current time )[-\dT:.+Z]+", r"\1TIME", text)
    if figures:
        text = re.sub(r'(_mem_mib"?: ?)\d+', r"\1N", text)
    return text


FRAME = r"\S[^\n\t]*\n\t\S+(?::\d+|\+0x[0-9a-f]+)"


def hide_stacks(text):
    """Puts STACK for the calls below a log entry. Each program shows its own, so only their form is compared."""
    text = re.sub(rf"^(?:(?!TIME|\d{{4}}-\d\d){FRAME}\n?)+", "STACK\n", text, flags=re.M).replace("\nSTACK\n", " STACK\n")
    text = re.sub(r'("(?:stacktrace|code.stacktrace|exception.stacktrace)": ?)("(?:\\.|[^"\\])*")',
                  lambda m: m[1] + ("STACK" if re.fullmatch(rf"{FRAME}(?:\n{FRAME})*", json.loads(m[2])) else m[2]), text)
    # The port has none on Linux.
    return text if sys.platform == "darwin" else re.sub(r'(?:,? ?"(?:stacktrace|code.stacktrace|exception.stacktrace)": ?| )STACK\b', "", text)


def log_lines(side, figures, order):
    out = []
    for line in hide_stacks(tidy(side.log(), side, figures)).splitlines():
        if NOISE.search(line):
            continue
        if "memorylimiter.go" in line and line in out:
            continue  # how often it looks depends on the time a scenario takes
        line = re.sub(r'("msg":"Starting zPages extension".*?),"(config|endpoint)":.*', r"\1}", line)
        out.append(line)
    return out if order else sorted(out)


def make_certificates(folder):
    """A CA, a server certificate for localhost and a client certificate."""
    os.makedirs(folder)

    def run(*args):
        subprocess.run(["openssl", *args], cwd=folder, check=True, capture_output=True)
    run("req", "-x509", "-newkey", "ec", "-pkeyopt", "ec_paramgen_curve:prime256v1", "-nodes", "-days", "30", "-subj", "/CN=test ca", "-addext", "keyUsage=critical,keyCertSign,cRLSign", "-keyout", "ca-key.pem", "-out", "ca.pem")
    for name, extra in (("server", "subjectAltName=DNS:localhost,IP:127.0.0.1\nauthorityKeyIdentifier=keyid"), ("client", "extendedKeyUsage=clientAuth\nauthorityKeyIdentifier=keyid")):
        with open(os.path.join(folder, name + ".ext"), "w") as f:
            f.write(extra + "\n")
        run("req", "-newkey", "ec", "-pkeyopt", "ec_paramgen_curve:prime256v1", "-nodes", "-subj", f"/O=Test/CN={name}", "-keyout", name + "-key.pem", "-out", name + ".csr")
        run("x509", "-req", "-in", name + ".csr", "-CA", "ca.pem", "-CAkey", "ca-key.pem", "-CAcreateserial", "-days", "30", "-extfile", name + ".ext", "-out", name + ".pem")
    # Certificates of clients that nobody lets in; they share the key of the one that is fine.
    run("x509", "-req", "-in", "client.csr", "-CA", "ca.pem", "-CAkey", "ca-key.pem", "-not_before", "20200101000000Z", "-not_after", "20210101000000Z", "-extfile", "client.ext", "-out", "client-old.pem")
    run("x509", "-req", "-in", "client.csr", "-CA", "ca.pem", "-CAkey", "ca-key.pem", "-days", "30", "-extfile", "server.ext", "-out", "client-other.pem")
    run("x509", "-req", "-in", "client.csr", "-key", "client-key.pem", "-days", "30", "-out", "client-own.pem")
    return folder


def main():
    p = argparse.ArgumentParser()
    p.add_argument("--go")
    p.add_argument("--blood")
    p.add_argument("--tool")
    p.add_argument("--only", default="")
    p.add_argument("--show", type=int, default=30)
    p.add_argument("--list", action="store_true")
    a = p.parse_args()
    names = [n for n in SCENARIOS if not a.only or any(x in n for x in a.only.split(","))]
    if a.list:
        print("\n".join(names))
        return
    top = tempfile.mkdtemp(prefix="otelcol-scenarios-")
    global CERTS
    CERTS = make_certificates(os.path.join(top, "certs"))
    bad = 0
    for i, name in enumerate(names):
        config, run, options = SCENARIOS[name]
        results = []
        for k, (who, binary) in enumerate((("go", a.go), ("blood", a.blood))):
            folder = os.path.join(top, name, who)
            os.makedirs(folder)
            side = Side(who, os.path.abspath(binary), a.tool, folder, 22000 + (i * 20 + k * 10) % 4000, config, options)
            figures = options.get("figures", False)
            try:
                got = run(side)
            finally:
                code, out = side.stop()
            text = known(tidy(json.dumps(got, indent=1, ensure_ascii=False), side, figures))
            shown = tidy(out, side, figures).splitlines()
            if not side.ready and "ready" not in options:
                print(f"broken  {name}: {who} never started: {side.log()[-400:]}")
            results.append([text.splitlines(), sorted(shown) if options.get("unordered") else shown, log_lines(side, figures, False), [str(code)]])
        parts = []
        for what, go, blood in zip(("answers", "output", "log", "exit code"), *results):
            if go != blood:
                diff = list(difflib.unified_diff(go, blood, "go", "blood", lineterm="", n=1))
                parts.append(f"  {what}:\n" + "\n".join("    " + d[:3000] for d in diff[2:2 + a.show]) + ("" if len(diff) <= a.show + 2 else f"\n    … {len(diff) - a.show - 2} more lines"))
        bad += bool(parts)
        print(("differs " if parts else "same    ") + name)
        for part in parts:
            print(part)
    print(f"{len(names)} scenarios, {bad} differ; files in {top}")
    raise SystemExit(bad > 0)


main()
