"""Configurations to compare: upstream testdata and hand-written edge cases."""
import os

BASE = """receivers:
  otlp:
    protocols:
      grpc:
exporters:
  debug:
service:
  pipelines:
    traces:
      receivers: [otlp]
      exporters: [debug]
"""

# Where a component's testdata belongs in a full configuration.
HOMES = {
    "exporter/debugexporter": ["exporters::debug"],
    "exporter/exporterhelper/internal/queuebatch": ["processors::queue_batch", "exporters::otlp_grpc::sending_queue"],
    "exporter/otlpexporter": ["exporters::otlp_grpc", "exporters"],
    "exporter/otlphttpexporter": ["exporters::otlp_http", "exporters"],
    "extension/memorylimiterextension": ["extensions::memory_limiter"],
    "extension/zpagesextension": ["extensions::zpages"],
    "internal/memorylimiter": ["processors::memory_limiter"],
    "processor/batchprocessor": ["processors::batch"],
    "processor/queuebatchprocessor": ["processors::queue_batch"],
    "receiver/otlpreceiver": ["receivers::otlp"],
    "service/telemetry/otelconftelemetry/internal/migration": [
        "service::telemetry::logs", "service::telemetry::metrics", "service::telemetry::traces", "service::telemetry"],
    "service/telemetry/otelconftelemetry": ["service::telemetry", "service"],
    "config/confighttp": ["receivers::otlp::protocols::http"],
    "config/configoptional": ["receivers::otlp::protocols"],
}


def nest(path, text):
    out, pad = "", ""
    for key in path.split("::"):
        out += f"{pad}{key}:\n"
        pad += "  "
    return out + "".join(pad + line + "\n" if line else "\n" for line in text.split("\n"))


def upstream(root):
    for folder, _, files in sorted(os.walk(root)):
        for f in sorted(files):
            if not f.endswith((".yaml", ".yml")) or "/.github" in folder:
                continue
            path = os.path.join(folder, f)
            name = os.path.relpath(path, root)
            text = open(path, encoding="utf-8").read()
            yield name, text
            if "testdata" not in name:
                continue
            home = name.split("/testdata/")[0]
            for spot in HOMES.get(home, []):
                yield f"{name}@{spot}", nest(spot, text)


def on_base(spot, value):
    """BASE overridden by one nested value, as two sources."""
    return [BASE, nest(spot, value)]


