package main

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"hash/fnv"
	"math"
	"math/rand/v2"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
)

type gen struct{ *rand.Rand }

func (g gen) pick(s []string) string { return s[g.IntN(len(s))] }

// chance is true once in n.
func (g gen) chance(n int) bool { return g.IntN(n) == 0 }

// generate derives n cases from the fixed corpus and from grammars, the same ones for a seed.
func generate(files []testCase, n int, seed uint64) []testCase {
	g := gen{rand.New(rand.NewPCG(seed, 0x9E3779B97F4A7C15))}
	sort.SliceStable(files, func(i, j int) bool {
		a, b := &files[i], &files[j]
		if a.group != b.group {
			return a.group < b.group
		}
		if a.name != b.name {
			return a.name < b.name
		}
		return bytes.Compare(a.data, b.data) < 0
	})
	out := make([]testCase, 0, n)
	for i := range n {
		c := testCase{name: strconv.Itoa(i)}
		switch k := i % 24; {
		case k < 7:
			c.group = "mutated"
			c.data = g.mutate(files[g.IntN(len(files))].data)
		case k < 11:
			c.group = "generated documents"
			c.data = g.document()
		case k < 13:
			c.group = "token soup"
			c.data = g.soup()
		case k < 15:
			c.group = "generated scalars"
			c.data = g.scalars()
		case k < 16:
			c.group = "encodings"
			c.data = g.encode()
		case k < 17:
			c.group = "mutated documents"
			c.data = g.mutate(g.document())
		case k < 20:
			c.group = "documents as keys"
			c.data = g.asKey()
		case k == 23:
			c.group = "long numbers"
			c.data = []byte("- " + g.longNumber() + "\n- " + g.longNumber() + "\n")
		default:
			c.group = "values"
			c.kind = kindValue
			c.value = g.value(0)
			var b bytes.Buffer
			encodeValue(&b, c.value)
			c.data = b.Bytes()
		}
		out = append(out, c)
	}
	return out
}

var fragments = []string{
	" ", "  ", "    ", "\n", "\n\n", "\r\n", "\r", "\t", ":", ": ", ":\n", "- ", "-", "--- ", "---\n", "...\n", "...",
	"? ", "?", "[", "]", "{", "}", ",", ", ", "#", " # c\n", "# c\n", "\n# c\n", "&a ", "&b ", "*a", "*b ", "*a : ",
	"!!str ", "!!int ", "!!float ", "!!null ", "!!bool ", "!!binary ", "!!timestamp ", "!!seq ", "!!map ", "!!merge ",
	"!foo ", "! ", "!<tag:yaml.org,2002:str> ", "!e!x ", "%TAG !e! tag:e,2000:\n", "%YAML 1.1\n", "%YAML 1.2\n",
	"<<: ", "<<", "<<: *a\n", "<<: [*a, *b]\n", "|", ">", "|\n", ">\n", "|-\n", ">+\n", "|2\n", ">1-\n", "|+ # c\n",
	"'", "\"", "''", "\\", "\\n", "\\x41", "\\u263a", "\\U0001f600", "\\", "a", "b: 1", "key: value\n", "- a\n", "  - b\n",
	"null", "~", "true", "0", "1", "0x1f", "1.5", ".5", "1e3", "2001-01-01", "\u0085", "\u2028", "\u2029", "\u00a0", "é",
	"\ufeff", "😀", "\x00", "\x01", "\x7f", "\xff", "\xc3", "%", "@", "`", "=", "|x", "a:b", "a: b: c", "a #b", "\"a\" b",
}

// longNumber is a number around or beyond the 800 digits Go's float parser keeps.
func (g gen) longNumber() string {
	run := func(n int) string {
		switch g.IntN(4) {
		case 0:
			return strings.Repeat("0", n)
		case 1:
			return strings.Repeat("9", n)
		default:
			b := make([]byte, n)
			for i := range b {
				b[i] = byte('0' + g.IntN(10))
			}
			return string(b)
		}
	}
	length := func() int {
		if g.chance(3) {
			return g.IntN(1200)
		}
		return 795 + g.IntN(12)
	}
	digits := g.pick([]string{"1", "5", "17", "9007199254740993", "25", "179769313486231580793", "4503599627370497", "0", "00"})
	digits += run(length())
	if g.chance(3) {
		digits += g.pick([]string{"1", "5", "0001", "50"})
	}
	at := len(digits)
	switch g.IntN(4) {
	case 0:
		at = g.IntN(len(digits) + 1)
		digits = digits[:at] + "." + digits[at:]
	case 1:
		at = 0
		digits = g.pick([]string{"0.", ".", "."}) + run(g.IntN(900)) + digits
	}
	if g.chance(12) {
		return digits
	}
	// Mostly exponents that bring the value back into range.
	exp := g.IntN(700) - 350 - at
	switch g.IntN(12) {
	case 0:
		exp = -at
	case 1:
		exp = g.IntN(300000) - 150000
	case 2:
		exp = 1 + g.IntN(20) - at
	}
	return g.pick([]string{"", "", "-", "+"}) + digits + g.pick([]string{"e", "E"}) + strconv.Itoa(exp)
}

