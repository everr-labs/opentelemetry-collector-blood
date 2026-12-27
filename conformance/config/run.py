"""Differential test of configuration handling: runs the same config through the Go collector and the
Blood port and compares exit code, stdout and stderr.

usage: run.py --go BIN --blood BIN --upstream DIR [--fuzz N] [--seed N] [--format json|yaml] [--keep DIR]
"""
import argparse
import collections
import concurrent.futures
import json
import os
import re
import subprocess
import sys
import tempfile

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
import cases  # noqa: E402
import gen  # noqa: E402

ENV = {"PATH": "/usr/bin:/bin", "HOME": "/", "SET": "value", "NUM": "42", "EMPTY": "", "MAP": "{a: 1, b: [x]}",
       "LIST": "[a, b]", "BAD": "a: b: c", "REF": "${env:NUM}", "BOOL": "true", "OCT": "0123", "DATE": "2020-01-02",
       "FLOAT": "1.50", "QUOTED": "'5'", "MULTI": "a: 1\nb: 2\n", "DOLLAR": "a$$b", "SELF": "${env:SELF}x",
       "HEADERS": "{x-a: b, x-c: 5}", "BIG": "18446744073709551615", "NULL": "null", "TLS": "{insecure: true}"}


def run(binary, args, cwd):
    p = subprocess.run([binary, *args], capture_output=True, cwd=cwd, env=ENV, timeout=60)
    return p.returncode, p.stdout.decode("utf-8", "replace"), p.stderr.decode("utf-8", "replace")


def normal(result):
    """Go reports map entries in random order: compare messages as sorted lines and lists as sorted words."""
    code, out, err = result
    err = re.sub(r"valid values: \[([^\]]*)\]", lambda m: "valid values: " + " ".join(sorted(m[1].split())), err)
    return code, out, "\n".join(sorted(err.split("\n")))


def check(go, blood, name, args, cwd):
    want, got = run(go, args, cwd), run(blood, args, cwd)
    if want == got:
        return "same", want[0], None
    if "panic:" in want[2] or "fatal error:" in want[2]:
        first = next(l for l in want[2].split("\n") if l.startswith(("panic:", "fatal error:")))
        # The Go collector crashes; the port has to refuse the config in an orderly way instead.
        return ("go-crash" if got[0] == 1 and got[2].startswith("Error:") else "DIFF"), want[0], (first, got[2][:300])
    if normal(want) == normal(got):
        return "same-unordered", want[0], None
    for _ in range(60):
        again = run(go, args, cwd)
        if normal(again) == normal(got):
            return "same-other-order", want[0], None
    return "DIFF", want[0], (want, got)


def main():
    p = argparse.ArgumentParser()
    p.add_argument("--go", required=True)
    p.add_argument("--blood", required=True)
    p.add_argument("--upstream", required=True)
    p.add_argument("--fuzz", type=int, default=2000)
    p.add_argument("--seed", type=int, default=1)
    p.add_argument("--format", default="json")
    p.add_argument("--keep")
    p.add_argument("--only")
    p.add_argument("--show", type=int, default=12)
    a = p.parse_args()
    here = os.path.dirname(os.path.abspath(__file__))
    work = a.keep or tempfile.mkdtemp()
    os.makedirs(work, exist_ok=True)

    todo = []
    def add(group, name, configs, extra=()):
        flags = [x for c in configs for x in ("--config", c)] + list(extra)
        for mode in (["validate"], ["print-config", "--format", a.format],
                     ["print-config", "--format", a.format, "--mode", "unredacted", "--validate=false"]):
            todo.append((group, f"{group}:{name}:{mode[0]}{'-raw' if len(mode) > 3 else ''}", mode + flags))

    base = os.path.join(work, "base.yaml")
    open(base, "w").write(cases.BASE)
    for name, text in cases.upstream(a.upstream):
        path = os.path.join(work, "up_" + re.sub(r"[^A-Za-z0-9.]+", "_", name))
        open(path, "w").write(text)
        add("upstream", name, [path])
        if "@" in name:
            add("upstream", name + "+base", [base, path])
    for name, texts, extra in cases.handwritten():
        paths = []
        for i, text in enumerate(texts):
            path = os.path.join(work, f"hand_{name}_{i}.yaml")
            open(path, "w").write(text)
            paths.append(path)
        add("hand", name, paths, extra)
    schema = gen.Schema(os.path.join(here, "../../app/schema.txt"))
    for i in range(a.fuzz):
        g = gen.Gen(schema, a.seed * 1000003 + i, [0.0, 0.002, 0.02, 0.15][i % 4], i % 4 < 3)
        path = os.path.join(work, f"fuzz_{i}.yaml")
        json.dump(g.config(), open(path, "w"), ensure_ascii=False)
        add("fuzz", str(i), [path])
    if a.only:
        todo = [t for t in todo if a.only in t[1]]

    counts, bad, crashes = collections.Counter(), [], collections.Counter()
    accepted = collections.Counter()
    with concurrent.futures.ThreadPoolExecutor(os.cpu_count()) as pool:
        futures = {pool.submit(check, a.go, a.blood, name, args, work): (group, name, args) for group, name, args in todo}
        for f in concurrent.futures.as_completed(futures):
            group, name, args = futures[f]
            verdict, code, detail = f.result()
            counts[group, verdict] += 1
            accepted[group, "accepted" if code == 0 else "refused"] += 1
            if verdict == "go-crash":
                crashes[detail[0]] += 1
            if verdict == "DIFF":
                bad.append((name, args, detail))
    for key in sorted(counts):
        print(f"{key[0]:10} {key[1]:18} {counts[key]}")
    for key in sorted(accepted):
        print(f"{key[0]:10} {key[1]:18} {accepted[key]}")
    for text, n in crashes.most_common():
        print(f"go crash x{n}: {text}")
    bad.sort(key=lambda b: b[0])
    for name, args, detail in bad[:a.show]:
        print("=" * 100, "\n" + name, " ".join(args))
        want, got = detail
        if isinstance(want, tuple):
            print("go exit", want[0], "blood exit", got[0])
            for label, i in (("stdout", 1), ("stderr", 2)):
                if want[i] != got[i]:
                    w, g = want[i].split("\n"), got[i].split("\n")
                    at = next((k for k, (x, y) in enumerate(zip(w, g)) if x != y), min(len(w), len(g)))
                    print(f"[{label}] first difference at line {at + 1}")
                    print("  go:   ", "\n         ".join(w[max(0, at - 1):at + 3])[:700])
                    print("  blood:", "\n         ".join(g[max(0, at - 1):at + 3])[:700])
        else:
            print("go crashed:", want, "\nblood:", got)
    print(f"{len(todo)} comparisons, {len(bad)} differences")
    sys.exit(1 if bad else 0)


main()
