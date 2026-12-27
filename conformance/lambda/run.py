#!/usr/bin/env python3
"""Plays AWS Lambda for the extension: the Extensions API, the Telemetry API, the function, and a backend for what the
function sends. The extension is stopped (SIGSTOP) when it asks for the next event and goes on with that event, as in
Lambda. A request to the backend that this cuts is a failure, and so is telemetry that is not there by then.

usage: python3 -I run.py --extension BIN [--tool OTLPLOAD] [--only NAME,...] [--jobs N] [--slow FACTOR] [--original] [--list]
  --tool       sends over gRPC; without it that case is left out
  --slow       takes times that are only a matter of speed this much less seriously, for emulated machines
  --original   BIN is the extension of open-telemetry/opentelemetry-lambda; where it is known to differ does not count
"""
import argparse
import collections
import concurrent.futures
import gzip
import http.client
import http.server
import json
import os
import queue
import random
import re
import select
import shutil
import signal
import socket
import subprocess
import tempfile
import threading
import time
import traceback
import urllib.parse
import uuid

FOLDER = os.path.dirname(os.path.abspath(__file__))
DEFAULT, INSTALLED = os.path.join(FOLDER, "../../app/lambda/config.yaml"), "/opt/collector-config/config.yaml"
EXTENSIONS, TELEMETRY = "/2020-01-01/extension", "/2022-07-01/telemetry"
CASES = {}
QUEUE = "it turns sending queues off, so the function waits for the backend and gets its errors"
REPORT = "its error reports have the message for a type and no body, and it exits with 0"
ORIGINAL = {
    "dead_backend": QUEUE, "hanging_backend": QUEUE, "exporter_timeout": QUEUE, "dead_at_shutdown": QUEUE,
    "queue_batch_held": "it turns sending queues off", "queue_batch_at_shutdown": "it turns sending queues off",
    "batch_held": "it asks for the next event while a batch is on its way", "own_metrics": "it asks for the next event while a push is on its way",
    "batch_timer": "it asks for the next event while a batch is on its way", "own_metrics_timer": "it asks for the next event while a push is on its way", "init_timer": "it asks for the next event while a push is on its way",
    "hanging_at_shutdown": "it waits for the exporter's timeout", "other_events": "it drops a whole request of the Telemetry API that has a text for a record", "function_timeout": "it waits for the end for ever",
    "bad_yaml": REPORT, "port_taken": REPORT, "next_fails": REPORT,
    "telemetry_api_202": "it waits for events that never come", "telemetry_api_404": "it gives up",
}
A = argparse.Namespace()


def case(run):
    CASES[run.__name__] = run
    return run


class Broken(Exception):
    """The case cannot go on."""


# What arrives: names out of OTLP protobuf

def varint(data, i):
    n = shift = 0
    while True:
        b = data[i]
        n |= (b & 127) << shift
        i, shift = i + 1, shift + 7
        if b < 128:
            return n, i


def inside(data, number):
    """The length-delimited fields of a message with this number."""
    i = 0
    while i < len(data):
        key, i = varint(data, i)
        if key & 7 == 2:
            size, i = varint(data, i)
            if key >> 3 == number:
                yield data[i:i + size]
            i += size
        else:
            i = {0: lambda: varint(data, i)[1], 1: lambda: i + 8, 5: lambda: i + 4}[key & 7]()


def names(path, body):
    items = [c for a in inside(body, 1) for b in inside(a, 2) for c in inside(b, 2)]
    if path.endswith("/logs"):
        return [s.decode() for i in items for value in inside(i, 5) for s in inside(value, 1)]
    return [s.decode() for i in items for s in inside(i, 5 if path.endswith("/traces") else 1)]


class Server(http.server.ThreadingHTTPServer):
    request_queue_size = 128
    owner = None

    def handle_error(self, *_):
        pass


class Handler(http.server.BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"
    disable_nagle_algorithm = True

    def body(self):
        if "chunked" not in self.headers.get("Transfer-Encoding", ""):
            size = int(self.headers.get("Content-Length") or 0)
            out = self.rfile.read(size)
            return out if len(out) == size else None
        out = b""
        while size := int(self.rfile.readline() or b"0", 16):
            out += self.rfile.read(size)
            self.rfile.readline()
        self.rfile.readline()
        return out

    def answer(self, status, body=b"", kind="application/json", headers={}):
        self.send_response(status)
        for k, v in {"Content-Type": kind, "Content-Length": str(len(body)), **headers}.items():
            self.send_header(k, v)
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, *_):
        pass


