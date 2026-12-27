#!/bin/sh
# Tries the layers in containers: run.py with the Linux program, then AWS's images and the emulator in them.
#   tools/lambda.sh                             once, for the layers
#   conformance/lambda/run.sh [arm64|x86_64]    both without an argument; needs docker and unzip, and go for the case with gRPC
# The emulator does not freeze and has no Telemetry API; there it is about starting, the default configuration, the
# system's certificates (one span named "test" goes to https://example.com, which refuses it) and stopping.
root=$(cd "$(dirname "$0")/../.." && pwd)
work="$root/.work/lambda"
status=0
container=
trap '[ -z "$container" ] || docker rm -f "$container" > /dev/null' EXIT
trap 'exit 1' INT TERM
TLS="yaml:{receivers: {otlp: {protocols: {http: {endpoint: 'localhost:4318'}}}}, exporters: {otlp_http: {endpoint: 'https://example.com', retry_on_failure: {enabled: false}}},
 service: {telemetry: {metrics: {level: none}}, pipelines: {traces: {receivers: [otlp], exporters: [otlp_http]}}}}"

logged() {
    for _ in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19 20; do
        if docker logs "$container" 2>&1 | grep -q "$1"; then return 0; fi
        sleep 1
    done
    return 1
}

# Invokes a function twice in one of AWS's images and looks for a line in the log.
emulator() {
    name="$2: $3"
    line=$4
    platform=$1
    image=$2
    shift 4
    container=$(docker run -d --platform "linux/$platform" -v "$layer:/opt:ro" -v "$root/conformance/lambda/function:/var/task:ro" "$@" "public.ecr.aws/lambda/$image" index.handler) || exit 1
    wrong=
    for _ in 1 2; do
        answer=$(docker exec "$container" curl -s --retry 20 --retry-connrefused --retry-delay 1 -m 30 -d '{}' http://localhost:8080/2015-03-31/functions/function/invocations)
        [ "$answer" = '{"status":200}' ] || wrong="$wrong; the function answered $answer"
    done
    logged "$line" || wrong="$wrong; the log does not have: $line"
    docker stop -t 10 "$container" > /dev/null
    logged 'Shutdown complete' || wrong="$wrong; no SHUTDOWN"
    if [ "$wrong" ]; then
        status=1
        echo "! $name$wrong"
        docker logs "$container" 2>&1 | cut -c 1-400 | sed 's/^/    | /'
    else
        echo "  $name: $(docker logs "$container" 2>&1 | grep -o "$line.*" | head -n 1 | cut -c 1-60)"
    fi
    docker rm "$container" > /dev/null
    container=
}

for arch in ${*:-arm64 x86_64}; do
    case $arch in arm64) platform=arm64 ;; x86_64) platform=amd64 ;; *) echo "no layer for $arch" >&2; exit 2 ;; esac
    layer="$work/opt-$arch"
    rm -rf "$layer"
    unzip -q "$work/otelcol-layer-$arch.zip" -d "$layer" || exit 1
    tool=
    if command -v go > /dev/null && (cd "$root/bench/otlpload" && CGO_ENABLED=0 GOOS=linux GOARCH=$platform go build -o "$work/otlpload-$arch" .); then tool=1; fi
    echo "$arch, Lambda played by run.py:"
    docker run --rm --init --platform "linux/$platform" --add-host sandbox.localdomain:127.0.0.2 -v "$layer:/opt:ro" -v "$root/conformance/lambda:/suite:ro" ${tool:+-v "$work/otlpload-$arch:/otlpload:ro"} \
        python:3.14-slim python3 -I /suite/run.py --extension /opt/extensions/otelcol ${tool:+--tool /otlpload} --slow "${SLOW:-1}" || status=1
    echo "$arch, AWS's emulator:"
    for image in nodejs:24 provided:al2; do
        emulator "$platform" "$image" "the default configuration" '"spans": 1}'
        emulator "$platform" "$image" "TLS with the system's certificates" 'HTTP Status Code [0-9]' -e "OPENTELEMETRY_COLLECTOR_CONFIG_URI=$TLS"
    done
done
[ $status = 0 ] && echo "all well" || echo "something failed"
exit $status
