# Compatibility with the Go collector

The reference is `otelcorecol` v0.167.0, the core distribution of the OpenTelemetry Collector, built
from the sources of that release. Every claim here comes from running both programs on the same input
and comparing what comes out.

## What is there

| | |
|---|---|
| Receivers | `nop`, `otlp` (gRPC, HTTP with protobuf and JSON) |
| Processors | `batch`, `memory_limiter`, `queue_batch` |
| Exporters | `debug`, `nop`, `otlp_grpc` (`otlp`), `otlp_http` (`otlphttp`) |
| Connectors | `forward` |
| Extensions | `memory_limiter`, `zpages` |
| Signals | traces, metrics, logs, profiles |
| Configuration sources | `env:`, `file:`, `http:`, `https:`, `yaml:`, several `--config`, `--set`, `${...}` with defaults |
| Commands | running, `validate`, `print-config`, `components`, `featuregate`, `completion`, `help` |
| Own telemetry | logs, metrics (Prometheus, OTLP, console, views), traces, resource detection |
| Reloading | when a watched source changes, and on SIGHUP |

These are all components of the core distribution. Components of `opentelemetry-collector-contrib`
are not part of it, so a file that uses them fails here with the same "unknown type" error as in the
Go core distribution.

## Configuration

A setting counts as compatible when the file loads or fails like in Go, with the same message, *and*
the setting does what it does there. Every setting that has an effect in Go on macOS has it here. Four have none
in Go either: `metrics::readers::*::producers`, `default_histogram_aggregation`, `traces::limits`, and
`dialer::timeout` of a receiver, which only listens.

Some do the same with other means:

| Setting | Here |
|---|---|
| `compression_params::level` | gzip and zlib have Go's levels, -2 (Huffman codes alone) included, zstd Go's four. Output of the same level is at most 10% larger than Go's, and for zstd smaller. |
| `read_buffer_size`, `write_buffer_size` | The most that one read or write of a socket moves, as in Go. Go sends HTTP bodies in pieces of 32 KiB whatever is set; the port keeps to the setting. |
| `service::telemetry::logs::disable_stacktrace` | The stack of an entry shows the port's own functions, with addresses in place of source lines. They have names when the program was built with `--symbols`. Linux builds leave the stack out. |
| `zpages::support_bundle::gatherers::pprof` | Both files are there and open in `go tool pprof`. `heap` counts what is in use by allocator zone, not by caller. `goroutine` has the stacks of the threads; Linux builds leave it out. |
| `tls::tpm` | An error, as in Go on macOS. Go supports it on Linux and Windows, the port nowhere. |

All feature gates of the command line are accepted. Two alpha gates, both off by default, switch
nothing here, and the log says so when one is on: `service.partialReload` and
`telemetry.newPipelineTelemetry`. `pdata.useProtoPooling` is about memory management in Go.

## Known differences

What Go does wrong:

- Where Go panics on a configuration, the port reports an error or accepts the file. An example is the
  `debug` exporter with an output path that cannot be opened.
- An extension whose server cannot take connections (`transport: unixgram`) makes Go hang at its start now and
  then. The port logs the error and ends, as Go does the other times.

Logs:

- Lines that grpc-go writes through the collector's log are missing.
- When a TLS handshake breaks off halfway or the client sends damaged records, the entry "TLS handshake
  error" can give another reason than in Go. For the usual ones (no certificate, expired, unknown
  authority, old version, plain HTTP, closed connection) it is the same.
- `Starting zPages extension` shows the endpoint, not the whole configuration.
- An entry about a view that cannot work may come before the entry `Memory limiter configured`.
- Logs pushed over OTLP carry a short `code.file.path` and no `code.function.name`. They name the type of an
  error, `exception.type`, only when it has a gRPC status.

Metrics about the collector:

- `otelcol_process_runtime_total_alloc_bytes` is missing.
- Pushed metrics carry no exemplars. Go adds them when it samples traces of its own.
- The Prometheus endpoint has the text formats, not the protobuf one.
- CORS preflights and calls of gRPC methods that do not exist are not counted in `http.server.*` and
  `rpc.server.*`, and get no span.

Traces about the collector:

- `telemetry.sdk.language` is `blood`, `telemetry.sdk.version` the collector's version.
- The environment variables of the Go SDK, such as `OTEL_BSP_SCHEDULE_DELAY` or
  `OTEL_EXPORTER_OTLP_HEADERS`, are not read. The settings in the file are.

Memory limiter:

