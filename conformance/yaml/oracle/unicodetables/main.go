package main

import (
	"fmt"
	"strconv"
	"unicode"
)

func emit(name, doc string, from rune, f func(rune) bool) {
	var r []rune
	in := false
	for c := from; c <= unicode.MaxRune+1; c++ {
		ok := c <= unicode.MaxRune && f(c)
		if ok != in {
			r = append(r, c)
			in = ok
		}
	}
	fmt.Printf("/// %s\n/// Each even entry opens a run and the next one ends it, exclusive.\npriv const %s: [u32; %d] = [", doc, name, len(r))
	for i, c := range r {
		if i%12 == 0 {
			fmt.Print("\n    ")
		} else {
			fmt.Print(" ")
		}
		fmt.Printf("0x%X,", c)
	}
	fmt.Print("\n]\n\n")
}

func main() {
	fmt.Print("/// Unicode classes of the Go 1.26 standard library (Unicode " + unicode.Version + "), generated.\nnamespace yamlv4\n\n")
	emit("PRINTABLE_RUNS", "Code points above U+007F that `strconv.IsPrint` accepts.", 0x80, strconv.IsPrint)
	emit("LETTER_RUNS", "Code points above U+007F that `unicode.IsLetter` accepts.", 0x80, unicode.IsLetter)
	emit("DIGIT_RUNS", "Code points above U+007F that `unicode.IsDigit` accepts.", 0x80, unicode.IsDigit)
	emit("SPACE_RUNS", "Code points above U+007F that `unicode.IsSpace` accepts.", 0x80, unicode.IsSpace)
	fmt.Print(`priv fn in_runs(runs: [u32], c: u32) -> bool {
    let lo: u64 = 0
    let hi = runs.len()
    while lo < hi {
        let mid = lo + (hi - lo) / 2
        if runs[mid] <= c { lo = mid + 1 } else { hi = mid }
    }
    lo & 1 == 1
}

/// strconv.IsPrint
priv fn is_print(c: u32) -> bool { if c < 0x80 { c >= 0x20 && c < 0x7F } else { in_runs(PRINTABLE_RUNS, c) } }

/// unicode.IsLetter
priv fn is_letter(c: u32) -> bool {
    if c < 0x80 { (c | 0x20) >= 'a' && (c | 0x20) <= 'z' } else { in_runs(LETTER_RUNS, c) }
}

/// unicode.IsDigit
priv fn is_unicode_digit(c: u32) -> bool { if c < 0x80 { c >= '0' && c <= '9' } else { in_runs(DIGIT_RUNS, c) } }

/// unicode.IsSpace
priv fn is_space(c: u32) -> bool { if c < 0x80 { c == ' ' || c >= 9 && c <= 13 } else { in_runs(SPACE_RUNS, c) } }
`)
}