class Backend:
    """Takes OTLP over HTTP. Paths below /own are the collector's telemetry about itself, which nobody counts."""

    class Handler(Handler):
        def setup(self):
            super().setup()
            self.server.owner.connections.add(self.connection)

        def finish(self):
            self.server.owner.connections.discard(self.connection)
            super().finish()

        def parse_request(self):
            self.server.owner.begin(self.connection)
            return super().parse_request()

        def do_POST(self):
            b = self.server.owner
            body = self.body()
            if body is None:
                b.cut.append("a request ended in the middle")
                b.end(self.connection)
                return
            own = self.path.startswith("/own")
            while b.hangs and not gone(self.connection):
                time.sleep(0.01)
                self.close_connection = True
            if not self.close_connection:
                time.sleep(b.own_delay if own else b.delay)
                b.count += 1
                refused = b.refuses and not own and b.count % b.refuses == 0
                if not own and not refused:
                    b.got += names(self.path, gzip.decompress(body) if self.headers.get("Content-Encoding") == "gzip" else body)
            # Before the answer: once the extension has that, it may ask for the next event.
            b.end(self.connection)
            if not self.close_connection:
                self.answer(503 if refused else 200, kind="application/x-protobuf")

    def __init__(self, port):
        self.port, self.server, self.lock = port, None, threading.Lock()
        self.got, self.cut, self.open, self.connections = [], [], set(), set()
        self.frozen = self.hangs = False
        self.delay = self.own_delay = self.refuses = self.count = 0

    def up(self):
        self.server = Server(("127.0.0.1", self.port), Backend.Handler)
        self.server.owner = self
        threading.Thread(target=self.server.serve_forever, args=(0.02,), daemon=True).start()

    def down(self):
        if self.server:
            self.server.shutdown()
            self.server.server_close()
            self.server = None
            self.close_connections()

    def close_connections(self):
        for c in list(self.connections):
            try:
                c.shutdown(socket.SHUT_RDWR)
            except OSError:
                pass

    def begin(self, connection):
        with self.lock:
            self.open.add(connection)
            if self.frozen:
                self.cut.append("a request to the backend was on its way when it was frozen")

    def end(self, connection):
        with self.lock:
            self.open.discard(connection)

    def freeze(self):
        with self.lock:
            self.frozen = True
            if n := sum(not gone(c) for c in self.open):
                self.cut.append(f"{n} requests waited for the backend's answer when it was frozen")

    def wait_open(self, seconds):
        """Until a request is being handled."""
        return wait(lambda: self.open, seconds)


def gone(connection):
    """Whether the other side closed it."""
    try:
        return bool(select.select([connection], [], [], 0)[0]) and not connection.recv(1, socket.MSG_PEEK)
    except (OSError, ValueError):
        return True


def wait(what, seconds):
    end = time.monotonic() + seconds
    while not what():
        if time.monotonic() > end:
            return False
        time.sleep(0.005)
    return True


Call = collections.namedtuple("Call", "at method path headers body")


