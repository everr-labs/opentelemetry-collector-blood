package main

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/rand"
	"strconv"
	"strings"
	"unicode/utf8"
)

// jsonGen writes random OTLP/JSON from the schema with the liberties a foreign sender may take.
type jsonGen struct {
	*gen
	b strings.Builder
}

func (g *jsonGen) space() {
	if g.p(g.noise) {
		g.b.WriteString([]string{" ", "\n", "\t", "\r", "  "}[g.Intn(5)])
	}
}

func (g *jsonGen) str(s string) {
	if g.Intn(3) == 0 && utf8.ValidString(s) {
		b, _ := json.Marshal(s)
		g.b.Write(b)
		return
	}
	g.b.WriteByte('"')
	for _, c := range []byte(s) {
		switch {
		case c == '"' || c == '\\':
			g.b.WriteByte('\\')
			g.b.WriteByte(c)
		case c < 0x20 && !g.p(g.fault):
			fmt.Fprintf(&g.b, "\\u%04x", c)
		default:
			g.b.WriteByte(c)
		}
	}
	if g.p(g.noise / 2) {
		n := 9
		if g.p(g.fault * 50) {
			n = 14
		}
		g.b.WriteString([]string{`\u00e9`, `\ud83d\ude00`, `\ud83d`, `\ud83dx`, `\ud83d\n`, `\ude00\ud83d`, `\ud800\u0041`, `\/\b\f`, `\uD83D\uDE00`,
			`\u12`, `\q`, `\ud83d\q`, `\u12G4`, `\ud83d\u12G4`}[g.Intn(n)])
	}
	g.b.WriteByte('"')
}

var numbers = []string{"0", "-0", "1", "-1", "01", "-01", "007", "1.0", "1.5", "0.1", ".5", "-.5", "5.", "1e3", "1E+2", "1e-7", "-1e5", "1e", "1e+", "--1", "-",
	"+1", "2147483647", "2147483648", "-2147483648", "-2147483649", "4294967295", "4294967296", "42949672950", "9223372036854775807",
	"9223372036854775808", "-9223372036854775808", "-9223372036854775809", "18446744073709551615", "18446744073709551616", "99999999999999999999999",
	"1e308", "1e309", "-1e309", "4.9e-324", "1e-400", "0.1e50", "123456789.123456", "0.1234567", "9007199254740993", "9007199254740993.0", "1.7976931348623157e308",
	"3.14159265358979323846", "0x10", "1_000", "NaN", "Infinity", "-Infinity", "nan", "+Inf", "-inf", "infinit", "+nan", "0x1p-2", "0x1.8p1", "0x.8p0", "0x1p",
	"0x1", "0X1P+3", "0x1p1024", "0x1.fffffffffffff8p1023", "0x0p0", "0x1p-1080", "0x123456789abcdef01p0", "1_0.5", "0x_1p0", "0x1__0p0", "1.2.3", "1-2", "12a", "", " 1", "1 ", "true",
	"\\n", "\u00e9", "\u200b", "a\u0000", "\"", "\U000e0001", "\xff"}

func (g *jsonGen) number(f fld, bits int, signed bool) {
	var s string
	v := g.uint(bits)
	switch {
	case g.p(g.fault * 3):
		s = numbers[g.Intn(len(numbers))]
	case f.kind == kDOUBLE:
		s = strconv.FormatFloat(g.float(), []byte("eEfgG")[g.Intn(5)], []int{-1, -1, 3, 10, 20}[g.Intn(5)], 64)
		if len(s) > 60 {
			s = "1.25"
		}
		if strings.ContainsAny(s, "IN") {
			g.str(strings.Trim(s, "+"))
			return
		}
	case isIndex(f.name) && !g.p(g.fault):
		s = strconv.Itoa(g.Intn(max(g.tables, 1)))
	case strings.Contains(f.name, "Nano"):
		s = strconv.FormatUint(g.nanos(), 10)
	case signed && bits == 32:
		s = strconv.Itoa(int(int32(v)))
	case signed:
		s = strconv.FormatInt(int64(v), 10)
	default:
		s = strconv.FormatUint(v, 10)
	}
	if g.Intn(2) == 0 {
		g.b.WriteString(s)
	} else {
		g.str(s)
	}
}

