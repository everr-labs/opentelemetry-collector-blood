#!/bin/sh
# Builds what the checks and the benchmark compare with: the Go collector v0.167.0 and the load tool.
# Leaves .work/otelcorecol, .work/otlpload and the sources in .work/upstream. Needs git and go.
set -e
root=$(cd "$(dirname "$0")/.." && pwd)
work="$root/.work"
mkdir -p "$work"
if [ ! -d "$work/upstream" ]; then
    git clone --quiet --depth 1 --branch v0.167.0 https://github.com/open-telemetry/opentelemetry-collector "$work/upstream"
fi
(cd "$work/upstream/cmd/otelcorecol" && go build -trimpath -ldflags="-s -w" -o "$work/otelcorecol" .)
(cd "$root/bench/otlpload" && go build -o "$work/otlpload" .)
"$work/otelcorecol" --version
