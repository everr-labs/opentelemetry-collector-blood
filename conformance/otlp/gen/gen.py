"""Writes pkgs/otlp/schema.blood and the corpus generator's copy of the schema from the collector's
generated pdata code.

usage: gen.py UPSTREAM OUT.blood OUT.go
"""
import re, sys
from schema import parse

ORDER = ["AnyValue", "ArrayValue", "KeyValueList", "KeyValue",
         "ExportTraceServiceRequest", "ExportMetricsServiceRequest", "ExportLogsServiceRequest",
         "ExportProfilesServiceRequest"]
ITEM = {"Span", "LogRecord", "Sample", "NumberDataPoint", "HistogramDataPoint",
        "ExponentialHistogramDataPoint", "SummaryDataPoint"}
WIRE = {"Varint": 0, "I64": 1, "Len": 2, "I32": 5}


def const(name):
    return "M_" + re.sub(r"(?<=[a-z0-9])(?=[A-Z])", "_", name).upper()


def main():
    msgs, enums = parse(sys.argv[1])
    names = ORDER + [n for n in msgs if n not in ORDER]
    out = []
    p = out.append
    p("// Written by conformance/otlp/gen/gen.py from the collector's pdata/internal/generated_*.go. Do not edit.")
    p("/// The OTLP messages as pdata encodes them, one row per field in marshal order.")
    p("namespace otlp\n")
    for i, n in enumerate(names):
        p("priv const %s: u32 = %d" % (const(n), i))
    p("priv const MSGS: u64 = %d\n" % len(names))
    enames = list(enums)
    for i, n in enumerate(enames):
        p("priv const E_%s: u32 = %d" % (const(n)[2:], i))
    rows = []
    for e in enames:
        for lit, v in enums[e]:
            rows.append('    EnumName { set: E_%s, name: "%s", value: %d },' % (const(e)[2:], lit, v))
    p("\npriv const ENUM_NAMES: [EnumName; %d] = [" % len(rows))
    out.extend(rows)
    p("]\n")
    rows = []
    gorows = []
    for n in names:
        group = None
        slot = 0
        gorows.append("\t{ // %s" % n)
        # MarshalProto fills the buffer from its end, so the bytes come out in reverse code order.
        for f in reversed(msgs[n]):
            if f["oneof"]:
                if group is None:
                    slot += 1
                    group = slot
                order = group
            else:
                slot += 1
                order = slot
            flags = [a for a, k in (("REP", "rep"), ("ALWAYS", "always"), ("ONEOF", "oneof"), ("OPT", "opt"),
                                    ("REPLACE", "replace")) if f[k]]
            cls = 0
            child = "0"
            if f["kind"] == "MSG":
                child = const(f["child"])
                if f["child"] in ITEM:
                    cls = 1
                elif f["child"] in ("Metric", "Profile"):
                    cls = 2
                elif n in ORDER[4:8] and f["num"] == 1:
                    cls = 3
            elif f["kind"] == "ENUM":
                child = "E_" + const(f["enum"])[2:]
            kind = f["kind"]
            if f["child"] == "ProfileID":
                kind = "IDP"
            js = f["json"]
            gorows.append('\t\t{num: %d, wire: %d, kind: k%s, rep: %s, always: %s, oneof: %s, child: %d, order: %d, name: "%s", json: "%s", alt: "%s"},' % (
                f["num"], WIRE[f["wire"]], kind, str(bool(f["rep"])).lower(), str(bool(f["always"])).lower(),
                str(bool(f["oneof"])).lower(), names.index(f["child"]) if kind == "MSG" else 0, order, f["name"], js[0],
                js[1] if len(js) > 1 else js[0]))
            rows.append('    Fld { msg: %s, num: %d, wire: %d, kind: K_%s, flags: %s, child: %s, class: %d, order: %d, name: "%s", json: "%s", alt: "%s" },' % (
                const(n), f["num"], WIRE[f["wire"]], kind, " | ".join("F_" + x for x in flags) or "0", child, cls, order,
                f["name"], js[0], js[1] if len(js) > 1 else js[0]))
        gorows.append("\t},")
    p("priv const FIELDS: [Fld; %d] = [" % len(rows))
    out.extend(rows)
    p("]")
    open(sys.argv[2], "w").write("\n".join(out) + "\n")
    go = ["// Written by gen/gen.py from the collector's pdata/internal/generated_*.go. Do not edit.", "", "package main", ""]
    go += ["const (", "\tkMSG = iota + 1"] + ["\tk" + k for k in
           "STR BYTES ID16 ID8 IDP FIX64 SFIX64 DOUBLE FIX32 U64 I64 U32 I32 ENUM BOOL SINT32".split()] + [")", ""]
    go += ["const ("] + ["\tm%s = %d" % (n, i) for i, n in enumerate(names)] + [")", ""]
    go += ["var schema = [][]fld{"] + gorows + ["}", ""]
    open(sys.argv[3], "w").write("\n".join(go))


main()