class Lambda:
    """One execution environment."""

    class Handler(Handler):
        def do_GET(self):
            self.server.owner.call(self, Call(time.monotonic(), self.command, self.path, self.headers, self.body()))
        do_POST = do_PUT = do_GET

    def __init__(self, name, number, folder):
        self.name, self.folder = name, folder
        self.grpc, self.http = 27000 + number * 10, 27001 + number * 10
        self.backend = Backend(27002 + number * 10)
        self.id = str(uuid.uuid4())
        self.register_status = self.telemetry_status = 200
        self.managed = False
        self.freezes = True
        self.calls, self.problems, self.sent = [], [], []
        self.events, self.asked, self.lock = queue.Queue(), threading.Event(), threading.Lock()
        self.asked_at, self.there = 0, []
        self.destination = self.process = self.kept = self.last = self.teller = None
        self.busy = self.frozen = self.over = False
        self.count = self.invocation = 0
        self.log_path = os.path.join(folder, "log")
        self.api = Server(("127.0.0.1", 0), Lambda.Handler)
        self.api.owner = self
        threading.Thread(target=self.api.serve_forever, args=(0.02,), daemon=True).start()

    def problem(self, text):
        self.problems.append(f"invocation {self.invocation}: {text}" if self.invocation else text)

    def log(self):
        with open(self.log_path, errors="replace") as f:
            return f.read()

    # The APIs

    def call(self, h, c):
        self.calls.append(c)
        if self.over:
            self.problem(f"{c.method} {c.path} after it reported an error")
        where = (c.method, c.path)
        if where == ("POST", EXTENSIONS + "/register"):
            if self.register_status != 200:
                return h.answer(self.register_status, b'{"errorMessage":"Extension is not known","errorType":"Extension.UnknownExtension"}')
            return h.answer(200, b'{"functionName":"test","functionVersion":"$LATEST","handler":"index.handler"}', headers={"Lambda-Extension-Identifier": self.id})
        if c.headers.get("Lambda-Extension-Identifier") != self.id:
            self.problem(f"{c.method} {c.path} without the right Lambda-Extension-Identifier")
            return h.answer(403, b'{"errorMessage":"Unknown","errorType":"Extension.UnknownExtensionIdentifier"}')
        if where == ("PUT", TELEMETRY):
            if self.telemetry_status == 200:
                self.subscribe(json.loads(c.body))
            return h.answer(self.telemetry_status, b'"OK"' if self.telemetry_status == 200 else b'{"errorMessage":"Telemetry API is not supported","errorType":"Telemetry.NotSupported"}')
        if where == ("GET", EXTENSIONS + "/event/next"):
            with self.lock:
                self.asked_at, self.there = c.at, list(self.backend.got)
                if not self.busy:
                    self.freeze()
                self.asked.set()
            event = self.events.get()
            return h.answer(*event) if event else None
        if where in (("POST", EXTENSIONS + "/init/error"), ("POST", EXTENSIONS + "/exit/error")):
            self.over = True
            return h.answer(202, b'{"status":"OK"}')
        self.problem(f"{c.method} {c.path} does not exist")
        h.answer(404, b"{}")

    def subscribe(self, wish):
        """Checks a subscription against the rules in the AWS documentation."""
        def check(good, what):
            if not good:
                self.problem(f"the subscription has {what}: {wish}")
        check(wish.get("schemaVersion") in ("2022-07-01", "2022-12-13", "2025-01-29"), "an unknown schemaVersion")
        check("platform" in wish.get("types", []) and set(wish["types"]) <= {"platform", "function", "extension"}, "the wrong types")
        for key, low, high in (("maxItems", 1000, 10000), ("maxBytes", 262144, 1048576), ("timeoutMs", 25, 30000)):
            check(low <= wish.get("buffering", {}).get(key, low) <= high, f"{key} outside {low} to {high}")
        to = wish.get("destination", {})
        url = urllib.parse.urlsplit(to.get("URI", ""))
        check(to.get("protocol") == "HTTP" and url.scheme == "http", "no HTTP destination")
        check(url.hostname in ("sandbox.localdomain", "sandbox") or A.original and not A.resolves and not url.hostname, "a destination outside the sandbox")
        check(url.port and url.port != 9001, "a port that is taken")
        self.destination = (A.sandbox, url.port, url.path or "/")
        try:
            socket.create_connection(self.destination[:2], 2).close()
        except OSError as e:
            self.problem(f"nobody listens at {to.get('URI')} yet: {e}")

    def tell(self, *events):
        """What the Telemetry API does: again when the answer is not 2xx."""
        if not self.destination:
            return
        host, port, path = self.destination
        body = json.dumps([{"time": time.strftime("%Y-%m-%dT%H:%M:%S.000Z", time.gmtime()), "type": kind, "record": record} for kind, record in events])
        for _ in range(3):
            try:
                c = http.client.HTTPConnection(host, port, timeout=10)
                c.request("POST", path, body, {"Content-Type": "application/json"})
                if c.getresponse().status // 100 == 2:
                    return
            except (OSError, http.client.HTTPException) as e:
                last = e
            else:
                last = "not 2xx"
            finally:
                c.close()
        self.problem(f"telemetry was not taken: {last}")

    # The process

    def freeze(self):
        if self.freezes and self.process:
            self.signal(signal.SIGSTOP)
            self.frozen = True
            self.backend.freeze()

    def thaw(self):
        self.backend.frozen = self.frozen = False
        self.signal(signal.SIGCONT)
        # An answer to the Telemetry API may be left from before the freeze.
        if self.teller:
            self.teller.join()
            self.teller = None

    def signal(self, how):
        if self.process and self.process.poll() is None:
            self.process.send_signal(how)

    def spawn(self, uri, env={}):
        have = {"PATH": "/usr/local/bin:/usr/bin/:/bin:/opt/bin", "LANG": "en_US.UTF-8", "TZ": ":UTC", "AWS_REGION": "eu-central-1", "AWS_LAMBDA_FUNCTION_NAME": "test", "AWS_LAMBDA_FUNCTION_VERSION": "$LATEST",
                "AWS_LAMBDA_FUNCTION_MEMORY_SIZE": "128", "AWS_LAMBDA_INITIALIZATION_TYPE": "lambda-managed-instances" if self.managed else "on-demand", "AWS_LAMBDA_RUNTIME_API": f"127.0.0.1:{self.api.server_port}", **env}
        if uri:
            have["OPENTELEMETRY_COLLECTOR_CONFIG_URI"] = uri
        if A.original and not A.resolves:  # or it would not find an address to listen on
            have["AWS_SAM_LOCAL"] = "true"
        with open(self.log_path, "w") as log:
            self.process = subprocess.Popen([A.extension], env={k: v for k, v in have.items() if v is not None}, cwd=self.folder, stdin=subprocess.DEVNULL, stdout=log, stderr=log)

    def write(self, config):
        path = os.path.join(self.folder, "config.yaml")
        with open(path, "w") as f:
            f.write(config)
        return path

    def start(self, config=None, uri=None, env={}, up=True):
        """Until it asks for the first event."""
        if up:
            self.backend.up()
        self.spawn(uri or self.write(config or pipeline(self)), env)
        if not wait(lambda: self.asked.is_set() or self.process.poll() is not None, 10) or not self.asked.is_set():
            raise Broken(f"never asked for the first event, exit code {self.process.poll()}")
        made = [(c.method, c.path) for c in self.calls]
        want = [("POST", EXTENSIONS + "/register"), ("PUT", TELEMETRY), ("GET", EXTENSIONS + "/event/next")]
        if made != ([want[0], want[2]] if self.managed else want):
            self.problem(f"these calls: {made}")

    def ends(self, code, seconds, what):
        try:
            got = self.process.wait(seconds)
        except subprocess.TimeoutExpired:
            raise Broken(f"still runs {seconds:g} s after {what}") from None
        if got != code:
            self.problem(f"exit code {got} after {what}")

    def close(self):
        if self.process and self.process.poll() is None:
            self.process.kill()
            self.process.wait()
        self.events.put(None)
        self.backend.hangs = False
        self.backend.down()
        self.api.shutdown()
        self.api.server_close()

    # The function

    def send(self, n=3, kind="traces", keep=False, port=None):
        """Exports like an SDK that flushes: waits for the answer. `keep` uses one connection for all invocations."""
        with self.lock:
            new = [f"{kind}-{self.count + i}" for i in range(n)]
            self.count += n
        c = self.kept or http.client.HTTPConnection("localhost", port or self.http, timeout=4)
        try:
            c.request("POST", "/v1/" + kind, json.dumps(DOCUMENT[kind](new)), {"Content-Type": "application/json"})
            r = c.getresponse()
            r.read()
            if r.status != 200:
                self.problem(f"the function's {kind} were answered {r.status}")
        except (OSError, http.client.HTTPException) as e:
            self.problem(f"the function could not send {kind}: {type(e).__name__} {e}")
        self.sent += new
        if keep:
            self.kept = c
        else:
            c.close()

    def invoke(self, work=None, timeout=5, late=0.025, first=(), among=(), done=True, arrives=True, cut=False):
        """One invocation; gives back how long after the function's end the extension asked for the next event.
        first: events told at the beginning. among: told together with the end. done: whether platform.runtimeDone comes. arrives: whether everything sent
        so far has to be there by then. cut: whether requests may be cut."""
        if not self.asked.wait(10):
            raise Broken("does not ask for the next event")
        self.invocation += 1
        self.asked.clear()
        self.busy = True
        request, deadline = str(uuid.uuid4()), time.monotonic() + timeout
        self.thaw()
        self.events.put((200, json.dumps({"eventType": "INVOKE", "deadlineMs": int((time.time() + timeout) * 1000), "requestId": request, "invokedFunctionArn": "arn:aws:lambda:eu-central-1:123456789012:function:test",
                                          "tracing": {"type": "X-Amzn-Trace-Id", "value": "Root=1-5759e988-bd862e3fe1be46a994272793"}}).encode()))
        report = [("platform.report", {"requestId": self.last, "metrics": {"durationMs": 1.5}, "status": "success"})] if self.last else []
        self.tell(*first, *report, ("platform.start", {"requestId": request, "version": "$LATEST"}))
        if work:
            work()
        ended = time.monotonic()
        with self.lock:
            self.busy = False
            if self.asked.is_set() and not self.frozen:
                self.freeze()
        told = []

        def tell():
            time.sleep(late)
            told.append(time.monotonic())
            self.tell(*among, ("platform.telemetrySubscription", {"name": "otelcol", "state": "Subscribed", "types": ["platform"]}),
                      ("platform.runtimeDone", {"requestId": request, "status": "success", "metrics": {"durationMs": 1.2, "producedBytes": 2}, "spans": []}), ("platform.future", None))
        if done:
            self.teller = threading.Thread(target=tell)
            self.teller.start()
        self.last = request
        if not self.asked.wait(max(0, deadline - time.monotonic()) + (0 if done else 1)):
            if not self.asked.wait(6):
                raise Broken(f"invocation {self.invocation}: does not ask for the next event, {timeout + 6} s after the start")
            self.problem(f"asked for the next event {time.monotonic() - deadline:.2f} s after the deadline")
        if done:
            if self.destination and (not told or self.asked_at < told[0]):
                self.problem("asked for the next event before it knew that the function had ended")
        elif time.monotonic() < deadline - 0.2:
            self.problem("asked for the next event though the function still ran")
        time.sleep(0.02)  # frozen; whatever was on its way shows
        if cut:
            self.backend.cut.clear()
        while self.backend.cut:
            self.problem(self.backend.cut.pop())
        if arrives and (missing := set(self.sent) - set(self.there)):
            self.problem(f"{len(missing)} of {len(self.sent)} had not arrived when it asked for the next event")
        return self.asked_at - ended

    def quick(self, took, most, what):
        if took > most * A.slow:
            self.problem(f"{what} took {took:.2f} s, more than {most * A.slow:g}")

    def shutdown(self, reason="spindown", lost=False):
        if not self.asked.wait(10):
            raise Broken("does not ask for the last event")
        self.invocation = 0
        self.thaw()
        self.events.put((200, json.dumps({"eventType": "SHUTDOWN", "shutdownReason": reason, "deadlineMs": int(time.time() * 1000) + 2000}).encode()))
        self.ends(0, 2 * A.slow, "SHUTDOWN")
        wait(lambda: not self.backend.open, 1)
        counts = collections.Counter(self.backend.got)
        if twice := [k for k, n in counts.items() if n > 1]:
            self.problem(f"{len(twice)} arrived more than once")
        if not lost and (missing := set(self.sent) - set(counts)):
            self.problem(f"{len(missing)} of {len(self.sent)} never arrived")
        if more := set(counts) - set(self.sent):
            self.problem(f"{len(more)} arrived that nobody sent")

    def reported(self, path, seconds=10):
        """An error reported to Lambda, then exit code 1."""
        self.ends(1, seconds, "an error")
        calls = [c for c in self.calls if c.path == EXTENSIONS + path]
        if len(calls) != 1:
            return self.problem(f"{len(calls)} times {path}")
        kind = calls[0].headers.get("Lambda-Extension-Function-Error-Type", "")
        if not re.fullmatch(r"Extension\.\w+", kind):
            self.problem(f"Lambda-Extension-Function-Error-Type: {kind[:100]}")
        try:
            body = json.loads(calls[0].body)
            if not body["errorMessage"] or not body["errorType"] or not isinstance(body["stackTrace"], list):
                raise ValueError
        except (ValueError, KeyError, TypeError):
            self.problem(f"{path} with the body {calls[0].body[:200]}")
        if path == "/init/error" and any(c.path.endswith("/next") for c in self.calls):
            self.problem("asked for an event before it reported the error")