// asKey puts a document where a map key goes. Go refuses it and prints what it built, which shows
// how values with failed parts come out.
func (g gen) asKey() []byte {
	src := g.document()
	if g.chance(2) {
		src = g.mutate(src)
	}
	return []byte("?\n  " + strings.ReplaceAll(strings.TrimSuffix(string(src), "\n"), "\n", "\n  ") + "\n: 1\n")
}

func (g gen) mutate(src []byte) []byte {
	// Most sources are far longer than a mutation needs.
	if len(src) > 600 && !g.chance(8) {
		lines := bytes.SplitAfter(src, []byte("\n"))
		from := g.IntN(len(lines))
		src = bytes.Join(lines[from:min(len(lines), from+1+g.IntN(25))], nil)
	}
	if len(src) > 6000 {
		src = src[:6000]
	}
	b := append([]byte(nil), src...)
	for range 1 + g.IntN(4) {
		at := g.IntN(len(b) + 1)
		end := min(len(b), at+g.IntN(12))
		switch g.IntN(9) {
		case 0, 1, 2:
			b = splice(b, at, at, []byte(g.pick(fragments)))
		case 3:
			b = splice(b, at, end, nil)
		case 4:
			b = splice(b, at, end, []byte(g.pick(fragments)))
		case 5:
			b = splice(b, at, at, append([]byte(nil), b[at:end]...))
		case 6:
			lines := bytes.SplitAfter(b, []byte("\n"))
			i, j := g.IntN(len(lines)), g.IntN(len(lines))
			lines[i], lines[j] = lines[j], lines[i]
			b = bytes.Join(lines, nil)
		case 7:
			if at < len(b) {
				b[at] ^= 1 << g.IntN(8)
			}
		case 8:
			// Changes one line's indentation.
			lines := bytes.SplitAfter(b, []byte("\n"))
			i := g.IntN(len(lines))
			if g.chance(2) {
				lines[i] = append([]byte(g.pick([]string{" ", "  ", "\t", "    "})), lines[i]...)
			} else {
				lines[i] = bytes.TrimPrefix(lines[i], []byte(" "))
			}
			b = bytes.Join(lines, nil)
		}
	}
	return b
}

func splice(b []byte, from, to int, with []byte) []byte {
	out := append([]byte(nil), b[:from]...)
	out = append(out, with...)
	return append(out, b[to:]...)
}

func (g gen) soup() []byte {
	var b []byte
	for range 1 + g.IntN(24) {
		b = append(b, g.pick(fragments)...)
	}
	return b
}

var words = []string{
	"a", "b", "c", "key", "value", "some words", "x y z", "receivers", "otlp", "http://host:4317/path", "a:b", "a#b",
	"${env:X}", "it's", "q\"q", "100ms", "5s", "é", "日本", "😀", "-a", "?b", ":c", "a-b_c.d", "x\\y", "50%", "a,b", "a]b",
}

var numbers = []string{
	"0", "-0", "+0", "1", "-1", "+1", "007", "08", "0x1F", "0X1f", "-0x1f", "0o17", "0O17", "0b101", "0B11", "0b12", "1_000",
	"_1", "1_", "1__0", "0x_1", "0_x1", "9223372036854775807", "9223372036854775808", "-9223372036854775808",
	"-9223372036854775809", "18446744073709551615", "18446744073709551616", "+18446744073709551615", "1.0", "1.", ".5", "-.5",
	"+.5", "._5", ".5_5", ".5_", "1e3", "1E3", "1e+3", "1e-3", "1.5e300", "1e309", "-1e309", "1e-400", "1e", "1e+", ".e1",
	"1.2.3", "0.1", "123456789.123456789", "1e21", "1e20", "123456789012345678901234567890", ".inf", "-.inf", "+.inf", ".Inf",
	".INF", ".iNF", ".nan", ".NaN", ".NAN", "-.nan", "inf", "nan", "NaN", "Infinity", "0.0", "-0.0", "00", "0x", "0b", "0o",
	"0.1e1_0", ".1e1_0", "1:30", "190:20:30", "190:20:30.15", "1,000", "0x1p4", "0x.8p1", "1e05", "4.9e-324", "2.2250738585072014e-308",
	"1.7976931348623157e308", "5e-324", "0.30000000000000004", "1_0.5", "1._5", "-", "+", "--1", "+-1", "0_7", "0-1",
}

