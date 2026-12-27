# Benchmark against the Go collector

`otelcorecol` v0.167.0 and this port, with the same files, the same load and the same machine:
Apple M5 Max, 18 cores, Darwin 25.6.0. Go collector built with go1.26.2 (`go build -trimpath -ldflags="-s -w"`, so without debug symbols), the port with Blood
0.0.25 (`blood build --symbols`, otherwise the default options). Measured on 2026-12-27.

Every number is the median of 5 runs of 8 seconds after a second of warm-up. The two took turns, one
collector at a time. 64 callers each send a request with 100 spans (40 kB of protobuf, 82 kB of JSON), wait for the
answer and send the next. Where there is an exporter, a sink counts what arrives, and a run counts only when every
accepted span arrived exactly once.

The load generator and the sink run on the same machine and take their share of its cores. Throughput is therefore
what the machine manages for all three together. CPU time per request is the collector's own, and the better
number to compare. Both ran with their default settings: no `GOGC`, `GOMEMLIMIT` or `GOMAXPROCS` for Go. Their gzip
works about equally hard: it makes batches of 8,000 spans 5.7 times smaller in Go and 5.6 times in the port.

The machine was not idle during this run: another program trained a model on the GPU, and a system service of macOS
took up to one more core. Both collectors ran in turn under these conditions. On the same day with the machine idle,
the same Go collector and an earlier build of the port both handled 14% to 65% more spans per second at full load, and
the port used 1.5 to 9.4 times less CPU time per request. Here it is 1.5 to 9.2 times.

## CPU time

| Microseconds of CPU per request of 100 spans | Go | Blood | Go / Blood |
|---|---:|---:|---:|
| Receive gRPC, discard | 273 | 37 | 7.4× |
| Receive HTTP/protobuf, discard | 675 | 73 | 9.2× |
| Receive HTTP/JSON, discard | 891 | 383 | 2.3× |
| gRPC in, batch, gRPC out | 334 | 116 | 2.9× |
| HTTP in, batch, HTTP out | 456 | 133 | 3.4× |
| JSON in, batch, gRPC out | 676 | 437 | 1.5× |
| gRPC gzip in, batch, gRPC gzip out | 931 | 325 | 2.9× |
| Typical file: memory_limiter, batch, gzip out, metrics on | 740 | 284 | 2.6× |
| gRPC in, detailed debug text | 1310 | 326 | 4.0× |

## Throughput

| Spans per second | Go | Blood | Blood / Go |
|---|---:|---:|---:|
| Receive gRPC, discard | 2.74 M | 9.17 M | 3.3× |
| Receive HTTP/protobuf, discard | 1.08 M | 3.60 M | 3.3× |
| Receive HTTP/JSON, discard | 938 k | 2.07 M | 2.2× |
| gRPC in, batch, gRPC out | 2.28 M | 4.20 M | 1.8× |
| HTTP in, batch, HTTP out | 1.64 M | 2.94 M | 1.8× |
| JSON in, batch, gRPC out | 1.11 M | 1.62 M | 1.5× |
| gRPC gzip in, batch, gRPC gzip out | 636 k | 1.01 M | 1.6× |
| Typical file: memory_limiter, batch, gzip out, metrics on | 1.10 M | 1.97 M | 1.8× |
| gRPC in, detailed debug text | 662 k | 1.26 M | 1.9× |

## Latency at full load

| Milliseconds until the answer | Go p50 | Blood p50 | Go p99 | Blood p99 |
|---|---:|---:|---:|---:|
| Receive gRPC, discard | 1.34 | 0.68 | 15.69 | 1.60 |
| Receive HTTP/protobuf, discard | 4.91 | 1.59 | 20.53 | 5.03 |
| Receive HTTP/JSON, discard | 5.67 | 2.32 | 23.24 | 12.58 |
| gRPC in, batch, gRPC out | 2.02 | 1.49 | 12.28 | 2.54 |
| HTTP in, batch, HTTP out | 2.86 | 1.95 | 16.84 | 5.61 |
| JSON in, batch, gRPC out | 4.14 | 3.24 | 23.98 | 11.61 |
| gRPC gzip in, batch, gRPC gzip out | 8.16 | 4.56 | 41.43 | 45.57 |
| Typical file: memory_limiter, batch, gzip out, metrics on | 4.26 | 1.01 | 24.97 | 17.61 |
| gRPC in, detailed debug text | 9.51 | 5.04 | 17.00 | 6.66 |