func (g *jsonGen) any(depth int) {
	switch n := g.Intn(9); {
	case n == 0:
		g.str(g.text())
	case n == 1:
		g.b.WriteString([]string{"null", "true", "false", "nul", "tru", "fals", "x", "\x01"}[g.Intn(3+int(g.fault*5000))])
	case n == 2 && depth < 6:
		g.b.WriteByte('[')
		for i := g.Intn(4); i > 0; i-- {
			g.space()
			g.any(depth + 1)
			if i > 1 {
				g.b.WriteByte(',')
			}
		}
		g.b.WriteByte(']')
	case n == 3 && depth < 6:
		g.b.WriteByte('{')
		for i := g.Intn(4); i > 0; i-- {
			g.space()
			g.str(g.text())
			g.space()
			g.b.WriteByte(':')
			g.space()
			g.any(depth + 1)
			if i > 1 {
				g.b.WriteByte(',')
			}
		}
		g.b.WriteByte('}')
	default:
		if g.p(g.fault * 20) {
			g.b.WriteString(numbers[g.Intn(len(numbers))])
		} else {
			g.b.WriteString(strconv.Itoa(g.Intn(1000)))
		}
	}
}

func (g *jsonGen) value(m int, f fld, depth int) {
	g.space()
	defer g.space()
	switch {
	case g.p(g.fault):
		g.any(0)
		return
	case g.p(g.noise / 4):
		g.b.WriteString("null")
		return
	}
	switch f.kind {
	case kMSG:
		g.msg(f.child, depth+1)
	case kSTR:
		g.str(g.text())
	case kBYTES:
		p := make([]byte, g.Intn(12))
		g.Read(p)
		s := base64.StdEncoding.EncodeToString(p)
		if g.p(g.fault*10) && s != "" {
			i := g.Intn(len(s))
			s = s[:i] + []string{"=", "==", "\n", "!", "-", "A", ""}[g.Intn(7)] + s[i+g.Intn(2):]
		}
		g.b.WriteString(`"` + s + `"`)
	case kID16, kID8, kIDP:
		n := 16
		if f.kind == kID8 {
			n = 8
		}
		p := make([]byte, n)
		g.Read(p)
		s := hex.EncodeToString(p)
		if g.p(g.fault * 5) {
			i := g.Intn(len(s))
			s = s[:i] + []string{"", "g", "0", "\u00e9", "\x7f", "Z", "\xff"}[g.Intn(7)] + s[i+g.Intn(2):]
		}
		if g.Intn(5) == 0 {
			s = strings.ToUpper(s)
		}
		if g.Intn(8) == 0 {
			s = ""
		}
		g.b.WriteString(`"` + s + `"`)
	case kBOOL:
		g.b.WriteString([]string{"true", "false"}[g.Intn(2)])
	case kENUM:
		if g.Intn(2) == 0 {
			names := enumNames[f.name]
			if len(names) > 0 && !g.p(g.fault*5) {
				g.str(names[g.Intn(len(names))])
				return
			}
			g.str("SPAN_KIND_UNKNOWN")
			return
		}
		g.number(f, 32, true)
	case kU32, kFIX32:
		g.number(f, 32, false)
	case kI32, kSINT32:
		g.number(f, 32, true)
	case kI64, kSFIX64:
		g.number(f, 64, true)
	default:
		g.number(f, 64, false)
	}
}

