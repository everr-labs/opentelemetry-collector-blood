#!/usr/bin/env python3
"""Starts the Go collector and the port with files that pass validation but cannot run, and compares
what they print and how they exit.

usage: python3 -I failures.py --go BIN --blood BIN [--only TEXT] [--show N]
"""
import argparse
import difflib
import json
import os
import re
import signal
import socket
import subprocess
import sys
import tempfile
import time

NOP = "receivers: {nop: }\nexporters: {nop: }\n"
RUN = "pipelines: {traces: {receivers: [nop], exporters: [nop]}}"
QUIET = "telemetry: {metrics: {level: none}}"
OTLP = "receivers: {otlp: {protocols: {%s}}}\nexporters: {debug: %s}\nservice: {" + QUIET + ", pipelines: {traces: {receivers: [otlp], exporters: [debug]}}}\n"
OUT = "receivers: {nop: }\nexporters: {%s}\nservice: {" + QUIET + ", pipelines: {traces: {receivers: [nop], exporters: [%s]}}}\n"


def telemetry(text, more=""):
    return NOP + more + "service: {telemetry: {" + text + "}, " + RUN + "}\n"


def reader(text):
    return telemetry("metrics: {readers: [" + text + "]}")


def processor(text):
    return telemetry("metrics: {level: none}, logs: {processors: [" + text + "]}")


def spans(text):
    return telemetry("metrics: {level: none}, traces: {" + text + "}")


def view(text):
    return telemetry("metrics: {readers: [{pull: {exporter: {prometheus: {host: 127.0.0.1, port: 34319}}}}], level: detailed, views: [" + text + "]}")


def clash(name, how):
    """A pipeline with every kind of processor whose metrics a view puts together in an impossible way."""
    return OTLP.split("exporters:")[0] % "http: {endpoint: '127.0.0.1:34318'}" + "exporters: {debug: {sending_queue: {batch: {min_size: 1}}}}\nprocessors: {batch: , memory_limiter: {limit_mib: 1000, check_interval: 1s}, queue_batch: {batch: {min_size: 1}}}\nservice: {telemetry: {metrics: {level: detailed, " \
        "readers: [{pull: {exporter: {prometheus: {host: 127.0.0.1, port: 34319}}}}], views: [{selector: {" + name + "}, stream: {aggregation: {" + how + ": {}}}}]}}, pipelines: {traces: {receivers: [otlp], processors: [memory_limiter, batch, queue_batch], exporters: [debug]}}}\n"


