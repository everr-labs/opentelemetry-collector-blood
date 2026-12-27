"""Compares the command line of the Blood port with the Go collector's: output, errors, exit codes.

  python3 -I cli.py --go /path/to/otelcorecol --blood /path/to/otelcol
"""
import argparse
import difflib
import os
import subprocess
import tempfile

CONFIG = """receivers:
  otlp:
    protocols:
      grpc:
      http:
        auth:
          authenticator: basicauth
processors:
  batch:
  memory_limiter:
    check_interval: 1s
    limit_mib: 100
  queue_batch:
exporters:
  otlp:
    endpoint: localhost:4317
    headers: {a: b}
    tls: {insecure: true}
  otlphttp/x:
    endpoint: http://localhost:4318
  debug:
extensions:
  zpages:
service:
  extensions: [zpages]
  telemetry:
    metrics: {level: detailed}
  pipelines:
    traces:
      receivers: [otlp]
      processors: [memory_limiter, batch]
      exporters: [otlp, debug]
"""

CASES = [
    ["validate", "--help"],
    ["print-config", "-h"],
    ["components", "--help"],
    ["featuregate", "--help"],
    ["completion", "--help"],
    ["completion"],
    ["completion", "bash", "--help"],
    ["help"],
    ["help", "validate"],
    ["help", "nope"],
    ["valdate"],
    ["validate", "--bogus"],
    ["validate", "extra"],
    ["featuregate", "a", "b"],
    ["featuregate", "nope"],
    ["featuregate", "service.AllowNoPipelines"],
    ["featuregate", "pkg.confighttp.PrioritizeNewKeepalive"],
    ["--set", "a"],
    ["--set"],
    ["-config", "x"],
    ["-x"],
    ["-vh"],
    ["--=x"],
    ["---x"],
    ["--validate=x"],
    ["print-config", "--validate=x", "--config", "a.yaml"],
    ["print-config", "--mode", "zzz", "--config", "a.yaml"],
    ["print-config", "--format", "xml", "--config", "a.yaml"],
    ["--feature-gates", "nope"],
    ["--feature-gates", "-pkg.confighttp.PrioritizeNewKeepalive", "validate", "--config", "a.yaml"],
    ["--feature-gates=pkg.confighttp.PrioritizeNewKeepalive", "validate"],
    ["validate", "--config", "a.yaml", "--feature-gates", "pkg.confighttp.PrioritizeNewKeepalive"],
    ["validate", "--config", "missing.yaml"],
    ["validate", "--config", "ab:c"],
    ["validate", "--config", "1b:c"],
    ["validate", "--config", "."],
    ["--version", "validate"],
    ["completion", "tcsh"],
    ["completion", "bash", "x"],
    ["--config=a.yaml", "validate"],
    ["validate", "--", "x"],
    ["components", "x"],
    ["--help=false"],
    ["-v=false", "x"],
    ["--help=zz"],
    ["validate", "-h=1"],
    ["print-config", "--config", "a.yaml"],
    ["print-config", "--config", "a.yaml", "--format", "json"],
    ["print-config", "--config", "a.yaml", "--mode", "redacted"],
    ["print-config", "--config", "a.yaml", "--mode", "unredacted"],
    ["print-config", "--config", "a.yaml", "--mode", "unredacted", "--validate=false"],
    ["components"],
    ["--version"],
    ["--help"],
    ["completion", "zsh"],
    ["completion", "fish"],
    ["completion", "powershell"],
    ["validate", "--config", "a.yaml", "--set", "exporters.debug.verbosity=detailed"],
    ["print-config", "--config", "a.yaml", "--set", "exporters.debug.verbosity=detailed"],
    ["print-config", "--config", "yaml:receivers::nop: ", "--config", "a.yaml"],
]


def run(binary, args, folder):
    p = subprocess.run([binary, *args], capture_output=True, text=True, cwd=folder, timeout=30)
    return [f"exit code {p.returncode}", "stdout:", *p.stdout.splitlines(), "stderr:", *p.stderr.splitlines()]


def main():
    p = argparse.ArgumentParser()
    p.add_argument("--go", required=True)
    p.add_argument("--blood", required=True)
    p.add_argument("--show", type=int, default=12)
    a = p.parse_args()
    bad = 0
    with tempfile.TemporaryDirectory() as folder:
        with open(os.path.join(folder, "a.yaml"), "w") as f:
            f.write(CONFIG)
        for args in CASES:
            go, blood = (run(os.path.abspath(b), args, folder) for b in (a.go, a.blood))
            if go == blood:
                continue
            bad += 1
            print("differs:", args)
            for line in list(difflib.unified_diff(go, blood, "go", "blood", lineterm="", n=0))[2:2 + a.show]:
                print("    " + line[:300])
    print(f"{len(CASES)} command lines, {bad} differ")
    raise SystemExit(bad > 0)


main()