def handwritten():
    n = 0

    def case(*texts, extra=()):
        nonlocal n
        n += 1
        return f"{n:03}", list(texts), list(extra)

    yield case(BASE)
    yield case("")
    yield case("---\n")
    yield case("# only a comment\n")
    yield case("null\n")
    yield case("[]\n")
    yield case("[a, b]\n")
    yield case("plain text\n")
    yield case("5\n")
    yield case("5.5\n")
    yield case("true\n")
    yield case("2020-01-02\n")
    yield case("18446744073709551615\n")
    yield case("1: a\n2: b\n")
    yield case("1: a\nb: c\n")
    yield case("a: b: c\n")
    yield case("a:\n\t- b\n")
    yield case("a: 1\na: 2\n")
    yield case("receivers: 5\n")
    yield case("receivers: [otlp]\n")
    yield case("receivers: x\nexporters: y\n")
    yield case("bogus: 1\nother: 2\n" + BASE)
    yield case(BASE + "connectors:\n")
    yield case(BASE + "connectors: {}\n")
    yield case(BASE + "connectors: ${env:UNSET}\n")
    yield case(BASE + "extensions: ${env:EMPTY}\n")
    yield case(BASE + "extensions: ${env:LIST}\n")
    yield case(BASE + "extensions: ${env:MAP}\n")
    yield case("a: &x {b: 1}\nc: *x\n")
    yield case("x: &x\n  otlp: {protocols: {grpc: }}\nreceivers: *x\nexporters: {debug: }\nservice: {pipelines: {logs: {receivers: [otlp], exporters: [debug]}}}\n")
    yield case(BASE + "---\nreceivers: {nop: }\n")

    # Component sections.
    for spot, value in [
        ("receivers", "bogus:"), ("receivers", "bogus/x: {a: b}"), ("exporters", "logging:"), ("exporters", "logging/x:"),
        ("receivers", "'otlp/': "), ("receivers", "'/x': "), ("receivers", "'': "), ("receivers", "'1x': "),
        ("receivers", "'otlp / b': {protocols: {http: }}"), ("receivers", "' otlp/b ': {bogus: 1}"),
        ("receivers", "{nop: , 'nop ': }"), ("receivers", "'otlp/a b': "), ("receivers", "'otlp/é': "),
        ("receivers", "'otlp/a/b/c': "), ("receivers", "nop: {a: b}"), ("receivers", "nop: 5"), ("receivers", "nop: [a]"),
        ("receivers", "nop: {}"), ("receivers", "otlp: x"), ("receivers", "otlp: []"), ("receivers", "otlp: {}"),
        ("receivers::otlp", "protocols:"), ("receivers::otlp", "protocols: {}"), ("receivers::otlp", "protocols: x"),
        ("receivers::otlp::protocols", "grpc: {enabled: false}"), ("receivers::otlp::protocols", "http: {enabled: false}"),
        ("receivers::otlp::protocols", "{grpc: {enabled: false}, http: {enabled: true}}"),
        ("receivers::otlp::protocols", "http: {enabled: 'true'}"), ("receivers::otlp::protocols", "http: {enabled: }"),
        ("receivers::otlp::protocols", "http: {enabled: 1}"), ("receivers::otlp::protocols", "http: {enabled: [a, {b: 1}]}"),
        ("receivers::otlp::protocols", "http: {enabled: '${env:BOOL}'}"), ("receivers::otlp::protocols", "http: ''"),
        ("receivers::otlp::protocols", "http: []"), ("receivers::otlp::protocols", "http: 5"),
        ("receivers::otlp::protocols", "http: {endpoint: '${env:UNSET}'}"), ("receivers::otlp::protocols", "http: '${env:UNSET}'"),
        ("receivers::otlp::protocols", "http: {endpoint: 5}"), ("receivers::otlp::protocols", "http: {endpoint: }"),
        ("receivers::otlp::protocols", "http: {endpoint: '${env:NUM}'}"), ("receivers::otlp::protocols", "http: {endpoint: '${env:OCT}'}"),
        ("receivers::otlp::protocols", "http: {endpoint: 'h:${env:NUM}'}"), ("receivers::otlp::protocols", "http: {endpoint: '${env:QUOTED}'}"),
        ("receivers::otlp::protocols", "http: {endpoint: '${env:FLOAT}'}"), ("receivers::otlp::protocols", "http: {endpoint: '${env:DATE}'}"),
        ("receivers::otlp::protocols", "http: {endpoint: '${env:MAP}'}"), ("receivers::otlp::protocols", "http: {endpoint: '${env:BAD}'}"),
        ("receivers::otlp::protocols", "http: {bogus: 1, traces_url_path: '/%zz'}"),
        ("receivers::otlp::protocols", "http: {traces_url_path: a/b, logs_url_path: 'http://h/x', metrics_url_path: }"),
        ("receivers::otlp::protocols", "http: {cors: {allowed_origins: 'a,b', max_age: 5}}"),
        ("receivers::otlp::protocols", "http: {cors: {allowed_origins: '', allowed_headers: 'x'}}"),
        ("receivers::otlp::protocols", "http: {cors: {allowed_origins: '${env:LIST}', allowed_headers: '${env:SET}'}}"),
        ("receivers::otlp::protocols", "http: {cors: {allowed_origins: [1, true, null]}}"),
        ("receivers::otlp::protocols", "http: {cors: {allowed_origins: ['${env:NUM}', '${env:UNSET}', '${env:SET}']}}"),
        ("receivers::otlp::protocols", "http: {response_headers: {a: b, c: 5}}"),
        ("receivers::otlp::protocols", "http: {response_headers: {b: x, a: y, 'k::j': z}}"),
        ("receivers::otlp::protocols", "http: {response_headers: [{name: a, value: b}, {name: a, value: c}]}"),
        ("receivers::otlp::protocols", "http: {response_headers: '${env:HEADERS}'}"),
        ("receivers::otlp::protocols", "http: {response_headers: }"), ("receivers::otlp::protocols", "http: {response_headers: {}}"),
        ("receivers::otlp::protocols", "http: {response_headers: x}"), ("receivers::otlp::protocols", "http: {response_headers: {a: {b: c}}}"),
        ("receivers::otlp::protocols", "http: {response_headers: {a: '${env:NUM}', b: '${env:OCT}'}}"),
        ("receivers::otlp::protocols", "http: {tls: }"), ("receivers::otlp::protocols", "http: {tls: {}}"),
        ("receivers::otlp::protocols", "http: {tls: {cert_file: a}}"), ("receivers::otlp::protocols", "http: {tls: {cert_file: a, key_file: b}}"),
        ("receivers::otlp::protocols", "http: {tls: {cert_file: a, key_file: b, ca_file: c}}"),
        ("receivers::otlp::protocols", "http: {tls: {cert_file: a, key_file: b, min_version: '9'}}"),
        ("receivers::otlp::protocols", "http: {tls: {cert_file: a, key_file: b, min_version: 1.3, max_version: 1.2}}"),
        ("receivers::otlp::protocols", "http: {tls: {cert_file: a, key_file: b, min_version: '1.3', max_version: '1.2'}}"),
        ("receivers::otlp::protocols", "http: {tls: {cert_pem: a, key_pem: b}}"),
        ("receivers::otlp::protocols", "http: {tls: {cert_file: a, cert_pem: x, key_file: b, key_pem: y}}"),
        ("receivers::otlp::protocols", "http: {tls: {cert_file: a, key_file: b, tpm: {enabled: true, auth: s3cret}}}"),
        ("receivers::otlp::protocols", "http: {auth: {authenticator: }}"), ("receivers::otlp::protocols", "http: {auth: {authenticator: '1x'}}"),
        ("receivers::otlp::protocols", "http: {auth: {authenticator: {a: b}}}"), ("receivers::otlp::protocols", "http: {auth: {authenticator: {}}}"),
        ("receivers::otlp::protocols", "http: {auth: {authenticator: [x]}}"), ("receivers::otlp::protocols", "http: {auth: {authenticator: 5}}"),
        ("receivers::otlp::protocols", "http: {middlewares: [{id: a}, {id: b/c}, {}]}"), ("receivers::otlp::protocols", "http: {middlewares: [a]}"),
        ("receivers::otlp::protocols", "http: {listener_middleware: {id: a}}"), ("receivers::otlp::protocols", "http: {compression_algorithms: []}"),
        ("receivers::otlp::protocols", "http: {compression_algorithms: ['', gzip]}"), ("receivers::otlp::protocols", "http: {read_timeout: 5}"),
        ("receivers::otlp::protocols", "http: {read_timeout: 5s, write_timeout: '-1s', idle_timeout: 1m}"),
        ("receivers::otlp::protocols", "http: {read_timeout: 5 parsecs}"), ("receivers::otlp::protocols", "http: {read_timeout: 'x'}"),
        ("receivers::otlp::protocols", "http: {read_timeout: ''}"), ("receivers::otlp::protocols", "http: {read_timeout: '5'}"),
        ("receivers::otlp::protocols", "http: {read_timeout: 1.5}"), ("receivers::otlp::protocols", "http: {read_timeout: 1.5h}"),
        ("receivers::otlp::protocols", "http: {read_timeout: 9223372036854775808ns}"), ("receivers::otlp::protocols", "http: {read_timeout: 1e3s}"),
        ("receivers::otlp::protocols", "http: {read_timeout: 1µs}"), ("receivers::otlp::protocols", "http: {read_timeout: }"),
        ("receivers::otlp::protocols", "http: {read_timeout: true}"), ("receivers::otlp::protocols", "http: {read_timeout: '${env:NUM}'}"),
        ("receivers::otlp::protocols", "http: {keepalive: {enabled: false}}"), ("receivers::otlp::protocols", "http: {keepalive: }"),
        ("receivers::otlp::protocols", "http: {dialer: {timeout: 5s}, transport: unix}"), ("receivers::otlp::protocols", "http: {transport: bogus}"),
        ("receivers::otlp::protocols", "http: {transport: ''}"), ("receivers::otlp::protocols", "http: {transport: }"),
        ("receivers::otlp::protocols", "http: {transport: npipe}"), ("receivers::otlp::protocols", "http: {transport: vsock}"),
        ("receivers::otlp::protocols", "http: {transport: 5}"), ("receivers::otlp::protocols", r"http: {transport: npipe, endpoint: '\\.\pipe\x'}"),
        ("receivers::otlp::protocols", "grpc: {max_recv_msg_size_mib: -1, read_buffer_size: -1, write_buffer_size: -5}"),
        ("receivers::otlp::protocols", "grpc: {max_recv_msg_size_mib: 8796093022208}"), ("receivers::otlp::protocols", "grpc: {max_concurrent_streams: -1}"),
        ("receivers::otlp::protocols", "grpc: {max_concurrent_streams: -1.5}"), ("receivers::otlp::protocols", "grpc: {max_concurrent_streams: 4294967297}"),
        ("receivers::otlp::protocols", "grpc: {max_concurrent_streams: '5'}"), ("receivers::otlp::protocols", "grpc: {max_concurrent_streams: 1e3}"),
        ("receivers::otlp::protocols", "grpc: {max_concurrent_streams: 1.9}"), ("receivers::otlp::protocols", "grpc: {max_concurrent_streams: '${env:NUM}'}"),
        ("receivers::otlp::protocols", "grpc: {max_concurrent_streams: 18446744073709551615}"), ("receivers::otlp::protocols", "grpc: {read_buffer_size: 18446744073709551615}"),
        ("receivers::otlp::protocols", "grpc: {keepalive: {server_parameters: {time: 1h}, enforcement_policy: {enabled: false}}}"),
        ("receivers::otlp::protocols", "grpc: {include_metadata: 'true'}"), ("receivers::otlp::protocols", "grpc: {include_metadata: 1}"),
        ("receivers::otlp::protocols", "grpc: {include_metadata: }"), ("receivers::otlp::protocols", "grpc: {include_metadata: '${env:BOOL}'}"),
        ("receivers::otlp::protocols", "grpc: {include_metadata: 2020-01-02}"), ("receivers::otlp::protocols", "grpc: 2020-01-02"),
        ("receivers::otlp::protocols", "grpc: {tls: 2020-01-02, auth: {authenticator: 2020-01-02}}"),
        ("processors", "batch: {timeout: 5s, send_batch_size: 10, send_batch_max_size: 5}"), ("processors", "batch: {metadata_keys: [A, a]}"),
        ("processors", "batch: {metadata_keys: [A, B, É, é]}"), ("processors", "batch: {timeout: -5s}"), ("processors", "memory_limiter:"),
        ("processors", "memory_limiter: {check_interval: 1s}"), ("processors", "memory_limiter: {check_interval: 1s, limit_mib: 10, spike_limit_mib: 10}"),
        ("processors", "memory_limiter: {check_interval: 1s, limit_percentage: 101}"), ("processors", "memory_limiter: {check_interval: 1s, limit_percentage: 50, spike_limit_percentage: 60}"),
        ("processors", "memory_limiter: {check_interval: 1s, limit_mib: 10, min_gc_interval_when_hard_limited: 1h}"),
        ("processors", "memory_limiter: {check_interval: 1s, limit_mib: 10, max_gc_interval_when_soft_limited: -1s}"),
        ("processors", "memory_limiter: {check_interval: 1s, limit_mib: 10, max_gc_interval_when_soft_limited: 11s}"),
        ("processors", "memory_limiter: {check_interval: 1s, limit_mib: 10, max_gc_interval_when_soft_limited: 1s}"),
        ("processors", "memory_limiter: {check_interval: 1s, limit_mib: 10, garbage_collector: {enabled: false}}"),
        ("processors", "queue_batch: {sizer: bytes}"), ("processors", "queue_batch: {sizer: bytes, batch: }"), ("processors", "queue_batch: {sizer: bytes, batch: {min_size: 5}}"),
        ("processors", "queue_batch: {sizer: items, batch: {min_size: 5}}"), ("processors", "queue_batch: {sizer: items, batch: {sizer: bytes, min_size: 5}}"),
        ("processors", "queue_batch: {sizer: requests, batch: {}}"), ("processors", "queue_batch: {batch: {enabled: false}, sizer: bytes}"),
        ("processors", "queue_batch: {sizer: bogus}"), ("processors", "queue_batch: {sizer: }"), ("processors", "queue_batch: {sizer: {a: 1}}"), ("processors", "queue_batch: {sizer: {}}"),
        ("processors", "queue_batch: {storage: file_storage/x, wait_for_result: true}"), ("processors", "queue_batch: {storage: }"), ("processors", "queue_batch: {storage: {}}"),
        ("processors", "queue_batch: {storage: {a: 1}}"), ("processors", "queue_batch: {storage: '${env:UNSET}'}"), ("processors", "queue_batch: {storage: 5}"),
        ("processors", "queue_batch: {queue_size: 0, num_consumers: 0, batch: {flush_timeout: 0, min_size: -1, max_size: -5, partition: {cache_size: 0, idle_timeout: 0, metadata_keys: [x, X]}}}"),
        ("processors", "queue_batch: {batch: {max_size: 5, min_size: 10}}"),
        ("exporters", "otlp_grpc:"), ("exporters", "otlp_grpc: {endpoint: ''}"), ("exporters", "otlp_grpc: {endpoint: 'http://'}"), ("exporters", "otlp_grpc: {endpoint: 'dns:///'}"),
        ("exporters", "otlp_grpc: {endpoint: 'dns:///h:x'}"), ("exporters", "otlp_grpc: {endpoint: 'dns://8.8.8.8/h:5'}"), ("exporters", "otlp_grpc: {endpoint: h}"),
        ("exporters", "otlp_grpc: {endpoint: 'h:p'}"), ("exporters", "otlp_grpc: {endpoint: 'a:b:c'}"), ("exporters", "otlp_grpc: {endpoint: '[::1]:80'}"),
        ("exporters", "otlp_grpc: {endpoint: '[::1]'}"), ("exporters", "otlp_grpc: {endpoint: '[::1'}"), ("exporters", "otlp_grpc: {endpoint: '[::1:5'}"), ("exporters", "otlp_grpc: {endpoint: '[::1]x:5'}"),
        ("exporters", "otlp_grpc: {endpoint: 'a[b:5'}"), ("exporters", "otlp_grpc: {endpoint: 'a]b:5'}"), ("exporters", "otlp_grpc: {endpoint: 'h:-5'}"), ("exporters", "otlp_grpc: {endpoint: 'h:+5'}"),
        ("exporters", "otlp_grpc: {endpoint: 'h:99999999999999999999'}"), ("exporters", "otlp_grpc: {endpoint: 'h:'}"), ("exporters", "otlp_grpc: {endpoint: 'unix://'}"), ("exporters", "otlp_grpc: {endpoint: 'unix:///x'}"),
        ("exporters", "otlp_grpc: {endpoint: 'h:5', balancer_name: bogus}"), ("exporters", "otlp_grpc: {endpoint: 'h:5', pick_first: {shuffle_address_list: true}}"),
        ("exporters", "otlp_grpc: {endpoint: 'h:5', balancer_name: pick_first, pick_first: {shuffle_address_list: true}}"), ("exporters", "otlp_grpc: {endpoint: 'h:5', balancer_name: ''}"),
        ("exporters", "otlp_grpc: {endpoint: 'h:5', compression: bogus}"), ("exporters", "otlp_grpc: {endpoint: 'h:5', compression: }"), ("exporters", "otlp_grpc: {endpoint: 'h:5', compression: none}"),
        ("exporters", "otlp_grpc: {endpoint: 'h:5', headers: {a: '${env:UNSET}', b: '${env:NUM}'}}"), ("exporters", "otlp_grpc: {endpoint: 'h:5', tls: '${env:TLS}'}"), ("exporters", "otlp_grpc: {endpoint: 'h:5', tls: '${env:UNSET}'}"),
        ("exporters", "otlp_grpc: {endpoint: 'h:5', tls: {ca_file: a, ca_pem: b}}"), ("exporters", "otlp_grpc: {endpoint: 'h:5', tls: {ca_pem: b, key_pem: s, cert_pem: c}}"),
        ("exporters", "otlp_grpc: {endpoint: 'h:5', retry_on_failure: {max_elapsed_time: 1s, initial_interval: -1, multiplier: -1, randomization_factor: 2}}"),
        ("exporters", "otlp_grpc: {endpoint: 'h:5', retry_on_failure: {enabled: false}}"), ("exporters", "otlp_grpc: {endpoint: 'h:5', retry_on_failure: }"), ("exporters", "otlp_grpc: {endpoint: 'h:5', retry_on_failure: '${env:UNSET}'}"),
        ("exporters", "otlp_grpc: {endpoint: 'h:5', sending_queue: {enabled: false}}"), ("exporters", "otlp_grpc: {endpoint: 'h:5', sending_queue: {enabled: false, bogus: 1}}"), ("exporters", "otlp_grpc: {endpoint: 'h:5', sending_queue: }"),
        ("exporters", "otlp_grpc: {endpoint: 'h:5', sending_queue: {batch: }}"), ("exporters", "otlp_grpc: {endpoint: 'h:5', sending_queue: {sizer: bytes, batch: {min_size: 1}}}"), ("exporters", "otlp_grpc: {endpoint: 'h:5', timeout: -1s}"),
        ("exporters", "otlp_grpc: {endpoint: 'h:5', auth: {authenticator: x}, keepalive: {time: 5s}, dialer_middleware: {id: q}, user_agent: 'me/1'}"),
        ("exporters", "{otlp: {endpoint: 'h:5'}, otlp_grpc: {endpoint: 'h:6'}}"), ("exporters", "otlp_http:"), ("exporters", "otlphttp: {endpoint: 'http://h', encoding: json}"), ("exporters", "otlp_http: {traces_endpoint: x}"),
        ("exporters", "otlp_http: {endpoint: h, encoding: bogus}"), ("exporters", "otlp_http: {endpoint: h, compression: gzip, compression_params: {level: 15}}"), ("exporters", "otlp_http: {endpoint: h, compression: zstd, compression_params: {level: 15}}"),
        ("exporters", "otlp_http: {endpoint: h, compression: snappy, compression_params: {level: 1}}"), ("exporters", "otlp_http: {endpoint: h, compression: none, compression_params: {level: 1}}"), ("exporters", "otlp_http: {endpoint: h, cookies: }"),
        ("exporters", "otlp_http: {endpoint: h, cookies: {}}"), ("exporters", "otlp_http: {endpoint: h, cookies: {enabled: true}}"), ("exporters", "otlp_http: {endpoint: h, response_body: {max_size: 5}, headers: [{name: a}]}"),
        ("exporters", "otlp_http: {endpoint: h, headers: [{name: a, value: '${env:UNSET}'}, {bogus: 1}]}"), ("exporters", "debug: {verbosity: none}"), ("exporters", "debug: {verbosity: Detailed}"), ("exporters", "debug: {verbosity: loud}"),
        ("exporters", "debug: {verbosity: 2}"), ("exporters", "debug: {verbosity: 7}"), ("exporters", "debug: {verbosity: '${env:UNSET}'}"), ("exporters", "debug: {output_paths: []}"), ("exporters", "debug: {output_paths: [], use_internal_logger: false}"),
        ("exporters", "debug: {output_paths: '', use_internal_logger: false}"), ("exporters", "debug: {output_paths: 'a,b', use_internal_logger: false}"), ("exporters", "debug: {output_paths: '${env:UNSET}'}"), ("exporters", "debug: {sending_queue: {queue_size: 5}}"),
        ("extensions", "zpages: {endpoint: ''}"), ("extensions", "zpages: {expvar: {enabled: true}}"), ("extensions", "zpages: {support_bundle: {archive_name: 'a b'}}"), ("extensions", "zpages: {support_bundle: {archive_name: a.b, gatherers: {pprof: {enabled: false}}}}"),
        ("extensions", "zpages: {support_bundle: }"), ("extensions", "zpages: {support_bundle: {enabled: false}}"), ("extensions", "memory_limiter: {check_interval: 1s, limit_percentage: 50}"), ("connectors", "forward:"), ("connectors", "{forward: , forward/x: {a: 1}}"), ("connectors", "bogus:"),
        ("service", "extensions: [zpages]"), ("service", "extensions: zpages"), ("service", "extensions: [{a: b}]"), ("service", "extensions: [{}]"), ("service", "extensions: [5]"), ("service", "extensions: ['']"), ("service", "extensions: [null]"), ("service", "extensions: '${env:UNSET}'"), ("service", "extensions: []"),
        ("service", "bogus: 1"), ("service", "pipelines:"), ("service", "pipelines: {}"), ("service", "pipelines: []"), ("service", "pipelines: x"), ("service", "pipelines: {spans: {receivers: [otlp]}}"), ("service", "pipelines: {profiles: {receivers: [otlp], exporters: [debug]}}"),
        ("service", "pipelines: {metrics: }"), ("service", "pipelines: {metrics: {}}"), ("service", "pipelines: {metrics: '${env:UNSET}'}"), ("service", "pipelines: {metrics: {receivers: [otlp]}}"), ("service", "pipelines: {metrics: {receivers: [x], exporters: [debug]}}"),
        ("service", "pipelines: {metrics: {receivers: [otlp], exporters: [x]}}"), ("service", "pipelines: {metrics: {receivers: [otlp], processors: [x], exporters: [debug]}}"), ("service", "pipelines: {metrics: {receivers: otlp, exporters: debug}}"), ("service", "pipelines: {metrics: {receivers: [otlp, otlp], exporters: [debug, debug]}}"),
        ("service", "pipelines: {'traces ': {receivers: [nop], exporters: [debug]}}"), ("service", "pipelines: {'metrics/ x ': {receivers: [otlp], exporters: [debug], bogus: 1}}"), ("service", "pipelines: {metrics/a: {receivers: [otlp], exporters: [debug]}, 'metrics/ a': {receivers: [otlp], exporters: [debug]}}"),
        ("service", "telemetry:"), ("service", "telemetry: {}"), ("service", "telemetry: x"), ("service", "telemetry: '${env:UNSET}'"), ("service", "telemetry: {bogus: 1}"),
    ]:
        yield case(*on_base(spot, value))

    for value in [
        "logs: {level: debug}", "logs: {level: DEBUG}", "logs: {level: bogus}", "logs: {level: 1}", "logs: {level: -1}", "logs: {level: 100}", "logs: {level: 200}", "logs: {level: }", "logs: {level: ''}", "logs: {level: warning}",
        "logs: {encoding: json, output_paths: [stdout, /tmp/x], error_output_paths: []}", "logs: {sampling: }", "logs: {sampling: {enabled: false}}", "logs: {sampling: {tick: 5s, initial: 1}}", "logs: {initial_fields: {a: 1, b: {c: '${env:NUM}'}, d: '${env:OCT}', e: null, f: 2020-01-02, g: [1, {h: '${env:SET}'}]}}",
        "logs: {initial_fields: }", "logs: {initial_fields: {}}", "logs: {initial_fields: {'a::b': 1}}", "logs: {bogus: 1}", "logs: {disable_zap_resource: true, development: true, disable_caller: true, disable_stacktrace: true}", "logs: {MigratedFromV02: true}", "logs: {'-': true}",
        "logs: {processors: [{batch: {exporter: {otlp: {endpoint: 'h:1', protocol: grpc}}}}]}", "logs: {processors: [{batch: {exporter: {otlp: {endpoint: 'h:1', protocol: grpc, headers: {b: x, a: y}}}}}]}", "logs: {processors: [{batch: {exporter: {otlp: {endpoint: 'h:1', protocol: grpc, headers: [{name: a, value: s}]}}}}]}",
        "logs: {processors: [{simple: {exporter: {console: {}}}}, {simple: {exporter: {otlp: {protocol: http/protobuf}}}}]}", "logs: {processors: [{batch: {exporter: {otlp: {protocol: grpc}}}}]}", "logs: {processors: [{batch: {exporter: {otlp: {endpoint: 'http://h:1', insecure: true, protocol: grpc, headers: {}}}}}]}",
        "logs: {processors: [{bogus: 1}]}", "logs: {processors: [{batch: {exporter: {bogus: 1}}}]}", "logs: {processors: [null]}", "logs: {processors: [5]}", "logs: {processors: {}}",
        "metrics: {level: none}", "metrics: {level: none, readers: []}", "metrics: {readers: []}", "metrics: {level: bogus}", "metrics: {level: detailed, views: []}", "metrics: {views: [{selector: {instrument_name: a}, stream: {aggregation: {drop: {}}}}]}",
        "metrics: {level: detailed, views: [{selector: {instrument_name: a, instrument_type: counter}, stream: {aggregation: {drop: {}, explicit_bucket_histogram: {boundaries: [1, 2.5], record_min_max: true}}, attribute_keys: {included: [a]}}}]}",
        "metrics: {address: ':8888'}", "metrics: {readers: [{pull: {exporter: {prometheus: {host: h, port: 1}}}}]}", "metrics: {readers: [{pull: {exporter: {prometheus: {host: h, port: 1, without_units: false}}}}]}", "metrics: {readers: [{pull: {exporter: {prometheus: }}}]}", "metrics: {readers: [{pull: {exporter: {prometheus: {}}}}]}",
        "metrics: {readers: [{periodic: {interval: 5, exporter: {otlp: {endpoint: h, protocol: grpc, insecure: true}}}}]}", "metrics: {readers: [{periodic: {exporter: {otlp: {endpoint: h, protocol: grpc, headers: {a: b}, temporality_preference: delta}}}}]}", "metrics: {readers: [{periodic: {exporter: {otlp: {endpoint: h, protocol: grpc, headers: [{name: a, value: b}], temporality_preference: delta, default_histogram_aggregation: x}}}}]}",
        "metrics: {readers: [{periodic: {interval: 5s, exporter: {console: }}}]}", "metrics: {readers: [{periodic: {exporter: {prometheus: {host: h}}}}]}", "metrics: {readers: [{bogus: 1}]}", "metrics: {readers: [{producers: [{opencensus: {}}, {x: 1}]}]}",
        "traces: {level: none}", "traces: {propagators: [tracecontext, b3]}", "traces: {propagators: 'a,b'}", "traces: {processors: [{batch: {schedule_delay: 5, exporter: {otlp: {endpoint: h, protocol: grpc, headers: {a: b}}}}}]}", "traces: {processors: [{batch: {exporter: {zipkin: {endpoint: h}}}}]}",
        "traces: {sampler: {parent_based: {root: {trace_id_ratio_based: {ratio: 0.5}}}}, limits: {attribute_count_limit: 5}}", "traces: {sampler: {always_on: {}, bogus: 1}}", "traces: {sampler: {always_on: }}", "traces: {sampler: {always_on: null, always_off: {a: 1}}}", "traces: {}", "traces:", "traces: '${env:UNSET}'",
        "resource: {a: b, c: null}", "resource: {a: 5}", "resource: {a: '${env:NUM}'}", "resource: {a: '${env:UNSET}'}", "resource: {attributes: [{name: a, value: b}]}", "resource: {attributes: [{name: a, value: 5}], x: y}", "resource: {attributes: [{name: a, value: b, type: string}]}", "resource: {attributes: [{name: a, value: b, type: {value: string}}]}",
        "resource: {attributes: [{name: a, value: b, type: {Value: string}}]}", "resource: {attributes: {a: b}}", "resource: {attributes_list: 'a=b'}", "resource: {schema_url: x}", "resource: {schema_url: }", "resource: {schema_url: '${env:UNSET}'}", "resource: {detectors: {attributes: {included: [a]}}}",
        "resource: {detection/development: {detectors: [{host: }, {process: {}}, {container: null, x: 1}]}}", "resource: {detection/development: {attributes: {included: ['*'], excluded: [a]}}}", "resource: x", "resource: {}", "resource:", "resource: {a: 2020-01-02}", "resource: {'a::b': c}", "resource: {a: [1]}",
    ]:
        yield case(*on_base("service::telemetry", value))

    # Connectors and graph shapes.
    def graph(connectors, pipelines, extra=""):
        return f"receivers: {{otlp: {{protocols: {{grpc: }}}}, nop: }}\nexporters: {{debug: , nop: }}\nprocessors: {{batch: , batch/2: , memory_limiter: {{check_interval: 1s, limit_mib: 100}}}}\nconnectors: {connectors}\nservice:\n  pipelines: {pipelines}\n{extra}"

    for connectors, pipelines in [
        ("{forward: }", "{traces: {receivers: [otlp], exporters: [forward]}, traces/2: {receivers: [forward], exporters: [debug]}}"),
        ("{forward: }", "{traces: {receivers: [otlp], exporters: [forward]}, metrics: {receivers: [forward], exporters: [debug]}}"),
        ("{forward: }", "{traces: {receivers: [otlp], exporters: [forward]}}"),
        ("{forward: }", "{traces: {receivers: [forward], exporters: [debug]}}"),
        ("{forward: }", "{traces: {receivers: [forward], exporters: [forward]}}"),
        ("{forward: }", "{traces: {receivers: [forward, otlp], processors: [batch, memory_limiter], exporters: [forward, debug]}}"),
        ("{forward: , forward/2: }", "{traces: {receivers: [forward], processors: [batch], exporters: [forward/2]}, traces/2: {receivers: [forward/2], processors: [batch/2], exporters: [forward]}}"),
        ("{forward: }", "{traces: {receivers: [otlp], processors: [batch, batch], exporters: [debug]}}"),
        ("{forward: }", "{traces: {receivers: [otlp], exporters: [forward]}, traces/2: {receivers: [forward], exporters: [debug]}, logs: {receivers: [otlp], exporters: [forward]}, logs/2: {receivers: [forward], exporters: [debug]}}"),
        ("{forward: }", "{traces: {receivers: [otlp], exporters: [forward]}, traces/1: {receivers: [otlp], exporters: [forward]}, traces/2: {receivers: [forward], exporters: [debug]}, logs: {receivers: [otlp], exporters: [forward]}}"),
        ("{nop: }", "{traces: {receivers: [otlp], exporters: [debug]}}"),
        ("{debug: }", "{traces: {receivers: [otlp], exporters: [debug]}}"),
    ]:
        yield case(graph(connectors, pipelines))
    yield case(graph("{forward: }", "{traces: {receivers: [otlp], exporters: [debug]}}").replace("debug: ,", "debug: , forward: ,"))
    yield case(graph("", "{traces: {receivers: [otlp], exporters: [debug]}}"))
    yield case(graph("{forward/nop: }", "{traces: {receivers: [otlp], exporters: [debug]}}"))
    yield case("receivers: {nop: }\nexporters: {nop: }\nservice: {pipelines: {traces: {receivers: [nop], exporters: [nop]}}}\n")
    yield case("receivers: {nop: }\n")
    yield case("exporters: {nop: }\n")
    yield case("processors: {batch: }\n")
    yield case("service: {pipelines: {traces: {receivers: [nop], exporters: [nop]}}}\n")

    # Expansion.
    for value in [
        "a", "${env:SET}", "${SET}", "${env:NUM}", "x${env:NUM}", "${env:NUM}${env:NUM}", "$${env:NUM}", "$$${env:NUM}", "$$$${env:NUM}", "$$", "$", "$x", "${", "}", "${}", "${:}", "${x}", "${1x}", "${env:1x}", "${env:a-b}",
        "${bogus:x}", "${e:x}", "${env:UNSET}", "x${env:UNSET}y", "${env:UNSET:-d}", "${env:UNSET:-}", "${env:UNSET:-5}", "${env:UNSET:-[a]}", "${UNSET:-${env:SET}}", "${env:${env:X}}", "${env:REF}", "x${env:REF}", "${env:DOLLAR}", "${env:SELF}", "${env:MULTI}", "x${env:MULTI}",
        "${yaml:5}", "${yaml:a}", "${yaml:[a, b]}", "${yaml:'5'}", "x${yaml:'5'}", "${yaml:}", "${file:/nope}", "${file:/dev/null}", "${file:}", "${http://}", "${env:BAD}", "${env:DATE}", "x${env:DATE}", "${env:BIG}", "${env:NULL}", "${env:QUOTED}", "x${env:QUOTED}", "${env:OCT}", "${env:FLOAT}",
        "${env:SET}}", "${${env:SET}}", "{${env:SET}}", "${env:SET", "$${", "a$$b", "$${env:SET}$$", "${env:SET:-x}", "${env:EMPTY:-x}", "${ENV:SET}", "${env :SET}", "${env: SET}", "${UNSET:- x }",
    ]:
        quoted = value.replace("'", "''")
        yield case(*on_base("exporters::otlp_grpc", f"{{endpoint: 'h:1', authority: '{quoted}'}}"))
        yield case(*on_base("service::telemetry::logs", f"initial_fields: {{k: '{quoted}'}}"))
        yield case(*on_base("exporters::otlp_grpc", f"{{endpoint: 'h:1', num: '{quoted}', timeout: '{quoted}', headers: {{a: '{quoted}'}}}}"))
    yield case(*on_base("receivers", "'${env:SET}': "))
    yield case("${env:MULTI}\n")
    yield case("'${env:MAP}'\n")

    # Merging several sources and --set.
    more = "exporters: {debug: {verbosity: detailed}, nop: }\nservice: {pipelines: {traces: {exporters: [nop]}, logs: {receivers: [otlp], exporters: [debug]}}}\n"
    yield case(BASE, more)
    yield case(more, BASE)
    yield case(BASE, "")
    yield case(BASE, "receivers:\n")
    yield case(BASE, "receivers: {}\n")
    yield case(BASE, "exporters: x\n")
    yield case(BASE, "exporters::debug::verbosity: detailed\n")
    yield case(BASE, "exporters: {'debug::verbosity': detailed}\n")
    yield case(BASE, more, extra=["--feature-gates", "confmap.enableMergeAppendOption"])
    yield case(BASE, "service: {extensions: [zpages]}\nextensions: {zpages: }\n", "service: {extensions: [zpages, zpages/2]}\nextensions: {zpages/2: }\n", extra=["--feature-gates=confmap.enableMergeAppendOption"])
    for sets in [["exporters.debug.verbosity=detailed"], ["exporters.debug.verbosity= detailed "], ["exporters.debug="], ["processors.batch.timeout=2s"], ["exporters.debug.output_paths=[a, b]", "exporters.debug.use_internal_logger=false"],
                 ["exporters.debug.sampling_initial=5", "exporters.debug.sampling_initial=6"], ["a=b"], ["=b"], ["exporters.debug.verbosity=${env:SET}"], ["exporters.otlp_grpc={endpoint: 'h:1'}"], ["exporters.debug: {verbosity: detailed}, x=1"],
                 ["service.pipelines.traces.receivers=[otlp]"], ["service.pipelines.traces/2.receivers=[otlp]"], ["service.telemetry.logs.initial_fields.a.b=1"], ["exporters.debug.bogus.x=y"], ["receivers.otlp.protocols.grpc.endpoint=a=b"]]:
        yield case(BASE, extra=[x for s in sets for x in ("--set", s)])

    # Feature gates that reach configuration.
    yield case("receivers: {nop: }\nexporters: {nop: }\n", extra=["--feature-gates", "service.AllowNoPipelines"])
    yield case("receivers: {nop: }\n", extra=["--feature-gates", "service.AllowNoPipelines"])
    yield case("processors: {batch: }\n", extra=["--feature-gates", "service.AllowNoPipelines"])
    yield case(*on_base("exporters::otlp_grpc", "endpoint: h:1"), extra=["--feature-gates", "pkg.exporterhelper.queueBatchEnabled"])
    yield case(*on_base("exporters::otlp_http", "endpoint: h"), extra=["--feature-gates", "pkg.exporterhelper.queueBatchEnabled"])
    yield case(*on_base("service", "pipelines: {profiles: {receivers: [otlp], exporters: [debug]}}"), extra=["--feature-gates", "service.profilesSupport"])
    yield case(*on_base("service", "pipelines: {profiles/x: {receivers: [otlp], processors: [batch], exporters: [debug]}}\nprocessors: {batch: }"), extra=["--feature-gates", "service.profilesSupport"])
    yield case(*on_base("receivers::otlp::protocols", "http: {transport: vsock}"), extra=["--feature-gates", "pkg.confignet.vsockTransportEnabled"])
    yield case(*on_base("receivers::otlp::protocols", "http: {transport: vsock, endpoint: '5:x'}"), extra=["--feature-gates", "pkg.confignet.vsockTransportEnabled"])
    yield case(*on_base("receivers::otlp::protocols", "http: {listener_middleware: {id: a}}"), extra=["--feature-gates", "pkg.configmiddleware.CustomTCPRouting"])
    yield case(*on_base("receivers::otlp::protocols", "http: {tls: {cert_file: a, key_file: b, ca_file: c}}"), extra=["--feature-gates", "-pkg.configtls.ValidateServerCAFile"])