GRPC = "grpc: {endpoint: '127.0.0.1:34318', %s}"
HTTP = "http: {endpoint: '127.0.0.1:34318', %s}"
KEYS = "cert_file: CERTS/cert.pem, key_file: CERTS/key.pem"
CASES = {
    "port in use": OTLP % ("grpc: {endpoint: '127.0.0.1:34317'}", ""),
    "http port in use": OTLP % ("http: {endpoint: '127.0.0.1:34317'}", ""),
    "unknown host": OTLP % ("grpc: {endpoint: 'nohost.invalid:1'}", ""),
    "no port": OTLP % ("grpc: {endpoint: '127.0.0.1'}", ""),
    "grpc auth missing": OTLP % (GRPC % "auth: {authenticator: x}", ""),
    "http auth missing": OTLP % (HTTP % "auth: {authenticator: x}", ""),
    "http middleware missing": OTLP % (HTTP % "middlewares: [{id: x}]", ""),
    "grpc middleware missing": OTLP % (GRPC % "middlewares: [{id: x}]", ""),
    "certificate missing": OTLP % (GRPC % "tls: {cert_file: /nope, key_file: /nope}", ""),
    "http certificate missing": OTLP % (HTTP % "tls: {cert_file: /nope, key_file: /nope}", ""),
    "http client ca missing": OTLP % (HTTP % "tls: {client_ca_file: /nope}", ""),
    "tpm key": OTLP % (GRPC % "tls: {cert_file: /nope, key_file: /nope, tpm: {enabled: true, path: /dev/nope}}", ""),
    "tpm key of an exporter": OUT % ("otlp_grpc: {endpoint: 'h:1', tls: {cert_file: /nope, key_file: /nope, tpm: {enabled: true, path: /dev/nope}}}", "otlp_grpc"),
    "storage missing": OTLP % (GRPC % "", "{sending_queue: {storage: file_storage}}"),
    "exporter ca missing": OUT % ("otlp_grpc: {endpoint: 'h:1', tls: {ca_file: /nope}}", "otlp_grpc"),
    "http exporter ca missing": OUT % ("otlp_http: {endpoint: 'https://h:1', tls: {ca_file: /nope}}", "otlp_http"),
    "exporter key without certificate": OUT % ("otlp_grpc: {endpoint: 'h:1', tls: {key_file: /nope}}", "otlp_grpc"),
    "http exporter auth missing": OUT % ("otlp_http: {endpoint: 'http://h:1', auth: {authenticator: x}}", "otlp_http"),
    "exporter middleware missing": OUT % ("otlp_grpc: {endpoint: 'h:1', middlewares: [{id: x}]}", "otlp_grpc"),
    "debug path": OTLP % (GRPC % "", "{use_internal_logger: false, output_paths: [/nope/x]}"),
    "log path": telemetry("logs: {output_paths: [/nope/x]}"),
    "log error path": telemetry("logs: {error_output_paths: ['ftp://x']}"),
    "log encoding": telemetry("logs: {encoding: bogus}"),
    "metrics port in use": telemetry("metrics: {readers: [{pull: {exporter: {prometheus: {host: 127.0.0.1, port: 34317}}}}]}"),
    "zpages host": NOP + "extensions: {zpages: {endpoint: 'nohost.invalid:1'}}\nservice: {extensions: [zpages], " + QUIET + ", " + RUN + "}\n",
    "json log": telemetry("metrics: {level: none}, logs: {encoding: json, disable_caller: true, initial_fields: {b: [1, {x: y}], a: 1.5}}"),
    "resource": telemetry("resource: {a: b, service.name: null}, metrics: {level: none}"),
    "resource attributes": telemetry("resource: {attributes: [{name: a, value: b}, {name: n, value: 5}, {name: l, value: [x, z], type: string_array}]}, metrics: {level: none}"),
    "resource schema": telemetry("resource: {schema_url: 'http://x', attributes: [{name: service.name, value: me}]}, metrics: {level: none}"),
    "reader without exporter": reader("{periodic: {exporter: {}}}"),
    "reader with both": reader("{periodic: {exporter: {console: {}}}, pull: {exporter: {prometheus: {host: 127.0.0.1, port: 34319}}}}"),
    "empty reader": reader("{}"),
    "two exporters": reader("{periodic: {exporter: {console: {}, otlp: {protocol: grpc, endpoint: 'http://h:1'}}}}"),
    "protocol": reader("{periodic: {exporter: {otlp: {protocol: smoke, endpoint: 'http://h:1'}}}}"),
    "protocol json": reader("{periodic: {exporter: {otlp: {protocol: http/json, endpoint: 'http://h:1'}}}}"),
    "endpoint": reader("{periodic: {exporter: {otlp: {protocol: http/protobuf, endpoint: 'h'}}}}"),
    "endpoint without scheme": reader("{periodic: {exporter: {otlp: {protocol: http/protobuf, endpoint: 'h:4318'}}}}"),
    "grpc endpoint": reader("{periodic: {exporter: {otlp: {protocol: grpc, endpoint: 'h'}}}}"),
    "compression": reader("{periodic: {exporter: {otlp: {protocol: grpc, endpoint: 'http://h:1', compression: zip}}}}"),
    "temporality": reader("{periodic: {exporter: {otlp: {protocol: grpc, endpoint: 'http://h:1', temporality_preference: never}}}}"),
    "headers list": reader("{periodic: {exporter: {otlp: {protocol: grpc, endpoint: 'http://h:1', headers_list: 'a'}}}}"),
    "reader certificate": reader("{periodic: {exporter: {otlp: {protocol: http/protobuf, endpoint: 'https://h:1', certificate: /nope}}}}"),
    "reader client key": reader("{periodic: {exporter: {otlp: {protocol: grpc, endpoint: 'https://h:1', client_key: /nope}}}}"),
    "several bad readers": reader("{periodic: {exporter: {}}}, {pull: {exporter: {}}}, {periodic: {exporter: {otlp: {protocol: smoke, endpoint: 'http://h:1'}}}}"),
    "prometheus labels twice": reader("{pull: {exporter: {prometheus: {host: 127.0.0.1, port: 34319, with_resource_constant_labels: {included: [a], excluded: [a]}}}}}"),
    "prometheus without host": reader("{pull: {exporter: {prometheus: {port: 34319}}}}"),
    "prometheus without port": reader("{pull: {exporter: {prometheus: {host: 127.0.0.1}}}}"),
    "view without selector": view("{stream: {name: x}}"),
    "view with empty selector": view("{selector: {}, stream: {name: x}}"),
    "view with keys twice": view("{selector: {instrument_name: x}, stream: {attribute_keys: {included: [a], excluded: [a]}}}"),
    "view with type": view("{selector: {instrument_type: bogus}, stream: {name: x}}"),
    "view of a name pattern with a name": view("{selector: {instrument_name: 'otelcol_receiver_*'}, stream: {name: x}}"),
    **{f"{how} of {name}": clash(name, how) for name, how in [(f"instrument_name: otelcol_{n}", h) for n, h in [
        ("exporter_queue_size", "sum"), ("process_memory_rss", "sum"), ("process_uptime", "last_value"), ("process_cpu_seconds", "sum"), ("receiver_accepted_spans", "last_value"), ("exporter_sent_logs", "last_value"),
        ("exporter_in_flight_requests", "last_value"), ("processor_batch_timeout_trigger_send", "last_value"), ("processor_batch_metadata_cardinality", "last_value"), ("processor_queuebatch_enqueue_size", "last_value"),
        ("processor_incoming_items", "last_value"), ("processor_memory_limiter_accepted_spans", "last_value"), ("exporter_queue_batch_send_size", "sum"), ("exporter_queue_size", "last_value")]]
       + [(f"instrument_type: {k}", h) for k in ("counter", "histogram", "up_down_counter", "observable_counter", "observable_gauge", "observable_up_down_counter") for h in ("sum", "last_value")]},
    "span processor without exporter": spans("processors: [{batch: {exporter: {}}}]"),
    "span processor with both": spans("processors: [{batch: {exporter: {console: {}}}, simple: {exporter: {console: {}}}}]"),
    "empty span processor": spans("processors: [{}, {}]"),
    "span exporter with both": spans("processors: [{simple: {exporter: {console: {}, otlp: {protocol: grpc, endpoint: 'http://h:1'}}}}]"),
    "span batch size": spans("processors: [{batch: {max_export_batch_size: -1, exporter: {console: {}}}}]"),
    "span timeout": spans("processors: [{batch: {export_timeout: -1, exporter: {console: {}}}}]"),
    "span queue": spans("processors: [{batch: {max_queue_size: -1, exporter: {console: {}}}}]"),
    "span delay": spans("processors: [{batch: {schedule_delay: -1, exporter: {console: {}}}}]"),
    "span protocol": spans("processors: [{simple: {exporter: {otlp: {protocol: smoke, endpoint: 'http://h:1'}}}}]"),
    "empty sampler": spans("sampler: {}, processors: [{simple: {exporter: {console: {}}}}]"),
    "empty samplers": spans("sampler: {parent_based: {root: {}, local_parent_sampled: {}}}, processors: [{simple: {exporter: {console: {}}}}, {}]"),
    "odd propagator": spans("propagators: [tracecontext, smoke], processors: [{simple: {exporter: {console: {}}}}]"),
    "odd propagator without processors": spans("propagators: [smoke]"),
    "traces off": spans("level: none, processors: [{simple: {exporter: {console: {}}}}]"),
    "log processor without exporter": processor("{batch: {exporter: {}}}"),
    "tpm of a grpc server": OTLP % (GRPC % ("tls: {" + KEYS + ", tpm: {enabled: true, path: /dev/x}}"), ""),
    "tpm of an http server": OTLP % (HTTP % ("tls: {" + KEYS + ", tpm: {enabled: true}}"), ""),
    "tpm of a grpc client": OUT % ("otlp_grpc: {endpoint: 'h:1', tls: {" + KEYS + ", tpm: {enabled: true}}}", "otlp_grpc"),
    "tpm of an http client": OUT % ("otlp_http: {endpoint: 'http://h:1', tls: {" + KEYS + ", tpm: {enabled: true}}}", "otlp_http"),
    "tpm without a certificate": OUT % ("otlp_http: {endpoint: 'http://h:1', tls: {tpm: {enabled: true}}}", "otlp_http"),
    "tpm switched off": OUT % ("otlp_http: {endpoint: 'http://h:1', tls: {" + KEYS + ", tpm: {enabled: false, path: x, owner_auth: y}}}", "otlp_http"),
    "typed attributes": telemetry("metrics: {level: none}, resource: {service.instance.id: fixed, attributes: [{name: a, value: '5', type: int}, {name: b, value: [1, 2], type: int_array}, {name: c, value: 1.5, type: string}, {name: d, value: true, type: bool}, {name: e, value: [a, b], type: string_array}, {name: f, value: 3, type: double}]}"),
    "typed attributes kept apart": telemetry("metrics: {level: none}, resource: {attributes: [{name: service.instance.id, value: fixed}, {name: a, value: 5, type: string}, {name: b, value: [1.5, 2], type: double_array}, {name: c, value: 7, type: int}, {name: d, value: [true], type: bool_array}, {name: e, value: null}]}"),
    "development logs": telemetry("metrics: {level: none}, logs: {development: true, level: debug}"),
    "development logs in json": telemetry("metrics: {level: none}, logs: {development: true, encoding: json, disable_caller: true, disable_stacktrace: true}"),
    "zipkin spans": spans("processors: [{simple: {exporter: {zipkin: {endpoint: 'http://127.0.0.1:1'}}}}]"),
    "zipkin spans in batches": spans("processors: [{batch: {exporter: {zipkin: {endpoint: 'http://127.0.0.1:1', timeout: 5}}}}]"),
    "jaeger sampler": spans("sampler: {jaeger_remote: {endpoint: 'http://127.0.0.1:1', interval: 5, initial_sampler: {always_on: }}}, processors: [{simple: {exporter: {console: {}}}}]"),
    "ratio sampler without ratio": spans("sampler: {trace_id_ratio_based: {}}, processors: [{simple: {exporter: {console: {}}}}]"),
    "opencensus reader": reader("{pull: {exporter: {prometheus: {host: 127.0.0.1, port: 34319}}}, producers: [{opencensus: {}}]}"),
    "unknown producers": reader("{pull: {exporter: {prometheus: {host: 127.0.0.1, port: 34319}}}, producers: [{prometheus: {}}, {other: 1}]}"),
    "auth parameters": OTLP % (HTTP % "auth: {authenticator: x, request_params: [a, b]}", ""),
    "log processor with both": processor("{batch: {exporter: {console: {}}}, simple: {exporter: {console: {}}}}"),
    "empty log processor": processor("{}"),
    "log batch size": processor("{batch: {max_export_batch_size: -1, exporter: {console: {}}}}"),
    "log delay": processor("{batch: {schedule_delay: -1, exporter: {console: {}}}}"),
    "log protocol": processor("{simple: {exporter: {otlp: {protocol: smoke, endpoint: 'http://h:1'}}}}"),
    "log compression": processor("{simple: {exporter: {otlp: {protocol: grpc, endpoint: 'http://h:1', compression: zip}}}}"),
}