DOCUMENT = {
    "traces": lambda new: {"resourceSpans": [{"scopeSpans": [{"spans": [{"traceId": uuid.uuid4().hex, "spanId": uuid.uuid4().hex[:16], "name": n, "kind": 1, "startTimeUnixNano": "1544712660000000000", "endTimeUnixNano": "1544712661000000000"} for n in new]}]}]},
    "logs": lambda new: {"resourceLogs": [{"scopeLogs": [{"logRecords": [{"body": {"stringValue": n}, "severityNumber": 9} for n in new]}]}]},
    "metrics": lambda new: {"resourceMetrics": [{"scopeMetrics": [{"metrics": [{"name": n, "gauge": {"dataPoints": [{"asInt": "1", "timeUnixNano": "1544712660000000000"}]}} for n in new]}]}]},
}


def pipeline(l, exporter="", processors="", telemetry="metrics: {level: none}"):
    use = f"receivers: [otlp], processors: [{processors.split(':')[0]}], exporters: [otlp_http]"
    return (f"receivers: {{otlp: {{protocols: {{grpc: {{endpoint: 'localhost:{l.grpc}'}}, http: {{endpoint: 'localhost:{l.http}'}}}}}}}}\nprocessors: {{{processors}}}\n"
            f"exporters: {{otlp_http: {{endpoint: 'http://127.0.0.1:{l.backend.port}'{', ' + exporter if exporter else ''}}}}}\n"
            f"service: {{telemetry: {{{telemetry}}}, pipelines: {{traces: {{{use}}}, logs: {{{use}}}, metrics: {{{use}}}}}}}\n")


