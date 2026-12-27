#!/bin/sh
# Builds the layers for AWS Lambda, .work/lambda/otelcol-layer-arm64.zip and .work/lambda/otelcol-layer-x86_64.zip.
#   tools/lambda.sh      on macOS or Linux; needs python3 and openssl
# Links with musl and OpenSSL from Alpine's current packages, which tools/alpine/sysroot.py puts into .work/musl.
set -e
root=$(cd "$(dirname "$0")/.." && pwd)
work="$root/.work"
out="$work/lambda"
PATH="$root/.toolchain/bin:$PATH"
mkdir -p "$out"
python3 -I "$root/tools/alpine/sysroot.py" "$work/musl"
cd "$root"
layer() {
    rm -rf "$out/$1"
    mkdir -p "$out/$1/extensions" "$out/$1/collector-config"
    if ! BLOOD_MUSL_SYSROOT="$work/musl" blood --db "$work/db-lambda-$1" build otelcol.lambda.main --release --opt=s --target "$2-linux-musl" -o "$out/$1/extensions/otelcol" > "$out/$1.log" 2>&1; then
        cat "$out/$1.log"
        return 1
    fi
    cp app/lambda/config.yaml "$out/$1/collector-config/config.yaml"
    python3 -I - "$out/$1" "$out/otelcol-layer-$1.zip" <<'END'
import os, sys, zipfile
folder, path = sys.argv[1:]
with zipfile.ZipFile(path, "w", zipfile.ZIP_DEFLATED, compresslevel=9) as z:
    for name, mode in (("collector-config/config.yaml", 0o644), ("extensions/otelcol", 0o755)):
        entry = zipfile.ZipInfo(name, (1980, 1, 1, 0, 0, 0))
        entry.create_system, entry.external_attr, entry.compress_type = 3, (0o100000 | mode) << 16, zipfile.ZIP_DEFLATED
        with open(os.path.join(folder, name), "rb") as f:
            z.writestr(entry, f.read())
print(f"{path}: {os.path.getsize(path)} bytes, the program {os.path.getsize(os.path.join(folder, name))}")
END
}
layer arm64 aarch64 &
arm64=$!
layer x86_64 x86_64 &
x86_64=$!
status=0
wait $arm64 || status=1
wait $x86_64 || status=1
exit $status