def mixtures():
    """Every one and every two of the faults a server or client can have at its start."""
    faults = {
        "tls": "tls: {cert_file: /nope.crt, key_file: /nope.key}", "no auth": "auth: {authenticator: x}", "wrong auth": "auth: {authenticator: zpages}",
        "no middleware": "middlewares: [{id: x}]", "wrong middleware": "middlewares: [{id: zpages}, {id: x}]", "no routing": "ROUTING_middleware: {id: x}", "wrong routing": "ROUTING_middleware: {id: zpages}",
    }
    places = {
        "grpc server": ("listener", "receivers: {otlp: {protocols: {grpc: {endpoint: '127.0.0.1:PORT', %s}}}}\nexporters: {nop: }\nextensions: {zpages: {endpoint: '127.0.0.1:34320'}}\n", "otlp", "nop"),
        "http server": ("listener", "receivers: {otlp: {protocols: {http: {endpoint: '127.0.0.1:PORT', %s}}}}\nexporters: {nop: }\nextensions: {zpages: {endpoint: '127.0.0.1:34320'}}\n", "otlp", "nop"),
        "zpages": ("listener", "receivers: {nop: }\nexporters: {nop: }\nextensions: {zpages: {endpoint: '127.0.0.1:PORT', %s}}\n", "nop", "nop"),
        "grpc client": ("dialer", "receivers: {nop: }\nexporters: {otlp_grpc: {endpoint: '127.0.0.1:PORT', %s}}\nextensions: {zpages: {endpoint: '127.0.0.1:34320'}}\n", "nop", "otlp_grpc"),
        "http client": ("dialer", "receivers: {nop: }\nexporters: {otlp_http: {endpoint: 'http://127.0.0.1:PORT', %s}}\nextensions: {zpages: {endpoint: '127.0.0.1:34320'}}\n", "nop", "otlp_http"),
    }
    for place, (routing, text, receiver, exporter) in places.items():
        for a in faults:
            for b in faults:
                if a > b or (a != b and a.split()[-1] == b.split()[-1]):
                    continue
                for port in ("34317", "34318"):
                    settings = ", ".join(dict.fromkeys([faults[a], faults[b]])).replace("ROUTING", routing)
                    yield f"mixture: {place} with {a} and {b} on {port}", text.replace("PORT", port) % settings + "service: {extensions: [zpages], " + QUIET + f", pipelines: {{traces: {{receivers: [{receiver}], exporters: [{exporter}]}}}}}}\n"


