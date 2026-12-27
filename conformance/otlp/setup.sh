#!/bin/sh
# Writes $WORK/oracle.mod, the oracle's module file with every collector module replaced by the clone
# at $UPSTREAM, so that no local path ends up in the source tree. Also copies the
# batch processor's unexported split functions into the oracle and the unexported functions around
# HTTP error responses into the receiver bridge.
set -eu
here=$(cd "$(dirname "$0")" && pwd)
up=${UPSTREAM:?set UPSTREAM to the opentelemetry-collector checkout}
work=${WORK:-$here/../../.work/otlp}
mkdir -p "$work"
work=$(cd "$work" && pwd)
mod=$work/oracle.mod
{
  printf 'module otlporacle\n\ngo 1.26.0\n\nreplace (\n'
  find "$up" -name go.mod -not -path '*/testdata/*/*' | sort | while read -r f; do
    printf '\t%s => %s\n' "$(sed -n 's/^module //p' "$f")" "$(dirname "$f")"
  done
  printf '\tgo.opentelemetry.io/collector/exporter/exporterhelper/zbridge => ../bridge/queue\n'
  printf '\tgo.opentelemetry.io/collector/exporter/debugexporter/zbridge => ../bridge/debug\n'
  printf '\tgo.opentelemetry.io/collector/pdata/zbridge => ../bridge/pdata\n'
  printf '\tgo.opentelemetry.io/collector/receiver/otlpreceiver/zbridge => ../bridge/receiver\n)\n'
} > "$mod"
for s in traces metrics logs; do
  { printf '// Copied from processor/batchprocessor/split%s.go by setup.sh, because the package does not export it.\n\n' "$s"
    sed 's/^package batchprocessor.*/package main/' "$up/processor/batchprocessor/split$s.go"; } > "$here/oracle/zz_split$s.go"
done
note='// Copied by setup.sh, because the package does not export it.'
out=$here/bridge/receiver
{ echo "$note"; echo
  sed -e 's/^package otlpreceiver.*/package bridge/' "$up/receiver/otlpreceiver/encoder.go"
  sed -n '/^const (/,/^)/p;/^const fallback/p;/^var fallbackMsg/p' "$up/receiver/otlpreceiver/otlphttp.go"; } > "$out/zz_encoder.go"
{ echo "$note"; printf '\npackage bridge\n\nimport (\n'
  printf '\t"net/http"\n\t"strconv"\n\t"time"\n\n'
  printf '\tgrpcstatus "google.golang.org/grpc/status"\n\t"google.golang.org/genproto/googleapis/rpc/status"\n'
  printf '\t"google.golang.org/protobuf/encoding/prototext"\n\t"google.golang.org/protobuf/types/known/anypb"\n\n'
  printf '\t"go.opentelemetry.io/collector/internal/statusutil"\n\t"go.opentelemetry.io/collector/receiver/otlpreceiver/internal/errors"\n)\n\n'
  for f in writeError writeStatusResponse writeResponse; do
    sed -n "/^func $f(/,/^}/p" "$up/receiver/otlpreceiver/otlphttp.go" | sed 's/status\.FromError/grpcstatus.FromError/;s/\*status\.Status/*grpcstatus.Status/'
  done
  # The details are kept apart, because an empty one is hard to tell from protobuf-go's random spaces.
  sed -n '/^func formatStatusDetails(/,/^}/p' "$up/exporter/otlphttpexporter/otlp.go" |
    sed 's/) string {/) []string {/;s/return .*strings.Join.*/return formatted/'; } > "$out/zz_reply.go"
gofmt -w "$out"
cd "$here/oracle"
GOFLAGS=-mod=mod GOPROXY=${GOPROXY:-off} go mod tidy -modfile="$mod"
