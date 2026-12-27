package main

import (
	"bytes"
	"fmt"
	"hash/fnv"
	"math"
	"sort"
	"time"
	"unicode/utf8"
)

// dump writes the typed canonical form of a decoded value. Map entries are sorted by their
// encoding, because a Go map has no document order.
func dump(b *bytes.Buffer, v any) {
	switch v := v.(type) {
	case nil:
		b.WriteByte('n')
	case bool:
		fmt.Fprintf(b, "b%t;", v)
	case int:
		fmt.Fprintf(b, "i%d;", v)
	case int64:
		fmt.Fprintf(b, "I%d;", v)
	case uint64:
		fmt.Fprintf(b, "u%d;", v)
	case float64:
		if v != v {
			b.WriteString("fnan;")
		} else {
			fmt.Fprintf(b, "f%d;", math.Float64bits(v))
		}
	case string:
		k := 's'
		if !utf8.ValidString(v) {
			k = 'r'
		}
		fmt.Fprintf(b, "%c%d;%s", k, len(v), v)
	case time.Time:
		_, off := v.Zone()
		zone := 'F'
		switch v.Location() {
		case time.UTC:
			zone = 'U'
		case time.Local:
			zone = 'L'
		}
		fmt.Fprintf(b, "t%d;%d;%d;%c", v.Unix(), v.Nanosecond(), off, zone)
	case time.Duration:
		fmt.Fprintf(b, "d%d;", int64(v))
	case []any:
		if v == nil {
			b.WriteByte('N')
			return
		}
		b.WriteByte('[')
		for _, e := range v {
			dump(b, e)
		}
		b.WriteByte(']')
	case map[string]any:
		if v == nil {
			b.WriteByte('M')
			return
		}
		b.WriteByte('{')
		dumpEntries(b, v)
	case map[any]any:
		if v == nil {
			b.WriteByte('G')
			return
		}
		b.WriteByte('<')
		dumpEntries(b, v)
	default:
		panic(fmt.Sprintf("unexpected type %T", v))
	}
}

func dumpEntries[K comparable](b *bytes.Buffer, m map[K]any) {
	if len(m) == 1 {
		// Without a buffer per level, deep nesting stays linear.
		for k, e := range m {
			dump(b, k)
			dump(b, e)
		}
		b.WriteByte('}')
		return
	}
	entries := make([][]byte, 0, len(m))
	for k, e := range m {
		var one bytes.Buffer
		dump(&one, k)
		dump(&one, e)
		entries = append(entries, one.Bytes())
	}
	sort.Slice(entries, func(i, j int) bool { return bytes.Compare(entries[i], entries[j]) < 0 })
	for _, e := range entries {
		b.Write(e)
	}
	b.WriteByte('}')
}

// shrink replaces an oversized section by its length and FNV-1a hash.
func shrink(b []byte) []byte {
	if len(b) <= 1<<18 {
		return b
	}
	h := fnv.New64a()
	h.Write(b)
	return fmt.Appendf(nil, "#%d#%d", len(b), h.Sum64())
}
