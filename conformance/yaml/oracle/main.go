// Command yamloracle runs yaml/v4 and the Blood yamlv4 package over the same inputs and compares
// every result byte for byte.
package main

import (
	"bytes"
	"encoding/binary"
	"flag"
	"fmt"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

func main() {
	collector := flag.String("collector", "", "collector source tree")
	yamlSrc := flag.String("yaml", "", "yaml/v4 source tree")
	suite := flag.String("suite", "", "yaml-test-suite data checkout")
	hand := flag.String("hand", "", "directory of hand-written cases")
	peer := flag.String("peer", "", "Blood peer binary")
	work := flag.String("work", "", "scratch directory")
	n := flag.Int("n", 40000, "generated cases")
	seed := flag.Uint64("seed", 1, "generator seed")
	show := flag.Int("show", 10, "mismatches to print")
	skip := flag.String("skip", "", "result section to leave out, for work in progress")
	only := flag.String("only", "", "run only groups with this prefix")
	flag.Parse()
	if time.Local.String() != "UTC" {
		fatal("run with TZ=UTC")
	}

	files := collect(*collector, *yamlSrc, *suite, *hand)
	cases := append(files, generate(files, *n, *seed)...)
	if *only != "" {
		kept := cases[:0]
		for _, c := range cases {
			if strings.HasPrefix(c.group, *only) {
				kept = append(kept, c)
			}
		}
		cases = kept
	}

	t0 := time.Now()
	want := runAllGo(cases)
	t1 := time.Now()
	got := runPeer(*peer, *work, cases)
	t2 := time.Now()
	fmt.Printf("%d cases; go %.1fs, blood %.1fs\n", len(cases), t1.Sub(t0).Seconds(), t2.Sub(t1).Seconds())
	for s, name := range sectionNames {
		if name == *skip {
			for i := range cases {
				want[i].sections[s], got[i][s] = nil, nil
			}
			fmt.Printf("NOT COMPARING %s\n", name)
		}
	}
	if !compare(cases, want, got, *work, *show) {
		os.Exit(1)
	}
}

func fatal(args ...any) {
	fmt.Fprintln(os.Stderr, args...)
	os.Exit(2)
}

// runPeer splits the cases over several peer processes. A process that dies is split further, so
// one trap costs one case.
func runPeer(peer, work string, cases []testCase) [][5][]byte {
	out := make([][5][]byte, len(cases))
	workers := runtime.NumCPU()
	type span struct{ from, to int }
	spans := make(chan span, len(cases)+workers)
	size := len(cases)/(workers*4) + 1
	for i := 0; i < len(cases); i += size {
		spans <- span{i, min(i+size, len(cases))}
	}
	close(spans)
	var wg sync.WaitGroup
	for w := range workers {
		wg.Go(func() {
			for s := range spans {
				runSpan(peer, filepath.Join(work, fmt.Sprintf("batch%d", w)), cases, out, s.from, s.to)
			}
		})
	}
	wg.Wait()
	return out
}

func runSpan(peer, base string, cases []testCase, out [][5][]byte, from, to int) {
	var in []byte
	for _, c := range cases[from:to] {
		in = append(in, c.kind)
		in = binary.LittleEndian.AppendUint32(in, uint32(len(c.data)))
		in = append(in, c.data...)
	}
	if err := os.WriteFile(base+".in", in, 0o644); err != nil {
		fatal(err)
	}
	os.Remove(base + ".out")
	msg, err := exec.Command(peer, base+".in", base+".out").CombinedOutput()
	if err != nil {
		if to-from == 1 {
			out[from][0] = fmt.Appendf(nil, "PEER DIED: %v: %s", err, bytes.TrimSpace(msg))
			return
		}
		mid := (from + to) / 2
		runSpan(peer, base, cases, out, from, mid)
		runSpan(peer, base, cases, out, mid, to)
		return
	}
	data, err := os.ReadFile(base + ".out")
	if err != nil {
		fatal(err)
	}
	for i := from; i < to; i++ {
		for s := range out[i] {
			n := binary.LittleEndian.Uint32(data)
			out[i][s] = append([]byte(nil), data[4:4+n]...)
			data = data[4+n:]
		}
	}
	if len(data) != 0 {
		fatal("trailing peer output")
	}
}

type tally struct{ total, same, differ, unstable, panicked int }

func compare(cases []testCase, want []result, got [][5][]byte, work string, show int) bool {
	groups := map[string]*tally{}
	all := &tally{}
	perSection := map[string]int{}
	fails := filepath.Join(work, "failures")
	os.RemoveAll(fails)
	os.MkdirAll(fails, 0o755)
	loaded, refused := 0, 0
	for i := range cases {
		c := &cases[i]
		g := groups[c.group]
		if g == nil {
			g = &tally{}
			groups[c.group] = g
		}
		g.total++
		all.total++
		if want[i].panicked != "" {
			g.panicked++
			all.panicked++
			fmt.Printf("go panicked on %s/%s: %s\n   blood says: %s\n", c.group, c.name, want[i].panicked, clip(got[i][0]))
			continue
		}
		if len(want[i].sections[0]) > 0 {
			refused++
		} else {
			loaded++
		}
		bad := ""
		varies := false
		for s := range want[i].sections {
			if bytes.Equal(want[i].sections[s], got[i][s]) {
				continue
			}
			if (s == 2 || s == 3) && len(want[i].sections[0]) == 0 && unstable(want[i].value, got[i][s], renders[s]) {
				varies = true
				continue
			}
			bad = sectionNames[s]
			break
		}
		switch {
		case bad != "":
			g.differ++
			all.differ++
			perSection[bad]++
			if all.differ <= 200 {
				report(fails, all.differ, c, want[i], got[i], bad, all.differ <= show)
			}
		case varies:
			g.unstable++
			all.unstable++
		default:
			g.same++
			all.same++
		}
	}
	names := make([]string, 0, len(groups))
	for name := range groups {
		names = append(names, name)
	}
	sort.Strings(names)
	fmt.Printf("%-22s %8s %8s %8s %10s %8s\n", "group", "cases", "same", "differ", "go varies", "go panic")
	for _, name := range append(names, "total") {
		t := groups[name]
		if name == "total" {
			t = all
		}
		fmt.Printf("%-22s %8d %8d %8d %10d %8d\n", name, t.total, t.same, t.differ, t.unstable, t.panicked)
	}
	fmt.Printf("go accepted %d and refused %d inputs\n", loaded, refused)
	if len(perSection) > 0 {
		fmt.Println("differences by first differing section:", perSection)
	}
	return all.differ == 0
}

var renders = map[int]func(any) []byte{2: marshal, 3: sprint}

// unstable reports whether Go itself prints the value in more than one way and got is one of
// them. Go sorts map keys from the order map iteration gives, which shows for keys without a
// total order: NaN, and for marshalling any two timestamps.
func unstable(v any, got []byte, render func(any) []byte) bool {
	rng := rand.New(rand.NewPCG(1, 1))
	seen := map[string]bool{}
	for i := range 4000 {
		seen[string(shrink(render(rebuild(v, rng))))] = true
		if i == 40 && len(seen) == 1 || len(seen) > 1 && seen[string(got)] {
			break
		}
	}
	return len(seen) > 1 && seen[string(got)]
}

// rebuild copies a value, filling its maps in a random order.
func rebuild(v any, rng *rand.Rand) any {
	switch v := v.(type) {
	case []any:
		if v == nil {
			return v
		}
		out := make([]any, len(v))
		for i, e := range v {
			out[i] = rebuild(e, rng)
		}
		return out
	case map[string]any:
		return refill(v, rng)
	case map[any]any:
		return refill(v, rng)
	}
	return v
}

func refill[K comparable](m map[K]any, rng *rand.Rand) map[K]any {
	if m == nil {
		return nil
	}
	type entry struct {
		key   K
		value any
	}
	var entries []entry
	for k, e := range m {
		entries = append(entries, entry{k, rebuild(e, rng)})
	}
	rng.Shuffle(len(entries), func(i, j int) { entries[i], entries[j] = entries[j], entries[i] })
	out := make(map[K]any, len(entries))
	for _, e := range entries {
		out[e.key] = e.value
	}
	return out
}

func clip(b []byte) string {
	if len(b) > 1200 {
		return fmt.Sprintf("%q... (%d bytes)", b[:1200], len(b))
	}
	return fmt.Sprintf("%q", b)
}

func report(dir string, n int, c *testCase, want result, got [5][]byte, section string, print bool) {
	var b bytes.Buffer
	fmt.Fprintf(&b, "%s/%s differs in %s\ninput: %s\n", c.group, c.name, section, clip(c.data))
	for s, name := range sectionNames {
		if !bytes.Equal(want.sections[s], got[s]) {
			fmt.Fprintf(&b, "  %-8s go:    %s\n  %-8s blood: %s\n", name, clip(want.sections[s]), "", clip(got[s]))
		}
	}
	os.WriteFile(filepath.Join(dir, fmt.Sprintf("%03d.txt", n)), b.Bytes(), 0o644)
	os.WriteFile(filepath.Join(dir, fmt.Sprintf("%03d.in", n)), c.data, 0o644)
	if print {
		fmt.Print(b.String())
	}
}
