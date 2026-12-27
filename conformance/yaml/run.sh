#!/bin/sh
# Builds both sides and compares them over the whole corpus. Extra flags go to the oracle, such as
# `-n 200000 -seed 7` or `-only values`.
#
#   COLLECTOR  source tree of the OpenTelemetry collector (its YAML files join the corpus)
#   SUITE      checkout of yaml/yaml-test-suite at data-2022-01-17
#   WORK       scratch directory
set -eu
here=$(cd "$(dirname "$0")" && pwd)
work=${WORK:-$here/../../.work/yamlv4}
mkdir -p "$work/ws" "$work/run"
work=$(cd "$work" && pwd)
printf 'Workspace {\n    members: ["yamlv4", "peer"]\n}\n' > "$work/ws/workspace.blood"
rsync -a --delete "$here/../../pkgs/yamlv4/" "$work/ws/yamlv4/"
rsync -a --delete "$here/peer/" "$work/ws/peer/"
(cd "$work/ws" && blood --db "$work/wsdb" build yamlpeer.main --release -o "$work/peer")
(cd "$here/oracle" && go build -o "$work/oracle" .)
yaml=$(cd "$here/oracle" && go list -m -f '{{.Dir}}' go.yaml.in/yaml/v4)
exec env TZ=UTC "$work/oracle" -collector "${COLLECTOR:-}" -yaml "$yaml" -suite "${SUITE:-$work/yts}" \
    -hand "$here/cases" -peer "$work/peer" -work "$work/run" "$@"
