#!/bin/sh
# Compares the otlp package with the collector's pdata on generated inputs.
#
#   UPSTREAM=/path/to/opentelemetry-collector ./run.sh [COUNT [SEED...]]
#
# UPSTREAM is only needed the first time, or after deleting $WORK/oracle.mod.
#
# Seed 0 adds the fixed edge cases to its random ones. The seeds run in parallel, each with COUNT
# random inputs. Prints one line per operation and exits with 1 when any result differs. The files of
# the first failures are left in $WORK/fails; `oracle show CASE RESULTS OP` extracts both results.
set -eu
here=$(cd "$(dirname "$0")" && pwd)
export WORK=${WORK:-$here/../../.work/otlp}
count=${1:-40000}
[ $# -gt 0 ] && shift
[ $# -gt 0 ] || set -- 0 1 2 3 4 5 6 7
mkdir -p "$WORK/fails"
[ -f "$WORK/oracle.mod" ] || sh "$here/setup.sh"
sh "$here/build.sh" > "$WORK/build.log" 2>&1 || { cat "$WORK/build.log"; exit 1; }
for s in "$@"; do
  (
    "$WORK/oracle" gen "$s" "$count" "$WORK/run-$s.in"
    "$WORK/peerbin" "$WORK/run-$s.in" "$WORK/run-$s.out" || echo "FAIL the Blood binary stopped on seed $s"
    "$WORK/oracle" check "$WORK/run-$s.in" "$WORK/run-$s.out" "$WORK/fails" || true
    rm -f "$WORK/run-$s.in" "$WORK/run-$s.out"
  ) > "$WORK/run-$s.txt" 2>&1 &
done
wait
for s in "$@"; do cat "$WORK/run-$s.txt"; rm -f "$WORK/run-$s.txt"; done | awk '
  /^mutated / { mutated += $2; next }
  /^cases / { sub(",", "", $2); cases += $2; answered += $4; next }
  match($0, / +pass [0-9]+ fail /) {
    name = substr($0, 1, RSTART - 1); split(substr($0, RSTART), a, " "); sub(/\(/, "", a[5])
    pass[name] += a[2]; fail[name] += a[4]; rejected[name] += a[5]; bad += a[4]; good += a[2]; next
  }
  { print; if (/^FAIL the/) bad++ }
  END {
    for (n in pass) printf "%-20s pass %7d  fail %d  (rejected by Go: %d)\n", n, pass[n], fail[n], rejected[n] | "sort"
    close("sort")
    printf "inputs %d, answered %d, mutated %d; comparisons passed %d, failed %d\n", cases, answered, mutated, good, bad
    exit bad > 0 || cases != answered || cases == 0
  }'