SOON = "retry_on_failure: {initial_interval: 200ms, max_interval: 300ms, randomization_factor: 0}"


def later(l, most=10):
    """Invocations until everything arrived that a failure held up."""
    for _ in range(most):
        if not set(l.sent) - set(l.backend.got):
            return
        l.invoke(lambda: time.sleep(0.3), arrives=False)
    l.problem(f"{len(set(l.sent) - set(l.backend.got))} of {len(l.sent)} had not arrived after {most} more invocations")


# The cases

@case
def start(l):
    """register, subscribe, next: their order, headers and bodies; SHUTDOWN without an invocation"""
    l.start()
    register = l.calls[0]
    if register.headers.get("Lambda-Extension-Name") != os.path.basename(A.extension):
        l.problem(f"Lambda-Extension-Name: {register.headers.get('Lambda-Extension-Name')}")
    if sorted(json.loads(register.body).get("events", [])) != ["INVOKE", "SHUTDOWN"]:
        l.problem(f"registered with {register.body}")
    if l.calls[1].headers.get("Content-Type") != "application/json":
        l.problem(f"subscribed with Content-Type {l.calls[1].headers.get('Content-Type')}")
    l.shutdown()


@case
def one_invocation(l):
    """everything is there before it asks for the next event"""
    l.start()
    l.quick(l.invoke(l.send), 0.5, "asking for the next event")
    l.shutdown()


@case
def signals(l):
    """traces, logs and metrics in one invocation"""
    l.start()
    l.invoke(lambda: [l.send(5, kind) for kind in ("traces", "logs", "metrics")])
    l.shutdown()


@case
def many_invocations(l):
    """150 short ones over one kept connection, nothing lost or doubled"""
    l.start()
    dice = random.Random(1)
    for _ in range(150):
        l.invoke(lambda: l.send(dice.randint(1, 9), keep=True), late=dice.choice((0, 0.005, 0.025)))
    l.shutdown()


@case
def burst(l):
    """24 requests of the function at once"""
    l.start()
    l.backend.delay = 0.05
    for _ in range(3):
        def work():
            with concurrent.futures.ThreadPoolExecutor(24) as pool:
                list(pool.map(l.send, [20] * 24))
        l.invoke(work)
    l.shutdown()