var times = []string{
	"2001-12-14t21:59:43.10-05:00", "2001-12-15T02:59:43.1Z", "2001-12-14 21:59:43.10 -5", "2001-12-15 2:59:43.10", "2002-12-14",
	"2002-1-1", "2002-01-1", "2002-02-29", "2004-02-29", "2002-13-01", "2002-00-01", "2002-01-00", "2002-01-32", "0000-01-01",
	"9999-12-31", "10000-01-01", "2001-1-1T1:2:3Z", "2001-1-1T24:00:00Z", "2001-1-1T23:60:00Z", "2001-1-1T23:59:60Z",
	"2001-1-1T1:2:3", "2001-1-1T1:2Z", "2001-1-1T1:2:3+00:00", "2001-1-1T1:2:3-00:00", "2001-1-1T1:2:3+05:30", "2001-1-1T1:2:3+24:00",
	"2001-1-1T1:2:3+25:00", "2001-1-1T1:2:3+01:60", "2001-1-1T1:2:3+01:61", "2001-1-1T1:2:3.Z", "2001-1-1T1:2:3.123456789123Z",
	"2001-1-1T1:2:3,5Z", "2001-1-1 1:2:3,5", "2001-1-1   1:2:3", "2001-1-1 1:2:3 ", "2001-1-1 1:2:3Z", "2001-1-1t1:2:3z", "2001-1-1x",
	"2001-01-01T00:00:00+0100", "2001-01-01T00:00:00+1:00", "2001-011-1", "2001-1-011", "20010-1-1", "200-1-1", "1969-12-31T23:59:59.5Z",
	"0001-01-01T00:00:00+14:00", "2001-1-1T1:2:3.000Z", "2001-1-1T001:2:3Z",
}

var literals = []string{
	"null", "Null", "NULL", "nULL", "~", "~~", "true", "True", "TRUE", "tRUE", "false", "False", "FALSE", "yes", "Yes", "no", "on",
	"off", "y", "n", "Y", "N", "<<", "<", "<<<", "=", ".", "..", "...", "-", "--", "---", "?", "", "!!", "None", "aGVsbG8=", "aGVsbG8",
	"//79", "====", "a===", "YQ==", "YWI=", "YQ=", "YQ==YQ==",
}

func (g gen) plain() string {
	switch g.IntN(8) {
	case 0, 1:
		return g.pick(numbers)
	case 2:
		return g.pick(times)
	case 3:
		return g.pick(literals)
	case 4:
		return g.number()
	default:
		return g.pick(words)
	}
}

// number is random text that looks like a number.
func (g gen) number() string {
	if g.chance(3) {
		f := math.Float64frombits(g.Uint64())
		return strconv.FormatFloat(f, "eEfgG"[g.IntN(3)], g.IntN(20)-1, 64)
	}
	const chars = "0123456789000111+-._eExXoObBaAfF"
	var b strings.Builder
	for range 1 + g.IntN(9) {
		b.WriteByte(chars[g.IntN(len(chars))])
	}
	return b.String()
}

var tags = []string{
	"!!str", "!!int", "!!float", "!!bool", "!!null", "!!timestamp", "!!binary", "!!merge", "!!seq", "!!map", "!!set", "!foo", "!",
	"!<tag:yaml.org,2002:int>", "!<!!int>", "!<x>", "!!foo%21", "!%C0%80", "tag",
}

// scalars is a flat collection of odd scalars, tagged and quoted at random.
func (g gen) scalars() []byte {
	var b strings.Builder
	for i := range 1 + g.IntN(5) {
		s := g.plain()
		if g.chance(4) {
			s = g.pick(tags) + " " + s
		}
		switch g.IntN(12) {
		case 0:
			s = "'" + strings.ReplaceAll(s, "'", "''") + "'"
		case 1:
			s = strconv.Quote(s)
		}
		switch g.IntN(6) {
		case 0:
			fmt.Fprintf(&b, "%s: %d\n", s, i)
		case 1:
			fmt.Fprintf(&b, "? %s\n: %s\n", s, g.plain())
		case 2:
			fmt.Fprintf(&b, "{%s: %s}\n", s, g.plain())
		default:
			fmt.Fprintf(&b, "k%d: %s\n", i, s)
		}
	}
	if g.chance(3) {
		return []byte("- " + g.plain() + "\n- " + g.pick(tags) + " " + g.plain() + "\n- [" + g.plain() + ", " + g.plain() + "]\n")
	}
	return []byte(b.String())
}

