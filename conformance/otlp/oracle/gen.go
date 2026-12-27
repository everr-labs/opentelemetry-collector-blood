package main

import (
	"cmp"
	"encoding/binary"
	"math"
	"math/rand"
	"slices"
	"strings"
)

type fld struct {
	num, wire, kind    int
	rep, always, oneof bool
	child, order       int
	name, json, alt    string
}

// gen writes random protobuf messages from the schema, without pdata, so that it can produce every
// encoding a foreign sender may use.
type gen struct {
	*rand.Rand
	budget int
	// noise is the chance of an unusual encoding at each opportunity.
	noise float64
	// fault is the chance of an invalid encoding at each opportunity.
	fault float64
	// badText is the chance of a string that is not UTF-8.
	badText float64
	// full is the chance that an optional field is present.
	full float64
	// repeat is the chance of one more element in a repeated field.
	repeat float64
	// ascending writes fields by number, as other protobuf libraries do, instead of in pdata's order.
	ascending bool
	// tables is the size of the profiles dictionary tables.
	tables int
}

func newGen(r *rand.Rand) *gen {
	g := &gen{Rand: r, budget: 200 + r.Intn(3000), full: []float64{0.1, 0.4, 0.7, 0.95}[r.Intn(4)],
		repeat: []float64{0.3, 0.5, 0.7}[r.Intn(3)], tables: 1 + r.Intn(5), ascending: r.Intn(2) == 0}
	switch r.Intn(4) {
	case 0:
	case 1:
		g.noise = 0.02
	case 2:
		g.noise = 0.2
	case 3:
		g.noise = 0.05
		g.fault = 0.001
	}
	if r.Intn(5) == 0 {
		g.badText = 0.2
	}
	return g
}

func (g *gen) p(x float64) bool { return x > 0 && g.Float64() < x }

func (g *gen) varint(b []byte, v uint64) []byte {
	if g.p(g.noise / 4) {
		b = binary.AppendUvarint(b, v)
		n := len(b)
		size := len(binary.AppendUvarint(nil, v))
		for i := g.Intn(3); i >= 0 && size < 10; i-- {
			b[n-1] |= 0x80
			b = append(b, 0)
			n++
			size++
		}
		if size == 10 && g.Intn(2) == 0 {
			b[n-1] |= byte(g.Intn(64)) << 1
		}
		return b
	}
	if g.p(g.fault / 4) {
		return append(b, "\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\x01"[g.Intn(11):]...)
	}
	return binary.AppendUvarint(b, v)
}

func (g *gen) tag(b []byte, num, wire int) []byte { return g.varint(b, uint64(num)<<3|uint64(wire)) }

func (g *gen) bytes(b []byte, p []byte) []byte {
	n := uint64(len(p))
	if g.p(g.fault / 4) {
		n += uint64(g.Intn(5)) - 2
	}
	return append(g.varint(b, n), p...)
}

var words = []string{"", "a", "key", "service.name", "http.method", "GET", "span", "x\"y\\z", "<b>&amp;</b>", "tab\there",
	"line\nbreak\r", "\x00\x01\x1f\x7f", "caf\u00e9", "\u65e5\u672c\u8a9e", "\U0001F600", "\u2028\u2029", "\ufffd", "/v1/traces",
	"0", "-1", "true", "null", "NaN", " lead and trail ", "a:b,c{d}[e]"}

var bad = []string{"\xff", "a\xffb", "\xc3\x28", "\xe2\x82", "\xed\xa0\x80x", "\xf0\x28\x8c\xbc", "ok\xff\xfe\xfdok", "\xc0\x80", "\xf5\x80\x80\x80", "\x80"}

func (g *gen) text() string {
	if g.p(g.badText) {
		return bad[g.Intn(len(bad))]
	}
	switch g.Intn(12) {
	case 0:
		return strings.Repeat(words[g.Intn(len(words))]+"-", g.Intn(40))
	case 1:
		return words[g.Intn(len(words))] + words[g.Intn(len(words))]
	}
	return words[g.Intn(len(words))]
}