def transports():
    """Every transport with every form of address, also those that work."""
    places = {
        "grpc": "receivers: {otlp: {protocols: {grpc: {%s}}}}\nexporters: {nop: }\nservice: {",
        "http": "receivers: {otlp: {protocols: {http: {%s}}}}\nexporters: {nop: }\nservice: {",
        "zpages": "receivers: {otlp: {protocols: {http: {endpoint: '127.0.0.1:34321'}}}}\nexporters: {nop: }\nextensions: {zpages: {%s}}\nservice: {extensions: [zpages], ",
    }
    addresses = ["127.0.0.1:34318", "[::1]:34318", ":34318", "localhost:34318", "0.0.0.0:34318", "127.0.0.1", "nohost.invalid:1", "127.0.0.1:nope", "127.0.0.1:+", "127.0.0.1:-1", "[::1]:ddi-tcp-1", ":CAIlic", "127.0.0.1:DDI-TCP-1", "",
                 "FOLDER/s", "/nope/s", "FOLDER/" + "s" * 120, r"\\.\pipe\x", "3:4317"]
    for place, text in places.items():
        for kind in ("tcp", "tcp4", "tcp6", "udp", "udp4", "udp6", "ip", "ip4", "ip6", "ip4:icmp", "unix", "unixgram", "unixpacket", "npipe", "vsock"):
            for address in addresses:
                yield f"transport {kind} for {place}: {address[:30] or 'no address'}", text % f"endpoint: '{address}', transport: '{kind}'" + QUIET + ", pipelines: {traces: {receivers: [otlp], exporters: [nop]}}}\n"