Go is ahead or level here: p99 of "gRPC gzip in, batch, gRPC gzip out" (45.57 against 41.43 ms).

## Memory at full load

| Resident MiB, middle of the run and peak | Go | Blood | Go peak | Blood peak |
|---|---:|---:|---:|---:|
| Receive gRPC, discard | 147 | 20 | 155 | 20 |
| Receive HTTP/protobuf, discard | 64 | 20 | 66 | 20 |
| Receive HTTP/JSON, discard | 77 | 24 | 80 | 24 |
| gRPC in, batch, gRPC out | 574 | 68 | 721 | 68 |
| HTTP in, batch, HTTP out | 260 | 58 | 274 | 60 |
| JSON in, batch, gRPC out | 336 | 109 | 381 | 179 |
| gRPC gzip in, batch, gRPC gzip out | 771 | 228 | 791 | 238 |
| Typical file: memory_limiter, batch, gzip out, metrics on | 1555 | 360 | 1619 | 362 |
| gRPC in, detailed debug text | 160 | 30 | 174 | 33 |

## At a steady rate

Few collectors run flat out. This is the typical file with 1,000 requests, or 100,000 spans, per second.

|  | Go | Blood |
|---|---:|---:|
| CPU, percent of a core | 45 | 15 |
| Resident memory, MiB | 99 | 33 |
| Peak memory, MiB | 100 | 33 |
| Latency p50, ms | 0.34 | 0.29 |
| Latency p99, ms | 0.53 | 0.36 |

## Without load

| The typical file | Go | Blood |
|---|---:|---:|
| Start until the port is open, ms | 14.2 | 5.5 |
| `validate`, ms | 11.1 | 4.2 |
| Idle memory, MiB | 34.6 | 14.7 |
| Binary, MiB | 37.3 | 5.5 |

The port's binary needs the OpenSSL libraries, another 5.7 MiB. Go's has its TLS inside.

## The runs

- **Receive gRPC, discard**: `otlp` gRPC receiver, `nop` exporter. The cost of taking data in.
- **Receive HTTP/protobuf, discard**: The same over HTTP/1.1 with protobuf bodies.
- **Receive HTTP/JSON, discard**: The same with JSON bodies.
- **gRPC in, batch, gRPC out**: gRPC in, a sending queue that batches 8,192 spans, gRPC out, nothing compressed.
- **HTTP in, batch, HTTP out**: The same with HTTP/1.1 and protobuf on both sides.
- **JSON in, batch, gRPC out**: JSON in, the same queue, gRPC out.
- **gRPC gzip in, batch, gRPC gzip out**: gRPC in and out, gzip on both sides, the same queue.
- **Typical file: memory_limiter, batch, gzip out, metrics on**: `memory_limiter` and `batch` processors, gzip out by default, own metrics on, as in many files in use. The queue holds 50 batches and blocks when full, so the slower gzip side sets the pace and nothing is refused.
- **gRPC in, detailed debug text**: The `debug` exporter at `verbosity: detailed`, which formats every span as text.

Between the repeats of a run, CPU time per request varied by at most 45% (Receive gRPC, discard, Blood).
All medians and ranges are in [bench/results.json](../bench/results.json).

## Where the difference comes from

These are the design differences between the two. How much each contributes was not measured.

- Spans stay the protobuf bytes they came as. Counting, splitting and merging work on those bytes, where Go
  decodes every span into objects and encodes them again for the exporter. JSON has to be parsed by both, and
  gains the least.
- There is no garbage collector.
- A fixed set of threads runs the connections; there is no goroutine per stream.

What this does not show: processors that change spans, which the core distribution does not have and which would
have to look inside too; machines with few cores; and Linux.

## Run it again

```sh
tools/reference.sh
blood build otelcol.main --symbols -o .work/otelcol
python3 -I bench/bench.py --go .work/otelcorecol --blood .work/otelcol --tool .work/otlpload --out bench/results.json
python3 -I bench/report.py bench/results.json > docs/benchmark.md
```
