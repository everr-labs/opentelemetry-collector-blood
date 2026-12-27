"""Reads the message schemas out of the collector's generated pdata code.

Every property comes from the Go functions that define it: field numbers, wire types and error names
from UnmarshalProto, order and presence rules from MarshalProto, names and value kinds from
MarshalJSON and UnmarshalJSON.
"""
import glob, re, sys

SKIP = {"IPAddr", "LogsData", "LogsRequest", "MetricsData", "MetricsRequest", "ProfilesData",
        "ProfilesRequest", "RequestContext", "SpanContext", "TCPAddr", "TracesData", "TracesRequest",
        "UDPAddr", "UnixAddr"}


def body(src, sig):
    i = src.index(sig)
    return src[i:src.index("\n}\n", i) + 3]


def tag_order(marshal):
    """Field tags in code order. Each block writes its tag bytes backwards, like everything else."""
    tags, run = [], []
    lines = [l.strip() for l in marshal.split("\n")]
    for i, l in enumerate(lines):
        m = re.fullmatch(r"buf\[pos\] = (0x[0-9a-f]+)", l)
        if m and lines[i - 1] == "pos--":
            run.append(int(m.group(1), 16))
            if i + 1 < len(lines) and lines[i + 1] == "pos--":
                continue
            v = 0
            for k, b in enumerate(reversed(run)):
                v |= (b & 0x7F) << (7 * k)
            tags.append((v >> 3, v & 7, i))
            run = []
        elif not l.startswith("pos--"):
            run = []
    return tags, lines


def parse(root):
    msgs, enums = {}, {}
    for f in sorted(glob.glob(root + "/pdata/internal/generated_enum_*.go")):
        s = open(f).read()
        name = re.search(r"type (\w+) int32", s).group(1)
        table = body(s + "\n}\n", "var %s_value" % name)
        enums[name] = [(m.group(1), int(m.group(2))) for m in re.finditer(r'"([^"]+)":\s*(-?\d+)', table)]
    for f in sorted(glob.glob(root + "/pdata/internal/generated_proto_*.go")):
        if f.endswith("_test.go"):
            continue
        s = open(f).read()
        name = re.search(r"func \(orig \*(\w+)\) MarshalProto", s).group(1)
        if name in SKIP:
            continue
        sig = "func (orig *%s) unmarshalProto(" % name
        un = body(s, sig if sig in s else "func (orig *%s) UnmarshalProto(" % name)
        order, lines = tag_order(body(s, "func (orig *%s) MarshalProto(" % name))
        mj = body(s, "func (orig *%s) MarshalJSON(" % name)
        uj = body(s, "func (orig *%s) UnmarshalJSON(" % name)
        cases = re.split(r"\n\t\tcase (\d+):", un)
        fields = {}
        for k in range(1, len(cases), 2):
            num, c = int(cases[k]), cases[k + 1]
            fld = dict(num=num, name=re.search(r"for field (\w+)", c).group(1))
            n = fld["name"]
            wires = re.findall(r"case proto\.WireType(\w+):|wireType != proto\.WireType(\w+)", c)
            wires = [a or b for a, b in wires]
            fld["packed"] = len(wires) == 2
            fld["wire"] = wires[-1]
            fld["oneof"] = "ov := New" in c and "orig." in c
            fld["opt"] = "orig.Set%s(" % n in c
            fld["rep"] = "append(orig.%s" % n in c
            child = re.search(r"(?:append\(orig\.\w+, (?:New)?(\w+)(?:\{\}|\(\))\)|= New(\w+)\(\)\n)", c)
            fld["child"] = None
            if fld["wire"] == "Len" and ("nmarshalProto(buf[startPos:pos]" in c):
                if fld["oneof"]:
                    fld["child"] = re.search(r"ov\.\w+ = New(\w+)\(\)", c).group(1)
                elif fld["rep"]:
                    fld["child"] = child.group(1) or child.group(2)
                else:
                    fld["child"] = re.search(r"\n\t%s +(\w+)" % n, s).group(1)
            if fld["child"] in ("TraceID", "ProfileID"):
                kind = "ID16"
            elif fld["child"] == "SpanID":
                kind = "ID8"
            elif fld["child"]:
                kind = "MSG"
            elif fld["wire"] == "Len":
                kind = "BYTES" if "make([]byte" in c else "STR"
            elif "num>>1" in c:
                kind = "SINT32"
            elif "num != 0" in c:
                kind = "BOOL"
            else:
                conv = re.findall(r"(uint32|int32|uint64|int64|math\.Float64frombits|[A-Z]\w+)\(num\)", c)[-1]
                if fld["wire"] == "Varint":
                    kind = {"uint32": "U32", "int32": "I32", "uint64": "U64", "int64": "I64"}.get(conv, "ENUM")
                    if kind == "ENUM":
                        fld["enum"] = conv
                elif fld["wire"] == "I64":
                    kind = {"uint64": "FIX64", "int64": "SFIX64", "math.Float64frombits": "DOUBLE"}[conv]
                else:
                    kind = "FIX32"
            fld["kind"] = kind
            fld["replace"] = fld["packed"] and "orig.%s = make(" % n in c
            fields[num] = fld
        seq = []
        for num, wire, at in order:
            fld = fields[num]
            seq.append(num)
            # An unguarded block writes the field even when it is empty.
            j = at
            while not (lines[j].startswith(("if ", "for ", "case ", "l = ", "switch "))):
                j -= 1
            guard = lines[j]
            if fld["kind"] in ("MSG", "ID16", "ID8") and not fld["rep"] and not fld["oneof"]:
                fld["always"] = guard.startswith("l = orig.%s." % fld["name"])
                assert fld["always"], (name, fld, guard)
            else:
                fld["always"] = False
        assert sorted(seq) == sorted(fields), (name, seq, sorted(fields))
        names = re.findall(r'case ("[^\n]+"):\n(.*?)(?=\n\t\tcase |\n\t\tdefault)', uj, re.S)
        for lit, code in names:
            alts = re.findall(r'"([^"]+)"', lit)
            hit = [x for x in fields.values() if re.search(r"(?:orig|ov)\.%s\b|orig\.Set%s\(" % (x["name"], x["name"]), code)]
            assert len(hit) == 1, (name, lit, code, hit)
            hit[0]["json"] = alts
        for x in fields.values():
            assert "json" in x and len(x["json"]) <= 2, (name, x)
        js = re.findall(r'WriteObjectField\("(\w+)"\)', mj)
        want = [fields[n]["json"][0] for n in seq]
        assert js == want, (name, js, want)
        for i, n in enumerate(seq):
            fields[n]["order"] = i + 1
        msgs[name] = [fields[n] for n in seq]
    return msgs, enums


if __name__ == "__main__":
    m, e = parse(sys.argv[1])
    for k, fs in m.items():
        print(k)
        for x in fs:
            print("  ", x)
    print(e)