@case
def slow_backend(l):
    """answers after 300 ms"""
    l.start()
    l.backend.delay = 0.3
    for _ in range(5):
        l.invoke(l.send)
    l.shutdown()


@case
def dead_backend(l):
    """nobody listens for two invocations, then somebody does; pauses between retries hold up nobody"""
    l.start(pipeline(l, SOON), up=False)
    for _ in range(2):
        l.quick(l.invoke(l.send, arrives=False), 1, "asking for the next event")
    l.backend.up()
    l.invoke(l.send, arrives=False)
    later(l)
    l.shutdown()


@case
def hanging_backend(l):
    """no answer: asks for the next event before the deadline all the same"""
    l.start(pipeline(l, SOON))
    l.backend.hangs = True
    l.invoke(l.send, timeout=1.5, arrives=False, cut=True)
    l.backend.hangs = False
    l.invoke(l.send, arrives=False)
    later(l)
    l.shutdown()


@case
def exporter_timeout(l):
    """no answer: the exporter's own timeout ends the wait"""
    l.start(pipeline(l, "timeout: 500ms, retry_on_failure: {enabled: false}"))
    l.backend.hangs = True
    l.quick(l.invoke(l.send, arrives=False), 1.5, "asking for the next event")
    l.backend.hangs = False
    l.sent.clear()
    l.invoke(l.send)
    l.shutdown()


@case
def no_traffic(l):
    """invocations that send nothing are over at once"""
    l.start()
    for _ in range(5):
        l.quick(l.invoke(), 0.3, "asking for the next event")
    l.shutdown()


@case
def late_done(l):
    """the end of an earlier request comes late and twice"""
    l.start()
    l.invoke(l.send)
    for _ in range(2):
        old = ("platform.runtimeDone", {"requestId": l.last, "status": "success"})
        l.invoke(lambda: [time.sleep(0.2), l.tell(old), time.sleep(0.2), l.send()], first=(old, old))
    l.shutdown()


@case
def other_events(l):
    """lines of the function between the events, which have text for a record"""
    l.start()
    for _ in range(2):
        l.quick(l.invoke(l.send, among=[("function", 'a line about "type":"platform.runtimeDone"\n'), ("extension", "\u2028")]), 0.5, "asking for the next event")
    l.shutdown()


def held(l, exporter="", processors=""):
    """What the configuration holds stays over a freeze and leaves in the next invocation."""
    l.start(pipeline(l, exporter, processors))
    l.quick(l.invoke(l.send, arrives=False), 0.6, "asking for the next event")
    if l.there:
        l.problem("the batch did not wait for its timeout")
    l.backend.delay = 0.3
    # Ends while the batch is on its way.
    l.invoke(lambda: l.backend.wait_open(3) or l.problem("the batch did not leave"))
    l.shutdown()


def left(l, exporter="", processors=""):
    """What the configuration holds leaves at SHUTDOWN."""
    l.start(pipeline(l, exporter, processors))
    l.backend.delay = 0.3
    for _ in range(3):
        l.quick(l.invoke(l.send, arrives=False), 0.6, "asking for the next event")
    if l.there:
        l.problem("the batch did not wait for its timeout")
    l.shutdown()


@case
def batch_held(l):
    """`batch` holds over a freeze and leaves in the next invocation"""
    held(l, processors="batch: {timeout: 1s}")


@case
def batch_at_shutdown(l):
    """`batch` holds over three freezes and leaves at SHUTDOWN"""
    left(l, processors="batch: {timeout: 60s}")


@case
def queue_batch_held(l):
    """`sending_queue::batch` holds over a freeze and leaves in the next invocation"""
    held(l, "sending_queue: {batch: {flush_timeout: 1s, min_size: 1000}}")


@case
def queue_batch_at_shutdown(l):
    """`sending_queue::batch` holds over three freezes and leaves at SHUTDOWN"""
    left(l, "sending_queue: {batch: {flush_timeout: 60s, min_size: 1000}}")


def timers(l, exporter="", processors="", telemetry="metrics: {level: none}"):
    """A timer that ends just when the extension asks for the next event starts no request that the freeze cuts."""
    l.start(pipeline(l, exporter, processors, telemetry))
    dice = random.Random(1)
    for _ in range(150):
        l.invoke(lambda: [l.send(keep=True), time.sleep(dice.random() * 0.012)], late=0, arrives=False)
    l.shutdown()


@case
def batch_timer(l):
    """`batch` with a timeout as short as the invocations"""
    timers(l, processors="batch: {timeout: 10ms}")


@case
def queue_batch_timer(l):
    """`sending_queue::batch` with a timeout as short as the invocations"""
    timers(l, "sending_queue: {batch: {flush_timeout: 10ms, min_size: 1000}}")


@case
def own_metrics_timer(l):
    """the collector's own metrics, pushed as often as there are invocations"""
    timers(l, telemetry=f"metrics: {{level: normal, readers: [{{periodic: {{interval: 10, exporter: {{otlp: {{protocol: http/protobuf, endpoint: 'http://127.0.0.1:{l.backend.port}/own/v1/metrics'}}}}}}}}]}}")