// document is a random document that is mostly well formed.
func (g gen) document() []byte {
	d := &docGen{gen: g}
	if g.chance(6) {
		d.b.WriteString(g.pick([]string{"---\n", "--- ", "%YAML 1.1\n---\n", "%TAG !e! tag:e,2000:\n---\n", "# head\n", "\n\n", "\ufeff"}))
	}
	if g.chance(8) {
		d.flow(0)
		d.b.WriteByte('\n')
	} else {
		d.block(0, false)
	}
	if g.chance(10) {
		d.b.WriteString(g.pick([]string{"...\n", "---\nmore: 1\n", "---\n- [\n", "# tail\n", "...\n# x\n---\na\n", "  # tail"}))
	}
	s := d.b.String()
	if g.chance(12) {
		s = strings.ReplaceAll(s, "\n", g.pick([]string{"\r\n", "\r", "\u0085", "\u2028"}))
	}
	return []byte(s)
}

type docGen struct {
	gen
	b       strings.Builder
	anchors int
	depth   int
}

func (d *docGen) prop() {
	if d.chance(8) {
		fmt.Fprintf(&d.b, "&a%d ", d.anchors)
		d.anchors++
	}
	if d.chance(14) {
		d.b.WriteString(d.pick(tags) + " ")
	}
}

func (d *docGen) alias() string {
	if d.anchors == 0 || d.chance(12) {
		return "*a" + strconv.Itoa(d.IntN(3))
	}
	return "*a" + strconv.Itoa(d.IntN(d.anchors))
}

func (d *docGen) comment() {
	if d.chance(10) {
		d.b.WriteString(" # " + d.pick(words))
	}
}

func (d *docGen) commentLine(indent int) {
	if d.chance(9) {
		d.b.WriteString(strings.Repeat(" ", max(0, indent+d.IntN(5)-2)) + "# " + d.pick(words) + "\n")
	}
	if d.chance(14) {
		d.b.WriteString("\n")
	}
}

// block writes a block node at indent; inline means the cursor follows an indicator.
func (d *docGen) block(indent int, inline bool) {
	pad := strings.Repeat(" ", indent)
	d.depth++
	defer func() { d.depth-- }()
	kind := d.IntN(10)
	if d.depth > 5 {
		kind = 9
	}
	switch {
	case kind < 5: // mapping
		if inline {
			d.prop()
			d.b.WriteString("\n")
		}
		for i := range 1 + d.IntN(4) {
			d.commentLine(indent)
			d.b.WriteString(pad)
			switch {
			case d.chance(12):
				d.b.WriteString("<<: ")
				if d.chance(4) {
					d.b.WriteString("[" + d.alias() + ", " + d.alias() + "]\n")
				} else if d.chance(6) {
					d.b.WriteString("{z: 1, k0: 2}\n")
				} else {
					d.b.WriteString(d.alias() + "\n")
				}
				continue
			case d.chance(25):
				d.b.WriteString("? ")
				d.block(indent+2, true)
				d.b.WriteString(pad + ": ")
				d.block(indent+2, true)
				continue
			case d.chance(20):
				d.b.WriteString(d.alias() + " : ")
			case d.chance(5):
				d.prop()
				d.b.WriteString(d.plain() + ": ")
			default:
				d.b.WriteString("k" + strconv.Itoa(i) + ": ")
			}
			d.block(indent+1+d.IntN(4), true)
		}
	case kind < 7: // sequence
		if inline {
			d.prop()
			d.b.WriteString("\n")
			if d.chance(3) && indent > 0 {
				pad = strings.Repeat(" ", indent-1)
			}
		}
		for range 1 + d.IntN(4) {
			d.commentLine(indent)
			d.b.WriteString(pad + "- ")
			d.block(indent+2, true)
		}
	default:
		if !inline {
			d.b.WriteString(pad)
		}
		switch d.IntN(8) {
		case 0:
			d.blockScalar(indent)
			return
		case 1:
			d.flow(0)
		case 2:
			d.b.WriteString(d.alias())
		case 3:
			d.quoted(indent)
		case 4:
			if d.chance(3) {
				d.b.WriteString(d.plain() + "\n" + pad + " " + d.pick(words) + "\n\n" + pad + d.pick([]string{" ", "  ", "\t", ""}) + d.pick(words))
			}
		default:
			d.prop()
			d.b.WriteString(d.plain())
		}
		d.comment()
		d.b.WriteString("\n")
	}
}