var enumNames = map[string][]string{
	"Kind":                   {"SPAN_KIND_UNSPECIFIED", "SPAN_KIND_INTERNAL", "SPAN_KIND_SERVER", "SPAN_KIND_CLIENT", "SPAN_KIND_PRODUCER", "SPAN_KIND_CONSUMER"},
	"Code":                   {"STATUS_CODE_UNSET", "STATUS_CODE_OK", "STATUS_CODE_ERROR"},
	"AggregationTemporality": {"AGGREGATION_TEMPORALITY_UNSPECIFIED", "AGGREGATION_TEMPORALITY_DELTA", "AGGREGATION_TEMPORALITY_CUMULATIVE"},
	"SeverityNumber": {"SEVERITY_NUMBER_UNSPECIFIED", "SEVERITY_NUMBER_TRACE", "SEVERITY_NUMBER_TRACE ", "SEVERITY_NUMBER_TRACE2", "SEVERITY_NUMBER_INFO",
		"SEVERITY_NUMBER_WARN3", "SEVERITY_NUMBER_ERROR", "SEVERITY_NUMBER_FATAL", "SEVERITY_NUMBER_FATAL4"},
}

func (g *jsonGen) msg(m, depth int) {
	rows := append([]fld(nil), schema[m]...)
	if g.Intn(2) == 0 {
		g.Shuffle(len(rows), func(i, j int) { rows[i], rows[j] = rows[j], rows[i] })
	}
	first := true
	field := func(name string) {
		if !first {
			g.b.WriteByte(',')
		}
		first = false
		g.space()
		g.str(name)
		g.space()
		if !g.p(g.fault) {
			g.b.WriteByte(':')
		}
	}
	g.b.WriteByte('{')
	oneof := map[int]bool{}
	for _, f := range rows {
		deep := f.kind == kMSG && f.rep && m >= mExportTraceServiceRequest
		start := g.b.Len()
		switch {
		case m == mProfilesDictionary:
		case f.num == 1000 && !g.p(g.noise):
			continue
		case f.oneof && (oneof[f.order] || g.Intn(3) == 0) && !g.p(g.noise):
			continue
		case (f.name == "KeyStrindex" && m == mKeyValue || f.name == "StringValueStrindex") && !g.p(g.noise):
			continue
		case !deep && !f.oneof && !g.p(g.full):
			continue
		}
		oneof[f.order] = f.oneof
		name := f.json
		if g.Intn(4) == 0 {
			name = f.alt
		}
		if g.p(g.noise / 8) {
			name = []string{strings.ToUpper(name), name + "x"}[g.Intn(2)]
		}
		field(name)
		if !f.rep {
			g.value(m, f, depth)
			g.budget -= g.b.Len() - start
			continue
		}
		g.space()
		g.b.WriteByte('[')
		if m == mProfilesDictionary {
			zero := `{}`
			if f.kind == kSTR {
				zero = `""`
			}
			g.b.WriteString(zero)
			for i := 1; i < g.tables; i++ {
				g.b.WriteByte(',')
				g.value(m, f, depth)
			}
		} else {
			for i := 0; g.budget > 0 && (g.p(g.repeat) || i == 0 && deep); i++ {
				if i > 0 {
					g.b.WriteByte(',')
				}
				g.value(m, f, depth)
				g.budget -= g.b.Len() - start
				start = g.b.Len()
			}
		}
		g.b.WriteByte(']')
	}
	for g.p(g.noise) {
		field([]string{"unknown", "extra_field", "a\"b"}[g.Intn(3)])
		g.space()
		g.any(0)
	}
	g.b.WriteByte('}')
}

func (g *jsonGen) request(sig int) []byte {
	if sig != 3 {
		g.tables = -1
	}
	g.msg(mExportTraceServiceRequest+sig, 0)
	return []byte(g.b.String())
}