def endpoints():
    """Every way to write an address for the telemetry about the collector."""
    places = {
        "logs": "metrics: {level: none}, logs: {processors: [{batch: {exporter: {otlp: {%s}}}}]}",
        "traces": "metrics: {level: none}, traces: {processors: [{batch: {exporter: {otlp: {%s}}}}]}",
        "metrics": "metrics: {readers: [{periodic: {exporter: {otlp: {%s}}}}]}",
    }
    addresses = ["", "h", "h:", ":http", "h:http", "h:nope", "h:-1", "h:99999", "unix:///x", "unix:x", "unix:", "dns:///h:1", "passthrough:///h:1", "http://h:1", "https://h:1", "http://h", "HTTP://h:1",
                 "http://", "https://", "https:///x", "http://h:1/x y?a=b#c", "http://h:1#c", "h:1/x", "h/x", "[::1]:1", "[::1]", "::1:1", "[h", "h]", "%zz:1", "%zz", "h/%zz", "u:p@h:1", "a b:1", "\\x01", "xds:///h", "foo://h:1"]
    for place, text in places.items():
        for protocol in ("grpc", "http/protobuf"):
            for address in addresses:
                yield f"endpoint for {place} over {protocol}: {address or 'none'}", telemetry(text % f'protocol: {protocol}, timeout: 300, endpoint: "{address}"')
    for exporter in ("otlp_grpc", "otlp_http"):
        for address in addresses:
            yield f"endpoint for {exporter}: {address or 'none'}", OUT % (exporter + f': {{endpoint: "{address}"}}', exporter)
    for host in ("127.0.0.1", "localhost", "", "0.0.0.0", "::", "::1", "[::1]", "nohost.invalid", "%lo0", "/x", "a b"):
        for port in (34319, 0, 70000, -1):
            yield f"endpoint for Prometheus: {host or 'none'} and {port}", reader(f"{{pull: {{exporter: {{prometheus: {{host: '{host}', port: {port}}}}}}}}}")


GATES = {
    "mixture": ["--feature-gates=pkg.configmiddleware.CustomTCPRouting"],
    "transport": ["--feature-gates=pkg.confignet.vsockTransportEnabled"],
}
CASES.update(mixtures())
CASES.update(transports())
CASES.update(endpoints())


