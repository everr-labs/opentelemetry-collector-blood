#!/usr/bin/env python3
"""Puts together what static Linux programs are linked with: musl, OpenSSL and the runtime of gcc, from the current
packages of Alpine. The keys next to this file sign the index of packages, and the index has the packages' checksums.
usage: python3 -I sysroot.py DIR    leaves DIR/usr/lib/{aarch64,x86_64}-linux-musl; needs the `openssl` program
Run again, it fetches only the packages that have a new revision."""
import base64
import concurrent.futures
import hashlib
import io
import json
import os
import subprocess
import sys
import tarfile
import tempfile
import urllib.request
import zlib

URL = "https://dl-cdn.alpinelinux.org/alpine/v3.25/main"
FILES = {
    "musl-dev": ["crt1.o", "Scrt1.o", "rcrt1.o", "crti.o", "crtn.o", "libc.a", "libcrypt.a", "libdl.a", "libm.a", "libpthread.a", "libresolv.a", "librt.a", "libutil.a"],
    "openssl-libs-static": ["libssl.a", "libcrypto.a"],
    "libgcc-static": ["libgcc.a"],
    "gcc": ["crtbeginT.o", "crtend.o", "libgcc_eh.a"],
}


def fetch(arch, name):
    with urllib.request.urlopen(f"{URL}/{arch}/{name}", timeout=60) as r:
        return r.read()


def split(data):
    """Cuts the first gzip member off: signature, control data and files are one each."""
    d = zlib.decompressobj(31)
    d.decompress(data)
    return data[:len(data) - len(d.unused_data)], d.unused_data


def read(data):
    with tarfile.open(fileobj=io.BytesIO(data), mode="r:gz") as tar:
        return {m.name: tar.extractfile(m).read() for m in tar if m.isfile()}


def index(arch):
    """name -> the fields of its entry, once Alpine's signature is checked."""
    first, signed = split(fetch(arch, "APKINDEX.tar.gz"))
    (name, signature), = read(first).items()
    digest = {"RSA": "-sha1", "RSA256": "-sha256"}[name.split(".")[2]]
    key = os.path.join(os.path.dirname(os.path.abspath(__file__)), arch + ".rsa.pub")
    with tempfile.NamedTemporaryFile() as f:
        f.write(signature)
        f.flush()
        r = subprocess.run(["openssl", "dgst", digest, "-verify", key, "-signature", f.name], input=signed, capture_output=True)
    if r.returncode:
        raise SystemExit(f"{arch}: the index of packages is not signed with {key}: {r.stdout.decode().strip()}")
    entries = (dict(line.split(":", 1) for line in e.splitlines()) for e in read(signed)["APKINDEX"].decode().split("\n\n") if e.strip())
    return {e["P"]: e for e in entries}


def package(arch, entry):
    """The files of a package by name without folder, once its checksums are checked."""
    label = f"{entry['P']}-{entry['V']}"
    control, files = split(split(fetch(arch, label + ".apk"))[1])
    if entry["C"] != "Q1" + base64.b64encode(hashlib.sha1(control).digest()).decode():
        raise SystemExit(f"{arch}: {label} is not what the index says")
    info = dict(line.split(" = ", 1) for line in read(control)[".PKGINFO"].decode().splitlines() if " = " in line)
    if info["datahash"] != hashlib.sha256(files).hexdigest():
        raise SystemExit(f"{arch}: the files of {label} are not what the package says")
    wanted, found = FILES[entry["P"]], {}
    with tarfile.open(fileobj=io.BytesIO(files), mode="r:gz") as tar:
        for m in tar:
            name = os.path.basename(m.name)
            if m.isfile() and name in wanted:
                if name in found:
                    raise SystemExit(f"{arch}: {label} has more than one {name}")
                found[name] = tar.extractfile(m).read()
    if missing := set(wanted) - set(found):
        raise SystemExit(f"{arch}: {label} has no {', '.join(sorted(missing))}")
    return found


def make(top, arch):
    folder = os.path.join(top, "usr", "lib", arch + "-linux-musl")
    os.makedirs(folder, exist_ok=True)
    have = os.path.join(folder, "packages.json")
    try:
        with open(have) as f:
            done = json.load(f)
    except FileNotFoundError:
        done = {}
    known = index(arch)
    for name in FILES:
        entry = known[name]
        if done.get(name) == [entry["V"], entry["C"]]:
            continue
        for file, data in package(arch, entry).items():
            with open(os.path.join(folder, file), "wb") as f:
                f.write(data)
        done[name] = [entry["V"], entry["C"]]
        with open(have, "w") as f:
            json.dump(done, f)
    return f"{arch}: " + ", ".join(f"{name} {done[name][0]}" for name in FILES)


def main():
    if len(sys.argv) != 2:
        raise SystemExit(__doc__)
    with concurrent.futures.ThreadPoolExecutor() as pool:
        for line in pool.map(lambda arch: make(sys.argv[1], arch), ("aarch64", "x86_64")):
            print(line)


main()