func (g *gen) uint(bits int) uint64 {
	switch g.Intn(8) {
	case 0:
		return 0
	case 1:
		return 1
	case 2:
		return uint64(g.Intn(128))
	case 3:
		return uint64(g.Intn(100000))
	case 4:
		return math.MaxUint64 >> (64 - bits)
	case 5:
		return 1 << (bits - 1)
	case 6:
		return 1<<(bits-1) - 1
	}
	return g.Uint64() >> (64 - bits)
}

func (g *gen) float() float64 {
	switch g.Intn(14) {
	case 0:
		return 0
	case 1:
		return math.Copysign(0, -1)
	case 2:
		return math.NaN()
	case 3:
		return math.Inf(1)
	case 4:
		return math.Inf(-1)
	case 5:
		return math.Float64frombits(g.Uint64())
	case 6:
		return float64(g.Intn(2000)-1000) / 8
	case 7:
		return g.NormFloat64() * math.Pow(10, float64(g.Intn(50)-25))
	case 8:
		return []float64{1e21, 1e20, 999999999999999999999, 1e-6, 1e-7, 9.99e-7, 5e-324, math.MaxFloat64, 0.1, 1e-5, 1e22, 123456789}[g.Intn(12)]
	}
	return float64(g.Intn(200) - 20)
}

func (g *gen) nanos() uint64 {
	switch g.Intn(8) {
	case 0:
		return 0
	case 1:
		return g.Uint64()
	case 2:
		return uint64(g.Intn(3))
	case 3:
		return 1<<63 - uint64(g.Intn(3)) + 1
	}
	return 1581452772000000000 + uint64(g.Int63n(1e18))
}

func (g *gen) id(b []byte, size int) []byte {
	switch {
	case g.p(g.fault):
		size += g.Intn(5) - 2
	case g.Intn(8) == 0:
		size = 0
	case g.p(g.noise):
		return g.bytes(b, make([]byte, size))
	}
	p := make([]byte, size)
	g.Read(p)
	return g.bytes(b, p)
}

func isIndex(name string) bool {
	return strings.HasSuffix(name, "Strindex") || strings.HasSuffix(name, "Index") || strings.HasSuffix(name, "Indices")
}

// number encodes one value without its tag.
func (g *gen) number(b []byte, m int, f fld) []byte {
	switch f.kind {
	case kFIX64, kSFIX64:
		v := g.uint(64)
		if strings.Contains(f.name, "Nano") {
			v = g.nanos()
		}
		return binary.LittleEndian.AppendUint64(b, v)
	case kDOUBLE:
		return binary.LittleEndian.AppendUint64(b, math.Float64bits(g.float()))
	case kFIX32:
		return binary.LittleEndian.AppendUint32(b, uint32(g.uint(32)))
	case kBOOL:
		v := uint64(g.Intn(2))
		if g.p(g.noise) {
			v = g.uint(64)
		}
		return g.varint(b, v)
	case kENUM:
		v := uint64(g.Intn(6))
		switch {
		case g.p(g.noise):
			v = g.uint(64)
		case strings.HasPrefix(f.name, "Severity"):
			v = uint64(g.Intn(27))
		case g.Intn(12) == 0:
			v = uint64(int64(int32(g.uint(32))))
		}
		return g.varint(b, v)
	case kU32, kSINT32:
		v := g.uint(32)
		if f.name == "Scale" && g.Intn(4) != 0 {
			v = uint64(g.Intn(16))
		}
		if g.p(g.noise) {
			v = g.uint(64)
		}
		return g.varint(b, v)
	case kI32:
		if isIndex(f.name) && !g.p(g.fault) {
			if m <= mKeyValue && g.tables < 0 {
				return g.varint(b, 0)
			}
			n := g.tables
			if n < 1 {
				n = 1
			}
			return g.varint(b, uint64(g.Intn(n)))
		}
		v := uint64(int64(int32(g.uint(32))))
		if g.p(g.noise) {
			v = g.uint(64)
		}
		return g.varint(b, v)
	}
	return g.varint(b, g.uint(64))
}