- It measures what the allocator holds, or the resident size on Linux. A forced collection asks the
  allocator to return free pages; Linux builds do nothing there. The numbers in its log lines differ from Go's.

Other:

- Text that is not UTF-8 is shown with U+FFFD by the `debug` exporter.
- Changing a file reloads all pipelines, as in Go unless `service.partialReload` is on.
- When an HTTP client goes away while its request waits for room in a queue, the request still waits.
- The hidden `__complete` command behind shell completion is missing; the scripts print the same.
- Compressed output has other bytes, and so another size. It decodes to the same.
- Protobuf that passes through keeps the bytes it came with. Go writes it anew, in its own field order and with empty
  ids spelled out. Both decode to the same.

The packages list their own differences: [wire](../pkgs/wire/README.md), [otlp](../pkgs/otlp/README.md),
[yamlv4](../pkgs/yamlv4/README.md).

## Linux

The results in the table below are from macOS on arm64. The same comparisons ran on Linux on arm64, except
`buffers.py` and the three that check a package. These things differ there and not on macOS:

- Log entries have no stack, and a support bundle has no `goroutine` profile.
- The memory limiter's forced collection does nothing.
- An error for an unknown host does not name the DNS server. Go says `lookup x on 10.0.0.2:53: no such host`,
  the port says `lookup x: no such host`.
- A host name that is only a number, such as `3`, is an address for musl and an unknown host for Go.
- `transport: vsock` is refused, and `transport: unix` without an endpoint is an error. Go listens on both.
- An error of a transport that cannot take connections says `accept`, where Go says `accept4`.
- The metrics and spans about requests can show one byte more for an error answered in JSON. Go's library puts a
  space into it or not, by a checksum of the program, and the port always does.

193 of the 1,561 files in `failures.py` show one of these, `tls::tpm`, or a random port number.

## Not verified

- AWS Lambda itself, see [how the extension was checked](lambda.md#how-this-was-checked).
- Linux programs that link with glibc. All Linux builds were static, with musl.
- The `aws.eks` resource detector inside a cluster, and the `azure.vm` one on a real machine. The others
  ran against a stand-in for the metadata services.

## Checks

Each check runs both programs and compares everything they do. `conformance/check.sh` runs the first ten
and the tests of the [extension for AWS Lambda](lambda.md).

| Check | What is compared | Cases | Differences |
|---|---|---:|---:|
| `config/run.py`, JSON output | `validate` and `print-config`: exit code, output, error text. Every YAML file of the Go repository, hand-written cases for every setting, random files made from the schema | 9,942 | 0 |
| `config/run.py`, YAML output | the same, with `print-config` writing YAML | 9,942 | 0 |
| `config/cli.py` | command lines: help, errors, completion scripts, feature gates | 60 | 0 |
| `runtime/failures.py` | files that are valid but may not start, among them every `transport` and every kind of endpoint with every form of address: the whole log, the error, the exit code | 1,561 | 0 |
| `runtime/detectors.py` | resource detection against a stand-in for the cloud metadata services | 40 | 0 |
| `runtime/scenarios.py` | a running collector: answers, exported requests, metrics, spans, zPages and the log, while settings do their work | 123 | 0 |
| `runtime/levels.py` | what exporters send for every `compression` and level: that it decodes, its size, which levels differ | 84 | 0 |
| `runtime/buffers.py` | how much each read and write of a socket asks for with the buffer settings (macOS only) | 24 | 0 |
| `runtime/unread.py` | large request bodies in every coding, damaged, cut or too long at different places: the answer, and whether the connection stays open | 1,864 | 0 |
| `runtime/run.py` | random OTLP requests over gRPC and HTTP, damaged and compressed ones among them: answers, headers, `debug` output, counters | 20,000 | 0 |
| `yaml/run.sh` | the YAML package against `go.yaml.in/yaml/v4` | 47,860 | 0 |
| `otlp/run.sh` | the OTLP package against `pdata` | 338,332 | 0 |
| `net/run.sh` | the transport package against grpc-go, `net/http` and the collector's own server and client code | 1,949 | 3 |

The random checks ran with several other seeds during development and found nothing more at the end. Two of the
1,561 files crash Go; the port reports an error for them, and they are not counted as differences. In six of the YAML
cases Go's own result varies. The three transport cases are the wording for an untrusted certificate, for which Go
asks macOS and the port asks OpenSSL (two), and a burst of first requests to an HTTP/2 server, for which Go opens
several connections and the port one.
