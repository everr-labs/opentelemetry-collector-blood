#!/bin/sh
# Runs every comparison of the collector with the Go original and says which differ, and the extension for AWS Lambda.
#   tools/reference.sh        once, for the Go side
#   conformance/check.sh      SEED=n for other random inputs; needs Python 3.14
# The packages have their own: conformance/yaml, conformance/otlp, conformance/net.
root=$(cd "$(dirname "$0")/.." && pwd)
work="$root/.work"
seed=${SEED:-1}
PATH="$root/.toolchain/bin:$PATH"
cd "$root" && blood --db "$work/db" build otelcol.main --symbols -o "$work/otelcol" && blood --db "$work/db" build otelcol.lambda.main -o "$work/otelcol-lambda" || exit 1
sides="--go $work/otelcorecol --blood $work/otelcol"
status=0
check() {
    printf '%s: ' "$1"
    shift
    if "$@" > "$work/check.out" 2>&1; then tail -n 1 "$work/check.out"; else
        status=1
        cat "$work/check.out"
    fi
}
cd "$root/conformance" || exit 1
check "configurations, output as JSON" python3 -I config/run.py $sides --upstream "$work/upstream" --seed "$seed"
check "configurations, output as YAML" python3 -I config/run.py $sides --upstream "$work/upstream" --seed "$seed" --format yaml
check "command lines" python3 -I config/cli.py $sides
check "failed starts" python3 -I runtime/failures.py $sides
check "resource detectors" python3 -I runtime/detectors.py $sides
check "scenarios" python3 -I runtime/scenarios.py $sides --tool "$work/otlpload"
check "compression levels" python3 -I runtime/levels.py $sides --tool "$work/otlpload"
if [ "$(uname)" = Darwin ]; then check "buffer sizes" python3 -I runtime/buffers.py $sides --tool "$work/otlpload"; fi
check "large bodies" python3 -I runtime/unread.py $sides
check "requests" python3 -I runtime/run.py $sides --tool "$work/otlpload" --seed "$seed"
check "AWS Lambda" python3 -I lambda/run.py --extension "$work/otelcol-lambda" --tool "$work/otlpload"
exit $status