func (g *gen) unknown(b []byte, depth int) []byte {
	num := 17 + g.Intn(40)
	switch g.Intn(6) {
	case 0:
		num = 1000 + g.Intn(3)
	case 1:
		num = 1 + g.Intn(1<<29-1)
	}
	wire := []int{0, 1, 2, 3, 5}[g.Intn(5)]
	if g.p(g.fault * 10) {
		wire = 4 + g.Intn(4)
	}
	b = g.tag(b, num, wire)
	switch wire {
	case 0:
		b = g.varint(b, g.uint(64))
	case 1:
		b = binary.LittleEndian.AppendUint64(b, g.Uint64())
	case 5:
		b = binary.LittleEndian.AppendUint32(b, g.Uint32())
	case 2:
		b = g.bytes(b, []byte(g.text()))
	case 3:
		// pdata rejects a group with plain fields in it, so those are rare.
		for g.Intn(3) == 0 && depth < 5 {
			if g.p(g.fault * 10) {
				b = g.unknown(b, depth+1)
				continue
			}
			b = g.tag(g.tag(b, 20, 3), 21, 4)
		}
		if !g.p(g.fault * 10) {
			b = g.tag(b, num, 4)
		}
	}
	return b
}

func (g *gen) field(b []byte, m int, f fld, depth int) []byte {
	if g.p(g.fault) {
		wire := g.Intn(8)
		return g.tag(b, f.num, wire)
	}
	if f.kind >= kFIX64 && f.rep && !g.p(g.noise) {
		var p []byte
		for g.p(g.repeat) {
			p = g.number(p, m, f)
		}
		if p == nil && g.noise == 0 {
			return b
		}
		if g.p(g.fault) {
			p = append(p, 0x80)
		}
		return g.bytes(g.tag(b, f.num, 2), p)
	}
	b = g.tag(b, f.num, f.wire)
	switch f.kind {
	case kMSG:
		return g.bytes(b, g.msg(f.child, depth+1))
	case kSTR:
		return g.bytes(b, []byte(g.text()))
	case kBYTES:
		p := make([]byte, g.Intn(12))
		g.Read(p)
		return g.bytes(b, p)
	case kID16, kIDP:
		return g.id(b, 16)
	case kID8:
		return g.id(b, 8)
	}
	return g.number(b, m, f)
}

func (g *gen) msg(m, depth int) []byte {
	if m == mProfilesDictionary && !g.p(g.fault*10) {
		return g.dictionary(depth)
	}
	var parts [][]byte
	add := func(p []byte) {
		if len(p) > 0 {
			g.budget -= len(p)
			parts = append(parts, p)
		}
	}
	rows := schema[m]
	oneof := map[int]int{}
	for i, f := range rows {
		if f.oneof {
			if _, ok := oneof[f.order]; !ok || g.Intn(i+1) == 0 {
				oneof[f.order] = i
			}
		}
	}
	for i, f := range rows {
		switch {
		case f.num == 1000:
			if !g.p(g.noise) {
				continue
			}
		case f.oneof:
			if oneof[f.order] != i && !g.p(g.noise) {
				continue
			}
			if f.name == "StringValueStrindex" && !g.p(g.noise) && g.tables < 2 {
				continue
			}
			if g.Intn(12) == 0 {
				continue
			}
		case f.always:
			if g.noise > 0 && g.Intn(4) == 0 {
				continue
			}
		case f.name == "KeyStrindex" && m == mKeyValue:
			if !g.p(g.noise) {
				continue
			}
		case f.kind == kMSG && f.rep && m >= mExportTraceServiceRequest:
			// Containers are rarely empty so that the item levels are reached.
			if g.Intn(10) == 0 {
				continue
			}
			add(g.field(nil, m, f, depth))
		case !g.p(g.full):
			continue
		}
		add(g.field(nil, m, f, depth))
		for f.rep && f.kind <= kBYTES && g.budget > 0 && g.p(g.repeat) {
			add(g.field(nil, m, f, depth))
		}
		if !f.rep && g.p(g.noise/2) {
			add(g.field(nil, m, f, depth))
		}
		if f.kind >= kFIX64 && f.rep && g.p(g.noise) {
			add(g.field(nil, m, f, depth))
		}
	}
	if g.ascending {
		slices.SortStableFunc(parts, func(a, b []byte) int {
			x, _ := binary.Uvarint(a)
			y, _ := binary.Uvarint(b)
			return cmp.Compare(x>>3, y>>3)
		})
	}
	if g.p(g.noise * 2) {
		g.Shuffle(len(parts), func(i, j int) { parts[i], parts[j] = parts[j], parts[i] })
	}
	if g.p(g.noise) {
		// Mostly before other fields, because pdata rejects a group that ends its message.
		i := g.Intn(len(parts) + 1)
		if i == len(parts) && !g.p(g.fault*10) {
			i = 0
		}
		u := g.unknown(nil, 0)
		if len(parts) == 0 && u[len(u)-1]&7 == 4 {
			u = nil
		}
		parts = slices.Insert(parts, i, u)
	}
	var b []byte
	for _, p := range parts {
		b = append(b, p...)
	}
	return b
}