FRAME = r"\S[^\n\t]*\n\t\S+(?::\d+|\+0x[0-9a-f]+)"


def hide_stacks(text):
    """Puts STACK for the calls below a log entry. Each program shows its own, so only their form is compared."""
    text = re.sub(rf"^(?:(?!TIME|\d{{4}}-\d\d){FRAME}\n?)+", "STACK\n", text, flags=re.M).replace("\nSTACK\n", " STACK\n")
    text = re.sub(r'("(?:stacktrace|code.stacktrace|exception.stacktrace)": ?)("(?:\\.|[^"\\])*")',
                  lambda m: m[1] + ("STACK" if re.fullmatch(rf"{FRAME}(?:\n{FRAME})*", json.loads(m[2])) else m[2]), text)
    # The port has none on Linux.
    return text if sys.platform == "darwin" else re.sub(r'(?:,? ?"(?:stacktrace|code.stacktrace|exception.stacktrace)": ?| )STACK\b', "", text)


def tidy(text):
    text = re.sub(r"\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d\.\d+(Z|[-+]\d+)", "TIME", text)
    text = re.sub(r"[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}", "UUID", text)
    lines = []
    for line in hide_stacks(text).splitlines():
        # Go shows the whole configuration here, the port the endpoint.
        line = re.sub(r"(Starting zPages extension\t.*?), \"(config|endpoint)\": .*", r"\1}", line)
        line = re.sub(r"^\d{4}/\d\d/\d\d \d\d:\d\d:\d\d ", "TIME ", line)
        # Without a port each gets a free one.
        line = re.sub(r'(server\t.*"endpoint": "(?:\[::1?\]|0\.0\.0\.0|127\.0\.0\.1)):(?:49[2-9]|[56]\d\d)\d\d"', r'\1:FREE"', line)
        # The port finds such errors before it makes the first component, Go after the memory limiter.
        if "grpc_log" in line or "Will be removed" in line or "Memory limiter configured" in line:
            continue
        lines.append(line)
    return lines


def run(binary, path, args):
    p = subprocess.Popen([binary, "--config", path, *args], stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
    end = time.time() + 0.8
    while time.time() < end and p.poll() is None:
        time.sleep(0.02)
    if p.poll() is None:
        p.send_signal(signal.SIGTERM)
    try:
        out, _ = p.communicate(timeout=20)
    except subprocess.TimeoutExpired:
        p.kill()
        out = p.communicate()[0] + b"\ndid not stop"
    return tidy(out.decode("utf-8", "replace")) + [f"exit code {p.returncode}"]


def main():
    p = argparse.ArgumentParser()
    p.add_argument("--go", required=True)
    p.add_argument("--blood", required=True)
    p.add_argument("--only", default="")
    p.add_argument("--show", type=int, default=12)
    a = p.parse_args()
    busy = socket.create_server(("127.0.0.1", 34317))
    bad = panics = n = 0
    with tempfile.TemporaryDirectory() as folder:
        path = os.path.join(folder, "config.yaml")
        subprocess.run(["openssl", "req", "-x509", "-newkey", "ec", "-pkeyopt", "ec_paramgen_curve:prime256v1", "-nodes", "-days", "30", "-subj", "/CN=localhost", "-keyout", "key.pem", "-out", "cert.pem"],
                       cwd=folder, check=True, capture_output=True)
        for name, config in CASES.items():
            if a.only not in name:
                continue
            n += 1
            with open(path, "w") as f:
                f.write(config.replace("CERTS", folder).replace("FOLDER", folder))
            args = GATES.get(re.match(r"\w*", name)[0], [])
            go, blood = run(a.go, path, args), run(a.blood, path, args)
            # Go now and then hangs at its start when an extension reports a fatal error too early.
            tries = 5
            while go[-1] == "exit code -15" and tries:
                go = run(a.go, path, args)
                tries -= 1
            if go == blood:
                continue
            # Where Go crashes, the port says what is wrong.
            if any(x.startswith("panic: ") for x in go) and any(x.startswith("Error: ") for x in blood) and blood[-1] == "exit code 1":
                print("Go panics: " + name)
                panics += 1
                continue
            bad += 1
            print("differs: " + name)
            for d in list(difflib.unified_diff(go, blood, "go", "blood", lineterm="", n=0))[2:2 + a.show]:
                print("    " + d[:500])
    busy.close()
    print(f"{n} cases, {bad} differ, Go panics in {panics}")
    raise SystemExit(bad > 0)


main()
