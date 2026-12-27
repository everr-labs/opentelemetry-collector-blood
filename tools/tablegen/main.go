// Command tablegen writes the generated Blood sources of the config engine: the Unicode range
// tables behind Go's strconv.IsPrint and the `[^\pZ\pC\pS]` name pattern, and the reflected
// component schema as a text constant.
package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"unicode"
)

func ranges(name, doc string, in func(rune) bool) string {
	var b strings.Builder
	var pairs []string
	start := rune(-1)
	for r := rune(0); r <= unicode.MaxRune+1; r++ {
		ok := r <= unicode.MaxRune && in(r)
		if ok && start < 0 {
			start = r
		}
		if !ok && start >= 0 {
			pairs = append(pairs, fmt.Sprintf("0x%x, 0x%x", start, r-1))
			start = -1
		}
	}
	fmt.Fprintf(&b, "/// %s\n/// Inclusive `first, last` pairs in ascending order.\nconst %s: [u32; %d] = [\n", doc, name, 2*len(pairs))
	for i := 0; i < len(pairs); i += 6 {
		fmt.Fprintf(&b, "    %s,\n", strings.Join(pairs[i:min(i+6, len(pairs))], ", "))
	}
	b.WriteString("]\n")
	return b.String()
}

func main() {
	dir := os.Args[1]
	out := "namespace otelcol.conf\n\n" +
		ranges("PRINTABLE", "Code points Go's `strconv.IsPrint` accepts.", strconv.IsPrint) + "\n" +
		ranges("NAME_EXCLUDED", "Code points in the Unicode categories Z, C and S, which component names refuse.",
			func(r rune) bool { return unicode.In(r, unicode.Z, unicode.C, unicode.S) })
	check(os.WriteFile(dir+"/conf/tables.blood", []byte(out), 0o644))

	schema, err := os.ReadFile(dir + "/schema.txt")
	check(err)
	if strings.Contains(string(schema), "\"##") {
		panic("schema needs a longer raw string delimiter")
	}
	check(os.WriteFile(dir+"/conf/schema_text.blood", []byte(
		"namespace otelcol.conf\n\n/// `app/schema.txt`: every component's config types and defaults, reflected from the Go structs.\n"+
			"const SCHEMA_TEXT: str = r##\""+string(schema)+"\"##\n"), 0o644))
}

func check(err error) {
	if err != nil {
		panic(err)
	}
}