// dictionary writes tables of g.tables entries whose first entry is zero, as pdata requires.
func (g *gen) dictionary(depth int) []byte {
	var b []byte
	for _, f := range schema[mProfilesDictionary] {
		for i := 0; i < g.tables; i++ {
			switch {
			case i == 0 && f.kind == kSTR:
				b = append(g.tag(b, f.num, 2), 0)
			case i == 0 && f.child == mLink && g.noise == 0:
				b = append(g.tag(b, f.num, 2), 4, 0x0a, 0, 0x12, 0)
			case i == 0 && f.child == mKeyValueAndUnit && g.noise == 0:
				b = append(g.tag(b, f.num, 2), 2, 0x12, 0)
			case i == 0:
				b = append(g.tag(b, f.num, 2), 0)
			default:
				b = g.field(b, mProfilesDictionary, f, depth)
			}
		}
	}
	return b
}

// request writes a random request of a signal.
func (g *gen) request(sig int) []byte {
	if sig != 3 {
		g.tables = -1
	}
	b := g.msg(mExportTraceServiceRequest+sig, 0)
	if sig == 3 && g.noise == 0 && !strings.Contains(string(b), "\x12") {
		b = append(b, g.field(nil, mExportProfilesServiceRequest, schema[mExportProfilesServiceRequest][1], 0)...)
	}
	return b
}

// mutations counts the damaged inputs of a corpus.
var mutations int

// mutate changes a few bytes of p.
func mutate(r *rand.Rand, p []byte, other []byte) []byte {
	mutations++
	b := append([]byte(nil), p...)
	for n := 1 + r.Intn(3); n > 0; n-- {
		if len(b) == 0 {
			return append(b, byte(r.Intn(256)))
		}
		i := r.Intn(len(b))
		switch r.Intn(10) {
		case 0:
			b = b[:i]
		case 1:
			b[i] = byte(r.Intn(256))
		case 2:
			b[i] ^= 1 << r.Intn(8)
		case 3:
			b = append(b[:i], append([]byte{byte(r.Intn(256))}, b[i:]...)...)
		case 4:
			j := i + r.Intn(min(len(b)-i, 16)) + 1
			b = append(b[:i], b[j:]...)
		case 5:
			j := i + r.Intn(min(len(b)-i, 64)) + 1
			b = append(b[:j:j], append(append([]byte(nil), b[i:j]...), b[j:]...)...)
		case 6:
			if len(other) > 0 {
				j := r.Intn(len(other))
				k := j + r.Intn(min(len(other)-j, 64)) + 1
				b = append(b[:i:i], append(append([]byte(nil), other[j:k]...), b[i:]...)...)
			}
		case 7:
			b[i]++
		case 8:
			b[i]--
		case 9:
			b[i] = []byte{0, 0x7f, 0x80, 0xff, 0x0a, 0x12, 0x01, 0x08}[r.Intn(8)]
		}
	}
	return b
}