@case
def init_timer(l):
    """a push of own metrics that is due just when the extension asks for its first event"""
    dice = random.Random(1)
    l.backend.own_delay = 0.005
    for _ in range(60):
        l.start(pipeline(l, telemetry=f"metrics: {{level: normal, readers: [{{periodic: {{interval: {dice.randint(1, 6)}, exporter: {{otlp: {{protocol: http/protobuf, endpoint: 'http://127.0.0.1:{l.backend.port}/own/v1/metrics'}}}}}}}}]}}"))
        l.asked.wait(10)
        time.sleep(0.02)
        while l.backend.cut:
            l.problem("first event: " + l.backend.cut.pop())
        l.shutdown()
        l.backend.down()
        l.asked.clear()
        l.calls = []


@case
def retry_timer(l):
    """retries as often as there are invocations, of what a backend refuses half of the time"""
    l.backend.refuses = 2
    timers(l, "retry_on_failure: {initial_interval: 10ms, max_interval: 10ms, randomization_factor: 0}")


@case
def dead_at_shutdown(l):
    """something waits for a retry at SHUTDOWN: out in time, exit code 0"""
    l.start(pipeline(l), up=False)
    l.invoke(l.send, arrives=False)
    l.shutdown(lost=True)


@case
def hanging_at_shutdown(l):
    """no answer to what `batch` held: out in time all the same"""
    l.start(pipeline(l, processors="batch: {timeout: 60s}"))
    l.invoke(l.send, arrives=False)
    l.backend.hangs = True
    l.shutdown(lost=True)


@case
def own_metrics(l):
    """a push of the collector's own metrics is not cut either"""
    reader = f"{{periodic: {{interval: 700, exporter: {{otlp: {{protocol: http/protobuf, endpoint: 'http://127.0.0.1:{l.backend.port}/own/v1/metrics'}}}}}}}}"
    l.start(pipeline(l, telemetry=f"metrics: {{level: normal, readers: [{reader}]}}"))
    l.backend.own_delay = 0.3
    for _ in range(3):
        l.invoke(lambda: [l.send(), wait(lambda: not l.backend.open, 3), l.backend.wait_open(3) or l.problem("no push")])
    l.shutdown()


@case
def idle_connection(l):
    """the backend closed its idle connection during the freeze"""
    l.start()
    for _ in range(3):
        l.quick(l.invoke(l.send), 1, "asking for the next event")
        l.backend.close_connections()
        time.sleep(0.1)
    l.shutdown()


@case
def function_timeout(l):
    """the function does not end: asks at the deadline, then SHUTDOWN because of the timeout"""
    l.start()
    l.invoke(l.send, timeout=1.5, done=False)
    l.shutdown("timeout")


@case
def bad_yaml(l):
    """init/error and exit code 1 for a file that is no YAML, one that is wrong, one that is not there"""
    for text in ("receivers: [", pipeline(l).replace("exporters: [otlp_http]", "exporters: [missing]"), None):
        l.calls, l.over = [], False
        l.spawn(l.write(text) if text else os.path.join(l.folder, "missing.yaml"))
        l.reported("/init/error")


@case
def port_taken(l):
    """init/error and exit code 1 when a receiver cannot listen"""
    with socket.create_server(("127.0.0.1", l.http)), socket.create_server(("::1", l.http), family=socket.AF_INET6) if A.six else open(os.devnull):
        l.spawn(l.write(pipeline(l)))
        l.reported("/init/error")


@case
def register_refused(l):
    """403 for register: exit code 1 and no other call"""
    l.register_status = 403
    l.spawn(l.write(pipeline(l)))
    l.ends(1, 10, "the refusal")
    if len(l.calls) != 1:
        l.problem(f"{len(l.calls)} calls")


@case
def next_fails(l):
    """500 for next: exit/error and exit code 1"""
    l.start()
    l.invoke(l.send)
    l.thaw()
    l.events.put((500, b'{"errorMessage":"broken","errorType":"InternalError"}'))
    l.reported("/exit/error", 2 * A.slow)


def emulated(l, status):
    l.freezes, l.telemetry_status = False, status
    l.start()
    for _ in range(3):
        def work():
            if not l.asked.wait(1 * A.slow):
                l.problem("does not ask for the next event at once")
            l.send()
        l.invoke(work, arrives=False)
        if not wait(lambda: not set(l.sent) - set(l.backend.got), 1 * A.slow):
            l.problem("the function's telemetry does not arrive")
    l.shutdown()


@case
def telemetry_api_202(l):
    """an emulator that answers the subscription with 202"""
    emulated(l, 202)


@case
def telemetry_api_404(l):
    """an emulator that does not know the Telemetry API"""
    emulated(l, 404)


@case
def managed_instances(l):
    """registers for SHUTDOWN only and does not subscribe"""
    l.managed, l.freezes = True, False
    l.start()
    if json.loads(l.calls[0].body).get("events") != ["SHUTDOWN"]:
        l.problem(f"registered with {l.calls[0].body}")
    for _ in range(3):
        l.send()
    if not wait(lambda: not set(l.sent) - set(l.backend.got), 2 * A.slow):
        l.problem("the function's telemetry does not arrive")
    l.shutdown()


