#!/usr/bin/env python3
"""Writes app/run/instruments.blood from the collector's generated telemetry files.
usage: python3 -I tools/instruments.py COLLECTOR_SOURCE"""
import pathlib
import re
import sys

root = pathlib.Path(sys.argv[1])
out = pathlib.Path(__file__).resolve().parent.parent / "app/run/instruments.blood"
PLACES = [
    "service", "receiver/receiverhelper", "exporter/exporterhelper", "processor/processorhelper",
    "processor/batchprocessor", "processor/memorylimiterprocessor", "processor/queuebatchprocessor",
]
rows = []
for place in PLACES:
    src = (root / place / "internal/metadata/generated_telemetry.go").read_text()
    pattern = r'\.meter\.(?:Int64|Float64)(\w+)\(\s*"([^"]+)",(.*?)\n\t\)'
    for kind, name, rest in re.findall(pattern, src, re.S):
        text = re.search(r'WithDescription\("(.*?)"\)', rest).group(1)
        unit = re.search(r'WithUnit\("(.*?)"\)', rest).group(1)
        bounds = re.search(r"\[\]float64\{(\d+)", rest)
        if "Histogram" in kind:
            shape = {None: "plain", "10": "sizes", "128": "bytes"}[bounds and bounds.group(1)]
        else:
            assert kind != "Gauge", "a kind of instrument the collector did not use before"
            shape = "gauge" if "Gauge" in kind else ("observable_" if "Observable" in kind else "") + ("updown" if "UpDown" in kind else "counter")
        rows.append("|".join([name, shape, unit, "go.opentelemetry.io/collector/" + place, text]))
rows.sort()
lines = ["/// Written by tools/instruments.py from the collector's metadata.", "namespace otelcol.run", "",
         "/// name|shape|unit|scope|help", "const INSTRUMENTS: str = r##\"" + rows[0]]
lines += rows[1:]
lines += ['"##']
out.write_text("\n".join(lines) + "\n")
print(len(rows), "instruments")
