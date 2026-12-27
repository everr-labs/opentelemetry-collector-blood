// Differential harness: every case runs against the Blood peer and against a Go server (or
// client) built from the collector's own config packages, and the outcomes must be equal.
package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

var peerBin string

// scase is a server case: run drives a server and returns everything observable.
type scase struct {
	name string
	kind string
	o    func() opts
	run  func(t *target) string
}

type outcome struct {
	name     string
	ok       bool
	got, exp string
	took     time.Duration
	raced    bool // Go gave this outcome only on a repeat
	again    func() outcome
}

var scases []scase

func add(name, kind string, o []string, run func(t *target) string) {
	scases = append(scases, scase{name, kind, func() opts { return o }, run})
}

func guard(f func() string) (s string) {
	defer func() {
		if e := recover(); e != nil {
			s = fmt.Sprint("panic: ", e)
		}
	}()
	done := make(chan string, 1)
	go func() {
		defer func() {
			if e := recover(); e != nil {
				done <- fmt.Sprint("panic: ", e)
			}
		}()
		done <- f()
	}()
	select {
	case s := <-done:
		return s
	case <-time.After(60 * time.Second):
		return "HARNESS TIMEOUT"
	}
}

func runServer(c scase) outcome {
	var res [2]string
	for i, start := range []func(string, opts) (*target, error){startBlood, startGo} {
		o := append(opts{"reactors=2", "workers=4"}, c.o()...)
		if o.get("endpoint") == "" {
			o = append(o, "endpoint=127.0.0.1:0")
		}
		t, err := start(c.kind, o)
		if err != nil {
			res[i] = "START ERROR " + sortList(err.Error())
			continue
		}
		res[i] = guard(func() string { return c.run(t) })
		if !strings.HasPrefix(c.name, "stop") {
			if s := t.stop(50); !strings.HasPrefix(s, "STOPPED") {
				res[i] += "\n" + s
			}
		}
	}
	return outcome{name: c.name, ok: res[0] == res[1], got: res[0], exp: res[1]}
}

// sortList orders the names in "Expected values are [a b c]", which Go prints in map order.
func sortList(s string) string {
	head, rest, ok := strings.Cut(s, "Expected values are [")
	if !ok {
		return s
	}
	list, tail, _ := strings.Cut(rest, "]")
	l := strings.Fields(list)
	sort.Strings(l)
	return head + "Expected values are [" + strings.Join(l, " ") + "]" + tail
}

func clip(s string) string {
	if len(s) > 2500 {
		return s[:2500] + "..."
	}
	return s
}

func diff(got, exp string) string {
	g, e := strings.Split(got, "\n"), strings.Split(exp, "\n")
	if len(g) < 3 && len(e) < 3 {
		return "  blood: " + clip(got) + "\n  go:    " + clip(exp)
	}
	var b strings.Builder
	n := max(len(g), len(e))
	shown := 0
	for i := 0; i < n && shown < 12; i++ {
		x, y := "<none>", "<none>"
		if i < len(g) {
			x = g[i]
		}
		if i < len(e) {
			y = e[i]
		}
		if x != y {
			shown++
			fmt.Fprintf(&b, "  line %d\n    blood: %s\n    go:    %s\n", i, clip(x), clip(y))
		}
	}
	return b.String()
}

// known lists the cases that differ for a reason given in the package's README. They run and are
// shown like the others, and are counted apart.
var known = map[string]string{
	"client/grpc/tls/no-ca":        "macOS words an untrusted certificate itself; this package uses OpenSSL to judge",
	"client/grpc/tls/https-scheme": "as client/grpc/tls/no-ca",
	"client/http/h2/idle-many":     "requests that arrive while the first connection is being made wait for it; Go dials one each",
}

// outlast repeats a damaged case that differs. grpc-go and net/http hand a call's end between
// goroutines, and which of two outcomes of a broken connection wins is now and then a race there.
// The case passes only if this side repeats itself to the letter and Go comes to agree with it.
func outlast(r *outcome, f func() outcome) {
	for range 4 {
		again := f()
		if again.got != r.got {
			return
		}
		if again.ok {
			r.ok, r.raced = true, true
			return
		}
	}
}