// mutateJSON changes the text at a few places, mostly with pieces of JSON.
func mutateJSON(r *rand.Rand, p []byte) []byte {
	mutations++
	pieces := []string{"{", "}", "[", "]", ",", ":", "\"", "\\", "null", "true", "false", "0", "1", "-", ".", "e", "\\u00", "\\ud83d", " ", "\n", "\x00", "\xff",
		"{}", "[]", "\"\"", "\"a\":1,", "{\"a\":[1,{\"b\":null}]}", "123456789012345678901234567890"}
	b := append([]byte(nil), p...)
	for n := 1 + r.Intn(2); n > 0 && len(b) > 0; n-- {
		i := r.Intn(len(b))
		switch r.Intn(5) {
		case 0:
			b = b[:i]
		case 1:
			b[i] = byte(r.Intn(128))
		case 2:
			j := i + r.Intn(min(len(b)-i, 12)) + 1
			b = append(b[:i], b[j:]...)
		default:
			b = append(b[:i:i], append([]byte(pieces[r.Intn(len(pieces))]), b[i:]...)...)
		}
	}
	return b
}

// jsonEdges lists hand-written documents around the reader's special cases.
func jsonEdges(sig int) (out [][]byte) {
	name := []string{"resourceSpans", "resourceMetrics", "resourceLogs", "resourceProfiles"}[sig]
	for _, s := range []string{"", " ", "null", "nul", "n", "{", "{}", "{ }", "[]", "\"\"", "0", "{\"", "{\"a", "{\"a\"", "{\"a\":", "{\"a\":1", "{\"a\":1,", "{\"a\":1}", "{}x", "{} {}",
		"{\"\":1}", "{\"\":1,\"a\":2}", "{null:1}", "{\"a\":1,null:2}", "{a:1}", "{\"a\" 1}", "{\"a\":1 \"b\":2}", "{,}", "\xef\xbb\xbf{}", "{\"a\":\"\\", "{\"a\":\"\\u", "{\"a\":\"\\ud83d", "{\"a\":\"\\ud83d\\", "{\"a\":\"\\ud83d\\u"} {
		out = append(out, []byte(s))
	}
	for _, v := range []string{"null", "[null]", "[]", "{}", "1", "\"x\"", "[{}]", "[{},{}]", "[{}{}]", "[", "[{", "[{}", "[{},", "[,{}]", "[{},]", "[1]", "[{\"resource\":null}]", "[{\"resource\":[]}]",
		"[{\"schemaUrl\":null}]", "[{\"schemaUrl\":1}]", "[{\"schema_url\":\"a\",\"schemaUrl\":\"b\"}]", "[{\"schemaUrl\":\"a\",\"schemaUrl\":null}]"} {
		out = append(out, []byte("{\""+name+"\":"+v+"}"))
	}
	for _, v := range numbers {
		out = append(out, []byte("{\"x\":"+v+"}"), []byte("{\"x\":-"+v+",\"y\":1}"), []byte("{\"x\":["+v+"\r]}"), []byte("{\"x\":"+v))
		for _, f := range []string{"intValue", "doubleValue", "stringValueStrindex"} {
			for _, q := range []string{v, "\"" + v + "\""} {
				out = append(out, []byte("{\""+name+"\":[{\"resource\":{\"attributes\":[{\"key\":\"k\",\"value\":{\""+f+"\":"+q+"}}]}}]}"))
			}
		}
		out = append(out, []byte("{\""+name+"\":[{\"resource\":{\"droppedAttributesCount\":"+v+"}}]}"), []byte("{\""+name+"\":[{\"resource\":{\"droppedAttributesCount\":\""+v+"\"}}]}"))
	}
	for d := 1; d < 97; d++ {
		out = append(out, []byte("{\""+name+"\":[{\"resource\":{\"attributes\":[{\"key\":\"k\",\"value\":"+strings.Repeat("{\"arrayValue\":{\"values\":[", d/2)+
			"{\"intValue\":\"1\"}"+strings.Repeat("]}}", d/2)+"}]}}]}"))
	}
	for _, d := range []int{9998, 9999, 10000, 10001} {
		out = append(out, []byte("{\"x\":"+strings.Repeat("[", d)+strings.Repeat("]", d)+"}"), []byte("{\"x\":"+strings.Repeat("{\"a\":", d)+"1"+strings.Repeat("}", d)+"}"))
	}
	return out
}
