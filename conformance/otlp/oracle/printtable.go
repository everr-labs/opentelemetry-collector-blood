package main

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

// printTable returns the Blood source of the code points at which strconv.IsPrint changes.
func printTable() string {
	var edges []string
	was := false
	for r := rune(0); r <= utf8.MaxRune+1; r++ {
		if is := r <= utf8.MaxRune && strconv.IsPrint(r); is != was {
			edges = append(edges, strconv.Itoa(int(r)))
			was = is
		}
	}
	var b strings.Builder
	b.WriteString("// Written by the conformance oracle (`oracle print-table`) from Go's strconv.IsPrint. Do not edit.\nnamespace otlp\n\n")
	b.WriteString("/// The code points at which strconv.IsPrint changes, starting from false.\n")
	fmt.Fprintf(&b, "priv const PRINT_EDGES: [u32; %d] = [\n", len(edges))
	for i := 0; i < len(edges); i += 12 {
		fmt.Fprintf(&b, "    %s,\n", strings.Join(edges[i:min(i+12, len(edges))], ", "))
	}
	b.WriteString("]\n")
	return b.String()
}