def source(l, uri, env={}):
    l.start(uri=uri, env=env)
    l.invoke(l.send)
    l.shutdown()


@case
def config_file_uri(l):
    """the configuration from file:"""
    source(l, "file:" + l.write(pipeline(l)))


@case
def config_yaml_uri(l):
    """the configuration from yaml:"""
    source(l, "yaml:" + pipeline(l))


@case
def config_env_uri(l):
    """the configuration from env:"""
    source(l, "env:COLLECTOR_CONFIG", {"COLLECTOR_CONFIG": pipeline(l)})


@case
def default_config(l):
    """the configuration of the layer, on ports 4317 and 4318"""
    l.spawn(None if os.path.exists(INSTALLED) else DEFAULT)
    if not l.asked.wait(10):
        raise Broken("never asked for the first event")
    kinds = {"traces": "spans", "logs": "log records", "metrics": "metrics"}
    l.invoke(lambda: [l.send(7, kind, port=4318) for kind in kinds], arrives=False)
    for text in kinds.values():
        if not re.search(rf'"{text}": ?7\b', l.log()):
            l.problem(f"the log does not count the {text}")
    l.shutdown(lost=True)


@case
def not_in_lambda(l):
    """without AWS_LAMBDA_RUNTIME_API: says so, exit code 1"""
    l.spawn(l.write(pipeline(l)), {"AWS_LAMBDA_RUNTIME_API": None})
    l.ends(1, 10, "the start")
    if not l.log().strip():
        l.problem("says nothing")


@case
def grpc(l):
    """the function sends over gRPC"""
    l.start()
    for _ in range(3):
        def work():
            r = json.loads(subprocess.run([A.tool, "load", "-proto", "grpc", "-addr", f"localhost:{l.grpc}", "-c", "4", "-conns", "1", "-spans", "10", "-rate", "50", "-t", "200ms"], capture_output=True, check=True).stdout)
            if r["errors"]:
                l.problem(f"{r['errors']} errors: {r['last_error']}")
            l.count += r["spans"]
        l.invoke(work)
        if len(l.there) != l.count:
            l.problem(f"{len(l.there)} of {l.count} spans had arrived when it asked for the next event")
        l.backend.got, l.count = [], 0
    l.shutdown()


def run(name, number, top):
    folder = os.path.join(top, name)
    os.makedirs(folder)
    l = Lambda(name, number, folder)
    try:
        CASES[name](l)
    except Broken as e:
        l.problems.append(str(e))
    except Exception:
        l.problems.append(traceback.format_exc())
    finally:
        l.close()
    return l


def main():
    p = argparse.ArgumentParser(usage=__doc__.split("usage: ")[1])
    p.add_argument("--extension")
    p.add_argument("--tool")
    p.add_argument("--only", default="")
    p.add_argument("--jobs", type=int, default=16)
    p.add_argument("--slow", type=float, default=1)
    p.add_argument("--original", action="store_true")
    p.add_argument("--list", action="store_true")
    p.parse_args(namespace=A)
    chosen = [n for n in CASES if (not A.only or n in A.only.split(",")) and (A.tool or n != "grpc")]
    if A.list or not A.extension:
        return print("\n".join(f"{n}: {CASES[n].__doc__}" for n in CASES))
    top = tempfile.mkdtemp(prefix="otelcol-lambda-")
    A.extension = os.path.abspath(A.extension)
    if os.path.basename(os.path.dirname(A.extension)) != "extensions":
        os.mkdir(os.path.join(top, "extensions"))
        A.extension = shutil.copy(A.extension, os.path.join(top, "extensions", "otelcol"))
    try:
        A.sandbox, A.resolves = socket.gethostbyname("sandbox.localdomain"), True
    except OSError:
        A.sandbox, A.resolves = "127.0.0.1", False
    try:
        socket.create_server(("::1", 0), family=socket.AF_INET6).close()
        A.six = True
    except OSError:
        A.six = False
    bad = differ = 0
    with concurrent.futures.ThreadPoolExecutor(A.jobs) as pool:
        for l in pool.map(lambda n: run(n, list(CASES).index(n), top), chosen):
            known = A.original and ORIGINAL.get(l.name)
            bad += bool(l.problems) and not known
            differ += bool(l.problems and known)
            print(f"{'! ' if l.problems and not known else '  '}{l.name}: {CASES[l.name].__doc__}" + (f"; differs as known: {known}" if l.problems and known else ""), flush=True)
            for text in [] if known else l.problems[:8]:
                print("    " + text.replace("\n", "\n    "))
            if l.problems and not known:
                print("".join(f"    | {line[:400]}\n" for line in l.log().splitlines()[-12:]), end="", flush=True)
    shutil.rmtree(os.path.join(top, "extensions"), ignore_errors=True)
    print(f"{len(chosen)} cases, {bad} failed{f', {differ} differ as known' if A.original else ''}; files in {top}")
    raise SystemExit(bad > 0)


main()
