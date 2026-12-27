#!/bin/sh
# Builds the Blood peer and the harness, then runs every case, or what the arguments ask for:
#   ./run.sh                              all cases
#   ./run.sh -run '^client/grpc/tls' -v   some, with their outcomes
#   ./run.sh -seed 7 -run mutated         other damaged input
#   ./run.sh -bench grpc                  throughput against grpc-go
# Needs blood and go on the PATH, and ./setup.sh run once. WORK is where everything is built.
set -e
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)
work=${WORK:-$root/.work/wire}
export BLOOD_PKG_CACHE="${BLOOD_PKG_CACHE:-$work/pkgcache}"
mkdir -p "$work/ws/wire" "$work/ws/zstdlevel" "$work/ws/peer"
echo 'Workspace { members: ["wire", "zstdlevel", "peer"] }' > "$work/ws/workspace.blood"
rsync -a --delete --exclude package.lock "$root/pkgs/wire/" "$work/ws/wire/"
rsync -a --delete "$root/pkgs/zstdlevel/" "$work/ws/zstdlevel/"
rsync -a --delete "$here/peer/" "$work/ws/peer/"
(cd "$work/ws" && blood --db "$work/db-ws" build peer.main -o "$work/peer")
(cd "$here" && go build -o "$work/harness" .)
if [ $# -eq 0 ]; then set -- -p 24; fi
PEER="$work/peer" exec "$work/harness" "$@"