func main() {
	run := flag.String("run", "", "only cases matching this expression")
	par := flag.Int("p", 8, "cases at a time")
	times := flag.Int("times", 1, "how often to run each case")
	verbose := flag.Bool("v", false, "print outcomes")
	bench := flag.String("bench", "", "run the throughput comparison instead (grpc, http, client-grpc or client-http)")
	flag.IntVar(&benchConns, "conns", 32, "connections of the throughput comparison")
	flag.IntVar(&benchStreams, "streams", 16, "calls at a time on each gRPC connection")
	flag.DurationVar(&benchTime, "time", 3*time.Second, "length of each measurement")
	serve := flag.String("serve", "", "be the Go server of the throughput comparison (grpc or http)")
	flag.StringVar(&peerBin, "peer", os.Getenv("PEER"), "Blood peer binary")
	client := flag.String("client", "", "be the Go reference client (grpc or http)")
	flag.BoolVar(showSent, "sent", false, "print the damaged answers sent to clients")
	flag.Int64Var(seedBase, "seed", 0, "other damage for the mutated cases")
	flag.Parse()
	if *client != "" {
		clientMain(*client, flag.Args())
		return
	}
	if *serve != "" {
		serveGo(*serve, flag.Args())
		return
	}
	if peerBin == "" {
		fmt.Fprintln(os.Stderr, "set -peer or PEER to the built peer binary")
		os.Exit(2)
	}
	peerBin, _ = filepath.Abs(peerBin)
	dir, err := os.MkdirTemp("", "wire")
	must(err)
	defer os.RemoveAll(dir)
	makeCerts(dir)
	if *bench != "" {
		if kind, ok := strings.CutPrefix(*bench, "client-"); ok {
			benchClients(kind)
			return
		}
		runBench(*bench)
		return
	}
	grpcCases()
	rawCases()
	webCases()
	tlsCases()
	clientCases()
	mutatedCases()
	hangupCases()
	re := regexp.MustCompile(*run)
	var mu sync.Mutex
	var all []outcome
	var wg sync.WaitGroup
	sem := make(chan struct{}, *par)
	start := func(name string, f func() outcome) {
		if !re.MatchString(name) {
			return
		}
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer func() { <-sem; wg.Done() }()
			began := time.Now()
			r := f()
			if !r.ok && strings.Contains(name, "/mutated") {
				outlast(&r, f)
			}
			r.took, r.again = time.Since(began), f
			mu.Lock()
			all = append(all, r)
			mu.Unlock()
		}()
	}
	for range *times {
		for _, c := range scases {
			start(c.name, func() outcome { return runServer(c) })
		}
		for _, c := range ccases {
			start(c.name, func() outcome { return runClient(c) })
		}
	}
	wg.Wait()
	sort.Slice(all, func(i, j int) bool { return all[i].name < all[j].name })
	// Many cases wait for real timers, which a busy machine can upset. One that differs runs once more,
	// alone, and the first difference is shown all the same. A process that died has no second chance.
	repeated := 0
	for i := range all {
		r := &all[i]
		if r.ok || known[r.name] != "" || strings.Contains(r.got, "peer died") || strings.Contains(r.got, "ended early") || strings.Contains(r.got, "refused") {
			continue
		}
		fmt.Printf("AGAIN %s\n%s\n", r.name, diff(r.got, r.exp))
		repeated++
		*r = r.again()
	}
	pass, expected, raced := 0, 0, 0
	for _, r := range all {
		if r.raced {
			raced++
		}
		if why := known[r.name]; why != "" && !r.ok {
			expected++
			fmt.Printf("KNOWN %s: %s\n%s\n", r.name, why, diff(r.got, r.exp))
		} else if r.ok {
			pass++
			if *verbose {
				fmt.Printf("ok   %s\n  %s\n", r.name, clip(r.got))
			}
		} else {
			fmt.Printf("FAIL %s\n%s\n", r.name, diff(r.got, r.exp))
		}
	}
	if *verbose {
		sort.Slice(all, func(i, j int) bool { return all[i].took > all[j].took })
		for _, r := range all[:min(len(all), 15)] {
			fmt.Printf("took %v %s\n", r.took.Round(time.Millisecond), r.name)
		}
	}
	fmt.Printf("cases=%d pass=%d known=%d fail=%d raced=%d again=%d\n", len(all), pass, expected, len(all)-pass-expected, raced, repeated)
	if pass+expected != len(all) {
		os.RemoveAll(dir)
		os.Exit(1)
	}
}

var _ = exec.Command
