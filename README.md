# OpenTelemetry Collector in Blood

A port of the [OpenTelemetry Collector](https://github.com/open-telemetry/opentelemetry-collector)
v0.167.0, core distribution, to [Blood](https://blood-lang.org). It reads the same YAML files, has the
same command line, writes the same logs, and takes in and sends out the same data as `otelcorecol`.

All components of the core distribution are here: the `otlp` and `nop` receivers, the `batch`,
`memory_limiter` and `queue_batch` processors, the `otlp_grpc`, `otlp_http`, `debug` and `nop`
exporters, the `forward` connector, and the `memory_limiter` and `zpages` extensions. Components from
`opentelemetry-collector-contrib` are not.

- [What is compatible, what differs, and how it was checked](docs/compatibility.md)
- [Benchmark against the Go collector](docs/benchmark.md)
- [Run it as a sidecar in AWS Lambda](docs/lambda.md)

## Against the Go collector

The same files and the same load on an Apple M5 Max, in turn. The [benchmark](docs/benchmark.md) has all runs, how
they were made, and what else the machine was doing.

| | Go | Blood |
|---|---:|---:|
| gRPC in, batch, gRPC out: CPU per request of 100 spans | 334 µs | 116 µs |
| the same: spans per second | 2.28 M | 4.20 M |
| the same: memory | 574 MiB | 68 MiB |
| JSON in, batch, gRPC out: CPU per request, the smallest gain | 676 µs | 437 µs |
| Typical file at 100,000 spans per second: CPU | 45% of a core | 15% of a core |
| the same: memory | 99 MiB | 33 MiB |
| Start until the port is open | 14.2 ms | 5.5 ms |

With gzip on both sides at full load, the p99 latency is higher than Go's: 46 ms against 41 ms.

## Status

Blood is a young language, and this uses its version 0.0.25. Everything was built, compared and measured
on macOS on arm64. On Linux the layers for AWS Lambda are tested on arm64 and x86_64, and the command line
program was compared with Go on arm64; [these things differ there](docs/compatibility.md#linux). Nothing has
run in AWS yet. Do not put this in production.

## Build and run

Needs Blood 0.0.25 and OpenSSL (`brew install openssl`), which does the TLS.

```sh
blood build otelcol.main --symbols -o otelcol
./otelcol --config config.yaml
```

```yaml
receivers:
  otlp:
    protocols:
      grpc: {endpoint: 127.0.0.1:4317}
      http: {endpoint: 127.0.0.1:4318}
processors:
  batch:
exporters:
  otlp_grpc: {endpoint: 127.0.0.1:14317, tls: {insecure: true}}
service:
  pipelines:
    traces: {receivers: [otlp], processors: [batch], exporters: [otlp_grpc]}
```

`--symbols` names the functions in the stack traces of the log; without it they are addresses.

`otelcol validate`, `print-config`, `components`, `featuregate` and `completion` work as in Go.

For AWS Lambda, `tools/lambda.sh` builds the collector as an extension and packs a layer for each
architecture. [docs/lambda.md](docs/lambda.md) says how to use them.

## Layout

| | |
|---|---|
| `app/conf` | Reads configuration: sources, merging, `${...}`, decoding, defaults, validation, `print-config` |
| `app/graph` | Pipelines and the order in which components start and stop |
| `app/run` | Receivers, processors, exporters, extensions and the collector's telemetry about itself |
| `app/cli`, `app/main.blood` | The command line |
| `app/lambda` | The extension for AWS Lambda, a second program |
| `pkgs/yamlv4` | YAML, as `go.yaml.in/yaml/v4` reads and writes it |
| `pkgs/otlp` | OTLP: protobuf, JSON, splitting and merging, the text of the `debug` exporter |
| `pkgs/wire` | HTTP/1.1, HTTP/2, gRPC and TLS, servers and clients |
| `pkgs/zstdlevel` | The higher zstd levels; its entropy coder comes from Blood's standard library |
| `conformance` | Programs that run the port and the Go original side by side and compare them |
| `bench` | The benchmark |
| `tools` | Generators for the tables taken from the Go sources, and scripts |

The configuration schema is data (`app/schema.txt`, taken from the Go types by `tools/schemagen`), and
one engine decodes, validates and prints all of it. Telemetry stays in its protobuf form on the way
through. Counting, splitting and merging work on those bytes, and only the `debug` exporter and JSON
need more.

## Check and measure

```sh
tools/reference.sh        # builds the Go collector v0.167.0 and the load tool
conformance/check.sh      # compares the two
python3 -I bench/bench.py --go .work/otelcorecol --blood .work/otelcol --tool .work/otlpload
```

## License

Apache License 2.0, as the original: names, messages, tables and behavior come from it. See
[LICENSE](LICENSE).
