#!/bin/sh
# Builds the oracle and the Blood binary into $WORK. Blood wants both packages under one workspace,
# so the sources are copied into a scratch workspace there.
set -eu
here=$(cd "$(dirname "$0")" && pwd)
work=${WORK:-$here/../../.work/otlp}
mkdir -p "$work/ws"
work=$(cd "$work" && pwd)
printf 'Workspace {\n    members: ["otlp", "peer"]\n}\n' > "$work/ws/workspace.blood"
rsync -a --delete "$here/../../pkgs/otlp/" "$work/ws/otlp/"
rsync -a --delete "$here/peer/" "$work/ws/peer/"
(cd "$work/ws" && blood --db "$work/wsdb" build otlppeer.main --release -o "$work/peerbin")
[ "${1:-}" = blood ] || (cd "$here/oracle" && go build -modfile="$work/oracle.mod" -o "$work/oracle" .)
