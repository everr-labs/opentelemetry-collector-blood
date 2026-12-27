#!/usr/bin/env python3
"""Writes the benchmark document from what bench.py measured: python3 -I report.py results.json > ../docs/benchmark.md"""
import json
import sys

d = json.load(open(sys.argv[1]))
ABOUT = {
    "receive_grpc": "`otlp` gRPC receiver, `nop` exporter. The cost of taking data in.",
    "receive_http": "The same over HTTP/1.1 with protobuf bodies.",
    "receive_json": "The same with JSON bodies.",
    "grpc_grpc": "gRPC in, a sending queue that batches 8,192 spans, gRPC out, nothing compressed.",
    "http_http": "The same with HTTP/1.1 and protobuf on both sides.",
    "json_grpc": "JSON in, the same queue, gRPC out.",
    "gzip_gzip": "gRPC in and out, gzip on both sides, the same queue.",
    "classic": "`memory_limiter` and `batch` processors, gzip out by default, own metrics on, as in many files in use. The queue holds 50 batches and blocks when full, so the slower gzip side sets the pace and nothing is refused.",
    "debug": "The `debug` exporter at `verbosity: detailed`, which formats every span as text.",
}


def big(n):
    return f"{n / 1e6:.2f} M" if n >= 1e6 else f"{n / 1e3:.0f} k"


def times(a, b):
    return f"{a / b:.1f}×"


def table(head, rows):
    print("| " + " | ".join(head) + " |")
    print("|---" + "|---:" * (len(head) - 1) + "|")
    for r in rows:
        print("| " + " | ".join(r) + " |")
    print()


full = {k: v for k, v in d["runs"].items() if k != "steady"}
mid = lambda run, who: run["median"][who]
print(f"""# Benchmark against the Go collector

`otelcorecol` v0.167.0 and this port, with the same files, the same load and the same machine:
{d['machine']}. Go collector built with {d.get('go_version', 'go')} (`go build -trimpath -ldflags="-s -w"`, so without debug symbols), the port with Blood
{d.get('blood_version', '0.0.25')} (`blood build --symbols`, otherwise the default options). Measured on {d.get('date', '')}.

Every number is the median of {d['repeat']} runs of {d['seconds']} seconds after a second of warm-up. The two took turns, one
collector at a time. {d['calls']} callers each send a request with 100 spans (40 kB of protobuf, 82 kB of JSON), wait for the
answer and send the next. Where there is an exporter, a sink counts what arrives, and a run counts only when every
accepted span arrived exactly once.

The load generator and the sink run on the same machine and take their share of its cores. Throughput is therefore
what the machine manages for all three together. CPU time per request is the collector's own, and the better
number to compare. Both ran with their default settings: no `GOGC`, `GOMEMLIMIT` or `GOMAXPROCS` for Go. Their gzip
works about equally hard: it makes batches of 8,000 spans 5.7 times smaller in Go and 5.6 times in the port.

{d['note'] + chr(10) if d.get('note') else ''}
## CPU time
""")
table(["Microseconds of CPU per request of 100 spans", "Go", "Blood", "Go / Blood"],
      [[r["title"], f"{mid(r, 'go')['cpu_us_per_request']:.0f}", f"{mid(r, 'blood')['cpu_us_per_request']:.0f}", times(mid(r, "go")["cpu_us_per_request"], mid(r, "blood")["cpu_us_per_request"])] for r in full.values()])
print("## Throughput\n")
table(["Spans per second", "Go", "Blood", "Blood / Go"],
      [[r["title"], big(mid(r, "go")["spans_per_s"]), big(mid(r, "blood")["spans_per_s"]), times(mid(r, "blood")["spans_per_s"], mid(r, "go")["spans_per_s"])] for r in full.values()])
print("## Latency at full load\n")
table(["Milliseconds until the answer", "Go p50", "Blood p50", "Go p99", "Blood p99"],
      [[r["title"], *(f"{mid(r, who)[p]:.2f}" for p in ("p50_ms", "p99_ms") for who in ("go", "blood"))] for r in full.values()])
behind = [f"{name} of \"{r['title']}\" ({mid(r, 'blood')[p]:.2f} against {mid(r, 'go')[p]:.2f} ms)" for r in full.values() for p, name in (("p50_ms", "p50"), ("p99_ms", "p99")) if mid(r, "blood")[p] >= mid(r, "go")[p]]
if behind:
    print("Go is ahead or level here: " + "; ".join(behind) + ".\n")
print("## Memory at full load\n")
table(["Resident MiB, middle of the run and peak", "Go", "Blood", "Go peak", "Blood peak"],
      [[r["title"], *(f"{mid(r, who)[p]:.0f}" for p in ("rss_mib", "peak_rss_mib") for who in ("go", "blood"))] for r in full.values()])
if "steady" in d["runs"]:
    r = d["runs"]["steady"]
    g, b = mid(r, "go"), mid(r, "blood")
    print("## At a steady rate\n\nFew collectors run flat out. This is the typical file with 1,000 requests, or 100,000 spans, per second.\n")
    table(["", "Go", "Blood"], [
        ["CPU, percent of a core", f"{g['cores'] * 100:.0f}", f"{b['cores'] * 100:.0f}"], ["Resident memory, MiB", f"{g['rss_mib']:.0f}", f"{b['rss_mib']:.0f}"],
        ["Peak memory, MiB", f"{g['peak_rss_mib']:.0f}", f"{b['peak_rss_mib']:.0f}"], ["Latency p50, ms", f"{g['p50_ms']:.2f}", f"{b['p50_ms']:.2f}"], ["Latency p99, ms", f"{g['p99_ms']:.2f}", f"{b['p99_ms']:.2f}"]])
if d.get("small"):
    g, b = d["small"]["go"], d["small"]["blood"]
    print("## Without load\n")
    table(["The typical file", "Go", "Blood"], [
        ["Start until the port is open, ms", f"{g['ready_ms']:.1f}", f"{b['ready_ms']:.1f}"], ["`validate`, ms", f"{g['validate_ms']:.1f}", f"{b['validate_ms']:.1f}"],
        ["Idle memory, MiB", f"{g['idle_rss_mib']:.1f}", f"{b['idle_rss_mib']:.1f}"], ["Binary, MiB", f"{g['binary_mib']:.1f}", f"{b['binary_mib']:.1f}"]])
    print("The port's binary needs the OpenSSL libraries, another 5.7 MiB. Go's has its TLS inside.\n")
print("## The runs\n")
for k, r in d["runs"].items():
    if k in ABOUT:
        print(f"- **{r['title']}**: {ABOUT[k]}")
worst = max(((v[1] - v[0]) / mid(r, who)["cpu_us_per_request"], r["title"], who) for r in full.values() for who, v in ((w, r["range"][w]["cpu_us_per_request"]) for w in ("go", "blood")))
print(f"""
Between the repeats of a run, CPU time per request varied by at most {worst[0] * 100:.0f}% ({worst[1]}, {'Go' if worst[2] == 'go' else 'Blood'}).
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
```""")
