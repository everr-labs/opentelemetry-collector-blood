#!/bin/sh
# Points the harness at an upstream collector checkout: ./setup.sh /path/to/opentelemetry-collector
set -e
src=$(cd "$1" && pwd)
cd "$(dirname "$0")"
# go.mod names the checkout by a link, so that it reads the same everywhere.
link=../../.work/wire/upstream
mkdir -p "$(dirname "$link")"
ln -sfn "$src" "$link"
src=$link
cat > go.mod <<M
module wireharness

go 1.26

M
find "$src/" -name go.mod -not -path '*/internal/tools/*' -not -path '*/examples/*' -not -path '*/testdata/*' | while read -r m; do
    name=$(awk '/^module /{print $2; exit}' "$m")
    case $name in go.opentelemetry.io/collector*) echo "replace $name => $(dirname "$m" | sed 's://:/:g')";; esac
done >> go.mod
# The release's own dependency versions, so that the peers behave as the released collector does.
up=$(sed -n '/^require (/,/^)/p' "$src/cmd/otelcorecol/go.mod" | awk '/^\t[a-z]/ && $1 !~ /^go.opentelemetry.io\/collector/ {print $1 "@" $2}')
GOFLAGS=-mod=mod go mod tidy
for m in $(go list -m -f '{{if not .Replace}}{{.Path}}{{end}}' all); do
    for u in $up; do
        case $u in "$m@"*) echo "replace $m => $m ${u#*@}" >> go.mod;; esac
    done
done
GOFLAGS=-mod=mod go mod tidy
