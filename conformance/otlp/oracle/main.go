// Command oracle generates corpora for the otlp package, computes the expected result of every
// operation with the collector's own code, and compares it with what the Blood binary wrote.
//
//	oracle gen SEED COUNT FILE
//	oracle check CORPUS RESULTS [FAILDIR]
//	oracle show CASE RESULTS OP
//	oracle print-table
//	oracle bench DIR
package main

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"fmt"
	"math/rand"
	"os"
	"runtime"
	"sort"
	"strconv"
	"sync"
)

const (
	kindProto = iota
	kindJSON
	kindResponse
	kindResponseJSON
	kindStatus
	kindStatusJSON
	kindMerge
	kindStatusMsg
)

type testCase struct {
	kind, sig int
	param     uint32
	data      []byte
}

type result struct {
	op, status byte
	data       []byte
}

func writeCase(w *bufio.Writer, c testCase) {
	h := []byte{byte(c.kind), byte(c.sig)}
	h = binary.LittleEndian.AppendUint32(h, c.param)
	h = binary.LittleEndian.AppendUint32(h, uint32(len(c.data)))
	w.Write(h)
	w.Write(c.data)
}

func readCases(b []byte) (out []testCase) {
	for len(b) > 0 {
		n := binary.LittleEndian.Uint32(b[6:])
		out = append(out, testCase{int(b[0]), int(b[1]), binary.LittleEndian.Uint32(b[2:]), b[10 : 10+n : 10+n]})
		b = b[10+n:]
	}
	return out
}

func readResults(b []byte) (out [][]result) {
	var cur []result
	for len(b) > 0 {
		if b[0] == 0 {
			out = append(out, cur)
			cur = nil
			b = b[1:]
			continue
		}
		if len(b) < 6 {
			break
		}
		n := int(binary.LittleEndian.Uint32(b[2:]))
		if len(b) < 6+n {
			break
		}
		cur = append(cur, result{b[0], b[1], b[6 : 6+n]})
		b = b[6+n:]
	}
	return out
}

func check(corpus, results, dir string) int {
	cases := readCases(must(os.ReadFile(corpus)))
	got := readResults(must(os.ReadFile(results)))
	type tally struct{ pass, fail, rejected int }
	var mu sync.Mutex
	counts := map[string]*tally{}
	shown := map[string]int{}
	var wg sync.WaitGroup
	next := make(chan int, len(cases))
	for i := range cases {
		next <- i
	}
	close(next)
	for range runtime.GOMAXPROCS(0) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range next {
				if s := os.Getenv("SIG"); s != "" && !bytes.Contains([]byte(s), []byte{byte(0x30 + cases[i].sig)}) {
					continue
				}
				c := cases[i]
				var have []result
				if i < len(got) {
					have = got[i]
				}
				want := expect(c)
				mu.Lock()
				byOp := map[byte]result{}
				for _, h := range have {
					byOp[h.op] = h
				}
				for _, w := range want {
					name := opNames[w.op]
					t := counts[name]
					if t == nil {
						t = &tally{}
						counts[name] = t
					}
					if w.status != 0 {
						t.rejected++
					}
					h, ok := byOp[w.op]
					if ok && h.status == w.status && same(w, h.data) {
						t.pass++
						continue
					}
					t.fail++
					if shown[name] < 4 {
						shown[name]++
						fmt.Printf("FAIL %s case %d kind %d sig %d param %d input %d bytes\n  want %d %s\n  have %d(op %d) %s\n", name, i, c.kind, c.sig, c.param, len(c.data), w.status, clip(w.data, h.data), h.status, h.op, clip(h.data, w.data))
						if dir != "" {
							f := must(os.Create(fmt.Sprintf("%s/%s-%d.case", dir, name, i)))
							bw := bufio.NewWriter(f)
							writeCase(bw, c)
							bw.Flush()
							f.Close()
						}
					}
				}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	names := make([]string, 0, len(counts))
	for n := range counts {
		names = append(names, n)
	}
	sort.Strings(names)
	if os.Getenv("SIG") != "" {
		fmt.Println("only sig", os.Getenv("SIG"))
	}
	failed := 0
	fmt.Printf("cases %d, answered %d\n", len(cases), len(got))
	for _, n := range names {
		fmt.Printf("%-22s pass %d fail %d (%d of them inputs Go rejects)\n", n, counts[n].pass, counts[n].fail, counts[n].rejected)
		failed += counts[n].fail
	}
	if len(got) != len(cases) {
		failed++
	}
	return failed
}

// clip shows the part of a around its first difference from b.
func clip(a, b []byte) string {
	i := 0
	for i < len(a) && i < len(b) && a[i] == b[i] {
		i++
	}
	lo := max(0, i-60)
	hi := min(len(a), i+100)
	return fmt.Sprintf("len %d diff at %d: %q", len(a), i, a[lo:hi])
}

func same(w result, have []byte) bool { return bytes.Equal(w.data, have) }

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func main() {
	switch os.Args[1] {
	case "gen":
		seed := must(strconv.ParseInt(os.Args[2], 10, 64))
		count := must(strconv.Atoi(os.Args[3]))
		f := must(os.Create(os.Args[4]))
		w := bufio.NewWriterSize(f, 1<<20)
		corpus(rand.New(rand.NewSource(seed)), count, seed == 0, func(c testCase) { writeCase(w, c) })
		if err := w.Flush(); err != nil {
			panic(err)
		}
		f.Close()
		fmt.Printf("mutated %d\n", mutations)
	case "check":
		dir := ""
		if len(os.Args) > 4 {
			dir = os.Args[4]
		}
		if check(os.Args[2], os.Args[3], dir) != 0 {
			os.Exit(1)
		}
	case "show":
		// Writes the wanted and the given result of one operation of a single-case corpus to files.
		op := must(strconv.Atoi(os.Args[4]))
		for _, w := range expect(readCases(must(os.ReadFile(os.Args[2])))[0]) {
			if int(w.op) == op {
				os.WriteFile("want", w.data, 0o644)
			}
		}
		for _, h := range readResults(must(os.ReadFile(os.Args[3])))[0] {
			if int(h.op) == op {
				os.WriteFile("have", h.data, 0o644)
			}
		}
	case "print-table":
		fmt.Print(printTable())
	case "bench":
		bench(os.Args[2])
	default:
		panic("unknown command " + os.Args[1])
	}
}