func (d *docGen) blockScalar(indent int) {
	d.prop()
	d.b.WriteString(d.pick([]string{"|", ">", "|-", ">-", "|+", ">+", "|1", ">2", "|2-", ">+1"}))
	d.comment()
	d.b.WriteString("\n")
	for range d.IntN(6) {
		switch d.IntN(7) {
		case 0:
			d.b.WriteString("\n")
		case 1:
			d.b.WriteString(strings.Repeat(" ", d.IntN(indent+4)) + "\n")
		case 2:
			d.b.WriteString(strings.Repeat(" ", indent+1+d.IntN(3)) + "\t" + d.pick(words) + "\n")
		default:
			d.b.WriteString(strings.Repeat(" ", indent+2+d.IntN(8)/7) + d.pick(words) + d.pick([]string{"", "", " ", "\t"}) + "\n")
		}
	}
}

var escapes = []string{`\0`, `\a`, `\b`, `\t`, `\n`, `\v`, `\f`, `\r`, `\e`, `\ `, `\"`, `\/`, `\\`, `\N`, `\_`, `\L`, `\P`, `\x41`, `\u00e9`, `\U0001F600`, `\ud800`, `\q`, "\\\n  ", `\x4`}

func (d *docGen) quoted(indent int) {
	d.prop()
	pad := strings.Repeat(" ", indent)
	parts := []string{" ", "  ", "\n" + pad, "\n\n" + pad, " \n " + pad, "\t", "\n" + pad + "\t"}
	if d.chance(2) {
		d.b.WriteString("'")
		for range d.IntN(5) {
			d.b.WriteString(strings.ReplaceAll(d.pick(words), "'", "''") + d.pick(parts))
		}
		d.b.WriteString("'")
		return
	}
	d.b.WriteString("\"")
	for range d.IntN(6) {
		if d.chance(3) {
			d.b.WriteString(d.pick(escapes))
		} else {
			d.b.WriteString(strings.NewReplacer(`"`, `\"`, `\`, `\\`).Replace(d.pick(words)) + d.pick(parts))
		}
	}
	d.b.WriteString("\"")
}

func (d *docGen) flow(depth int) {
	d.prop()
	space := func() string {
		return d.pick([]string{"", "", " ", " ", "  ", "\n ", " # c\n  ", "\t"})
	}
	k := d.IntN(6)
	if depth > 4 {
		k = 5
	}
	switch {
	case k < 2:
		d.b.WriteString("[" + space())
		for i := range d.IntN(4) {
			if i > 0 {
				d.b.WriteString("," + space())
			}
			if d.chance(6) {
				d.b.WriteString(d.pick([]string{"? a : ", "a: ", ": ", "? ", "\"q\":", "[x]: "}))
			}
			d.flow(depth + 1)
			d.b.WriteString(space())
		}
		if d.chance(8) {
			d.b.WriteString(",")
		}
		d.b.WriteString("]")
	case k < 4:
		d.b.WriteString("{" + space())
		for i := range d.IntN(4) {
			if i > 0 {
				d.b.WriteString("," + space())
			}
			switch d.IntN(9) {
			case 0:
				d.b.WriteString("? ")
				d.flow(depth + 1)
				d.b.WriteString(" : ")
			case 1:
				d.b.WriteString("\"q" + strconv.Itoa(i) + "\":")
			case 2:
				d.b.WriteString("<<: ")
			case 3:
				d.flow(depth + 1)
				d.b.WriteString(space() + ":" + space())
			case 4:
				d.b.WriteString("k" + strconv.Itoa(i))
				continue
			default:
				d.b.WriteString("k" + strconv.Itoa(i) + ": " + space())
			}
			d.flow(depth + 1)
			d.b.WriteString(space())
		}
		d.b.WriteString("}")
	case d.chance(5):
		d.b.WriteString(d.alias() + " ")
	case d.chance(4):
		d.quoted(1)
	default:
		d.b.WriteString(strings.NewReplacer(",", ";", "]", ")").Replace(d.plain()))
	}
}

// encode puts a document into another encoding, or breaks its encoding.
func (g gen) encode() []byte {
	src := g.document()
	for g.chance(3) {
		src = append(src, src...)
	}
	units := utf16.Encode([]rune(string(src)))
	var b []byte
	switch g.IntN(5) {
	case 0, 1:
		b = []byte{0xFF, 0xFE}
		for _, u := range units {
			b = append(b, byte(u), byte(u>>8))
		}
	case 2, 3:
		b = []byte{0xFE, 0xFF}
		for _, u := range units {
			b = append(b, byte(u>>8), byte(u))
		}
	default:
		b = append([]byte("\xef\xbb\xbf"), src...)
	}
	if g.chance(3) {
		b = b[:g.IntN(len(b)+1)]
	}
	if g.chance(4) && len(b) > 0 {
		b[g.IntN(len(b))] = byte(g.IntN(256))
	}
	if g.chance(5) {
		bad := []string{"\xff", "\xc0\x80", "\xed\xa0\x80", "\xf8", "\x80", "\xe2\x28", "\xf4\x90\x80\x80", "\x00\xd8", "\x00\xdc", "\x00\xd8\x41\x00", "\x01\x00"}
		at := g.IntN(len(b) + 1)
		b = splice(b, at, at, []byte(g.pick(bad)))
	}
	return b
}

// ---- Values for marshalling

var texts = []string{
	"", " ", "a", " a", "a ", "a b", "\n", "\n\n", "a\n", "a\nb", "a\n\nb\n", "\na", " a\nb", "a\n b", "a\nb ", "a \nb", "\ta\nb",
	"a\tb", "\t", "#", "a #b", "a#b", "a: b", "a:", ":a", "- a", "-", "--", "---", "--- a", "...", "?", "? a", "[", "]", "{a", "a]", ",a",
	"a, b", "&a", "*a", "!a", "|", "> a", "'", "''", "\"", "a'b", "a\"b", "'a", "%a", "@a", "`a", "\\", "a\\b", "\x00", "\x01", "\x7f",
	"\u0085", "a\u0085b", "\u2028", "a\u2028b\n", "\u00a0", "é", "日本\n語", "😀", "\ufeff", "\ufeffabc\n", "a\ufeff", "\ufffd", "\ufffe", "\r", "a\rb",
	"a\r\nb", "\x1b", "\xff", "a\xffb", "\xc3\x28\n", "yes", "No", "on", "OFF", "y", "N", "=", "<<", "~", "null", "a\n\n\n", "\n\n a\n",
	"x\n  y\n z\n", "a\n\tb\n", "0", "012", "1:20", "1:20:30.5", "0x1F", "1e3", ".5", "-.inf", "2001-01-01", "2001-01-01T00:00:00Z",
	"key with spaces", "http://a/b?c=d", "${env:FOO}", "a\n---\nb", "a\n...\n", "...a", "---a", "a:b", "a :b", "0b1", "0o7", "1_000", "-0", "+1",
}

func (g gen) text() string {
	switch g.IntN(10) {
	case 0, 1, 2, 3:
		return g.pick(texts)
	case 4:
		return g.plain()
	case 5:
		return g.pick(texts) + g.pick(texts)
	case 6:
		return strings.Repeat(g.pick(texts), 1+g.IntN(60))
	case 7:
		var b strings.Builder
		for range g.IntN(12) {
			b.WriteRune([]rune{rune(g.IntN(256)), rune(g.IntN(0x3000)), rune(g.IntN(0x10FFFF)), 'a', ' ', '\n'}[g.IntN(6)])
		}
		return b.String()
	case 8:
		b := make([]byte, g.IntN(90))
		for i := range b {
			b[i] = byte(g.IntN(256))
		}
		return string(b)
	default:
		return g.pick(words)
	}
}

var keys = []string{"a", "b", "a1", "a2", "a10", "a01", "a001", "A", "B", "_", "-", "a-b", "a_b", "a.b", "1", "2", "10", "02", "é", "z", "1a", "a1b", "a1b2", "٣", "٣٤"}

func (g gen) float() float64 {
	switch g.IntN(6) {
	case 0:
		return []float64{0, math.Copysign(0, -1), 1, -1, math.Inf(1), math.Inf(-1), math.NaN(), 1e6, 1e21, 1e-7, 0.1}[g.IntN(11)]
	case 1:
		return math.Float64frombits(g.Uint64())
	case 2:
		return float64(g.IntN(100000000)) / 1000
	default:
		return float64(g.IntN(2000) - 1000)
	}
}

func (g gen) leaf() any {
	switch g.IntN(14) {
	case 0:
		return nil
	case 1:
		return g.chance(2)
	case 2:
		return g.IntN(2000) - 1000
	case 3:
		return int(g.Uint64())
	case 4:
		return int64(g.Uint64())
	case 5:
		return g.Uint64()
	case 6:
		return g.float()
	case 7:
		return time.Duration(g.Uint64() >> g.IntN(64))
	case 8:
		t := time.Unix(g.Int64N(6e10)-3e10, int64(g.IntN(1e9))).UTC()
		if g.chance(3) {
			t = t.Truncate(time.Second)
		}
		if g.chance(3) {
			t = t.In(time.FixedZone("", (g.IntN(48)-24)*1800))
		} else if g.chance(3) {
			t = t.In(time.Local)
		}
		return t
	default:
		return g.text()
	}
}

func (g gen) value(depth int) any {
	if depth > 4 || !g.chance(3) && depth > 0 || g.chance(5) {
		return g.leaf()
	}
	switch g.IntN(12) {
	case 0:
		return []any(nil)
	case 1:
		if g.chance(2) {
			return map[any]any(nil)
		}
		return map[string]any(nil)
	case 2, 3, 4:
		out := make([]any, g.IntN(5))
		for i := range out {
			out[i] = g.value(depth + 1)
		}
		return out
	case 5:
		out := map[any]any{}
		for range g.IntN(5) {
			out[g.leaf()] = g.value(depth + 1)
		}
		return out
	default:
		out := map[string]any{}
		for range g.IntN(6) {
			k := g.pick(keys)
			if g.chance(5) {
				k = g.text()
			}
			out[k] = g.value(depth + 1)
		}
		return out
	}
}

// encodeValue writes a value for the peer, in dump form but with map entries in a scrambled order.
func encodeValue(b *bytes.Buffer, v any) {
	entry := func(k, e any) []byte {
		var one bytes.Buffer
		encodeValue(&one, k)
		encodeValue(&one, e)
		return one.Bytes()
	}
	var entries [][]byte
	switch v := v.(type) {
	case []any:
		if v == nil {
			dump(b, v)
			return
		}
		b.WriteByte('[')
		for _, e := range v {
			encodeValue(b, e)
		}
		b.WriteByte(']')
		return
	case map[string]any:
		if v == nil {
			dump(b, v)
			return
		}
		b.WriteByte('{')
		for k, e := range v {
			entries = append(entries, entry(k, e))
		}
	case map[any]any:
		if v == nil {
			dump(b, v)
			return
		}
		b.WriteByte('<')
		for k, e := range v {
			entries = append(entries, entry(k, e))
		}
	default:
		dump(b, v)
		return
	}
	sum := func(b []byte) uint64 {
		h := fnv.New64a()
		h.Write(b)
		return h.Sum64()
	}
	sort.Slice(entries, func(i, j int) bool { return sum(entries[i]) < sum(entries[j]) })
	for _, e := range entries {
		b.Write(e)
	}
	b.WriteByte('}')
}

// edgeCases are inputs too big or too regular to keep as files.
func edgeCases() []testCase {
	var out []testCase
	add := func(name, data string) {
		out = append(out, testCase{group: "edge", name: name, data: []byte(data)})
	}
	for _, n := range []int{9999, 10000, 10001} {
		add(fmt.Sprintf("flow seq depth %d", n), strings.Repeat("[", n)+strings.Repeat("]", n))
		add(fmt.Sprintf("flow map depth %d", n), strings.Repeat("{a: ", n)+strings.Repeat("}", n))
		add(fmt.Sprintf("block seq depth %d", n), strings.Repeat("- ", n)+"a")
		add(fmt.Sprintf("unclosed flow %d", n), strings.Repeat("[", n))
	}
	var nested strings.Builder
	for i := range 1500 {
		nested.WriteString(strings.Repeat(" ", i) + "a:\n")
	}
	add("block map depth 1500", nested.String())
	add("flow inside block depth", strings.Repeat("- ", 9000)+strings.Repeat("[", 9000)+strings.Repeat("]", 9000))

	// Reader chunks are 512 bytes, so failures and long tokens get placed around their edges.
	for _, n := range []int{505, 509, 510, 511, 512, 513, 1020, 1023, 1024, 1025, 1535, 1536, 1537, 2048} {
		pad := strings.Repeat("x", n)
		add(fmt.Sprintf("bad byte after %d", n), pad+"\xff")
		add(fmt.Sprintf("control after %d", n), "a: "+pad+"\n\x01")
		add(fmt.Sprintf("error before bad byte %d", n), "a: b: c\n#"+pad+"\xff")
		add(fmt.Sprintf("rune across %d", n), pad+"é😀日\n")
		add(fmt.Sprintf("comment %d", n), "a: 1 #"+pad+"\n#"+pad+"\nb: 2\n")
		add(fmt.Sprintf("comment then bad %d", n), "a: 1 #"+pad+"\xff\nb: 2\n")
		add(fmt.Sprintf("blank run %d", n), "a: 1"+strings.Repeat(" ", n)+"#c\nb: 2")
		add(fmt.Sprintf("newlines %d", n), "a: 1\n"+strings.Repeat("\n", n)+"b: 2")
		add(fmt.Sprintf("comment before newlines %d", n), "a: 1\n#c\n"+strings.Repeat("\n", n)+"b: 2")
		add(fmt.Sprintf("anchor colons %d", n), "a: &x"+strings.Repeat(":", n)+"y 1\nb: *x"+strings.Repeat(":", n)+"y")
		add(fmt.Sprintf("anchor colons end %d", n), "a: &x"+strings.Repeat(":", n)+" 1\n")
		add(fmt.Sprintf("quoted %d", n), "\""+pad+"\\n"+pad+"\": '"+pad+"'")
		add(fmt.Sprintf("long key %d", n), pad+": 1\n? "+pad+"y\n: 2")
		add(fmt.Sprintf("separators %d", n), "a: 1\n#c\n"+strings.Repeat("\u2028", n/3)+"b: 2")
		add(fmt.Sprintf("bom inside %d", n), pad+"\n\ufeffa: 1\n")
		add(fmt.Sprintf("literal %d", n), "a: |\n  "+pad+"\n   \n  "+pad+"\n\n")
	}

	var laughs strings.Builder
	laughs.WriteString("a0: &a0 [x, x, x, x, x, x, x, x, x, x]\n")
	for i := 1; i < 12; i++ {
		fmt.Fprintf(&laughs, "a%d: &a%d [%s]\n", i, i, strings.TrimSuffix(strings.Repeat(fmt.Sprintf("*a%d, ", i-1), 10), ", "))
		if i == 3 || i == 4 || i > 9 {
			add(fmt.Sprintf("billion laughs %d", i), laughs.String())
		}
	}
	for _, n := range []int{50, 100, 101, 500, 990, 2000} {
		add(fmt.Sprintf("aliases %d", n), "a: &a x\nb: ["+strings.Repeat("*a, ", n)+"]\n")
		add(fmt.Sprintf("alias of seq %d", n), "a: &a [1, 2, 3, 4, 5, 6, 7, 8, 9]\nb: ["+strings.Repeat("*a, ", n)+"]\n")
		var chain strings.Builder
		chain.WriteString("m0: &m0 {k0: 0}\n")
		for i := 1; i < n; i++ {
			fmt.Fprintf(&chain, "m%d: &m%d {<<: *m%d, k%d: %d}\n", i, i, i-1, i, i)
		}
		add(fmt.Sprintf("merge chain %d", n), chain.String())
		var nest strings.Builder
		nest.WriteString("m0: &m0 [0]\n")
		for i := 1; i < n; i++ {
			fmt.Fprintf(&nest, "m%d: &m%d [*m%d]\n", i, i, i-1)
		}
		add(fmt.Sprintf("alias chain %d", n), nest.String())
	}
	add("padded alias ratio", "p: ["+strings.Repeat("0, ", 500000)+"]\na: &a ["+strings.Repeat("1, ", 1000)+"]\nb: ["+strings.Repeat("*a, ", 3000)+"]\n")
	add("padded alias ratio low", "p: ["+strings.Repeat("0, ", 500000)+"]\na: &a ["+strings.Repeat("1, ", 1000)+"]\nb: ["+strings.Repeat("*a, ", 300)+"]\n")

	// Every link nests the one before it, so the value gets far deeper than the parser allows a
	// document to be.
	for _, links := range []int{2, 4, 8} {
		var lists, maps strings.Builder
		lists.WriteString("- &a0 x\n")
		maps.WriteString("a0: &a0 x\n")
		for i := 1; i <= links; i++ {
			fmt.Fprintf(&lists, "- &a%d %s*a%d%s\n", i, strings.Repeat("[", 9990), i-1, strings.Repeat("]", 9990))
			fmt.Fprintf(&maps, "a%d: &a%d %s*a%d%s\n", i, i, strings.Repeat("{a: ", 9990), i-1, strings.Repeat("}", 9990))
		}
		add(fmt.Sprintf("deep lists through %d aliases", links), lists.String())
		add(fmt.Sprintf("deep maps through %d aliases", links), maps.String())
		out[len(out)-1].kind = kindLoadOnly
	}

	var wide, dup strings.Builder
	for i := range 3000 {
		fmt.Fprintf(&wide, "key%d: %d\n", i, i)
		fmt.Fprintf(&dup, "key%d: %d\n", i%2900, i)
	}
	add("wide map", wide.String())
	add("wide map with duplicates", dup.String())
	add("wide flow map", "{"+strings.ReplaceAll(wide.String(), "\n", ", ")+"}")
	add("long binary", "a: !!binary "+base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0, 200, 7}, 500)))
	for _, z := range []int{12000, 99998, 99999, 100000, 100001} {
		zeros := strings.Repeat("0", z)
		add(fmt.Sprintf("integer with exponent back %d", z), fmt.Sprintf("1%se-%d", zeros, z))
		add(fmt.Sprintf("odd integer with exponent back %d", z), fmt.Sprintf("3%se-%d", zeros, z))
		add(fmt.Sprintf("fraction with exponent forward %d", z), fmt.Sprintf("0.%s1e%d", zeros, z+1))
		add(fmt.Sprintf("padded exponent %d", z), fmt.Sprintf("1.%se%s5", zeros, zeros))
	}
	add("empty", "")
	return out
}
