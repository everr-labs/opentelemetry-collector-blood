package main

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

var (
	benchConns, benchStreams int
	benchTime                time.Duration
)

func serveGo(kind string, o []string) {
	t, err := startGo(kind, append(opts(o), "endpoint=127.0.0.1:0"))
	must(err)
	fmt.Println("ADDR " + t.addr)
	bufio.NewReader(os.Stdin).ReadString('\n')
	t.stop(1000)
}

// runBench drives the same echo load at each server, each in a process of its own, and reports
// the rate, the server's CPU time per call and latency.
func runBench(kind string) {
	self, err := os.Executable()
	must(err)
	for _, size := range []int{100, 4 << 10, 64 << 10, 1 << 20} {
		for _, who := range []string{"blood", "go"} {
			cmd := exec.Command(peerBin, "serve-"+kind, "endpoint=127.0.0.1:0")
			if who == "go" {
				cmd = exec.Command(self, "-serve", kind)
			}
			in, _ := cmd.StdinPipe()
			out, _ := cmd.StdoutPipe()
			cmd.Stderr = os.Stderr
			must(cmd.Start())
			line, err := bufio.NewReader(out).ReadString('\n')
			must(err)
			t := &target{addr: strings.TrimSpace(line)[5:], kind: kind}
			n, lat := load(t, kind, size)
			fmt.Fprintln(in, "stop 1000")
			cmd.Wait()
			cpu := cmd.ProcessState.UserTime() + cmd.ProcessState.SystemTime()
			slices.Sort(lat)
			fmt.Printf("%-4s %-5s %8d B  %9.0f calls/s  %7.2f us CPU/call  p50 %8s  p99 %8s\n", kind, who, size,
				float64(n)/benchTime.Seconds(), float64(cpu.Microseconds())/float64(n), lat[len(lat)/2].Round(time.Microsecond), lat[len(lat)*99/100].Round(time.Microsecond))
		}
	}
}

// benchClients has each client call the same Blood echo server from many threads and reports the
// rate and the client's CPU time per call.
func benchClients(kind string) {
	t, err := startBlood(kind, opts{"endpoint=127.0.0.1:0"})
	must(err)
	defer t.stop(1000)
	threads := 64
	for _, size := range []int{100, 4 << 10, 64 << 10, 1 << 20} {
		for _, blood := range []bool{true, false} {
			args := []string{"endpoint=" + t.addr, "insecure=true"}
			if kind == "http" {
				args = []string{"endpoint=http://" + t.addr, fmt.Sprintf("max_idle_per_host=%d", threads)}
			}
			p := startClient(&cenv{}, blood, kind, args)
			p.send("bench", fmt.Sprintf("threads=%d", threads), fmt.Sprintf("ms=%d", benchTime.Milliseconds()), fmt.Sprintf("size=%d", size))
			var n int64
			fmt.Sscanf(p.line(), "B %d", &n)
			p.close()
			cpu := p.cmd.ProcessState.UserTime() + p.cmd.ProcessState.SystemTime()
			fmt.Printf("%-4s client %-5s %8d B  %9.0f calls/s  %7.2f us CPU/call\n", kind, map[bool]string{true: "blood", false: "go"}[blood], size,
				float64(n)/benchTime.Seconds(), float64(cpu.Microseconds())/float64(max(n, 1)))
		}
	}
}

func load(t *target, kind string, size int) (int64, []time.Duration) {
	body := pattern(size)
	var n atomic.Int64
	var mu sync.Mutex
	var lat []time.Duration
	var wg sync.WaitGroup
	end := time.Now().Add(benchTime)
	worker := func(f func()) {
		defer wg.Done()
		var mine []time.Duration
		for {
			t0 := time.Now()
			if t0.After(end) {
				break
			}
			f()
			mine = append(mine, time.Since(t0))
			n.Add(1)
		}
		mu.Lock()
		lat = append(lat, mine...)
		mu.Unlock()
	}
	for range benchConns {
		if kind == "grpc" {
			cc := dialGrpc(t)
			defer cc.Close()
			for range benchStreams {
				wg.Add(1)
				go worker(func() {
					var out []byte
					must(cc.Invoke(context.Background(), unary, &body, &out))
				})
			}
			continue
		}
		tr := &http.Transport{MaxIdleConnsPerHost: 1}
		defer tr.CloseIdleConnections()
		c := &http.Client{Transport: tr}
		wg.Add(1)
		go worker(func() {
			r, err := c.Post("http://"+t.addr+"/v1/x", "application/x-protobuf", bytes.NewReader(body))
			must(err)
			io.Copy(io.Discard, r.Body)
			r.Body.Close()
		})
	}
	wg.Wait()
	return n.Load(), lat
}
