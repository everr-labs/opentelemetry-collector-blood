package main

import (
	"bufio"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ccase is a client case: the same script drives the Blood client and the Go reference client,
// each against its own fresh Go servers.
type ccase struct {
	name string
	run  func() outcome
}

var ccases []ccase

func runClient(c ccase) outcome { return c.run() }

// cenv is what one run of a client case works with.
type cenv struct {
	labels []string // address, label pairs in order of creation
	dir    string   // files of this run
	stops  []func()
	env    []string
}

// label gives an address a name that is the same in every run.
func (e *cenv) label(addr, name string) {
	e.labels = append(e.labels, addr, name)
	if _, port, err := net.SplitHostPort(addr); err == nil {
		e.labels = append(e.labels, ":"+port, ":<"+name+">")
	}
}

func (e *cenv) serve(kind string, o ...string) *target {
	if opts(o).get("endpoint") == "" {
		o = append(o, "endpoint=127.0.0.1:0")
	}
	t, err := startGo(kind, o)
	must(err)
	e.stops = append(e.stops, func() { t.stop(100) })
	e.label(t.addr, fmt.Sprintf("S%d", len(e.stops)))
	return t
}

// hangup is a connection whose end reaches the peer at once. Close alone waits for every copy of
// the socket, and a process that is being started holds one for a while.
type hangup struct{ *net.TCPConn }

func (h hangup) Close() error {
	h.CloseWrite()
	return h.TCPConn.Close()
}

// listen runs f on every connection to a new port. n counts connections from 0.
func (e *cenv) listen(f func(c net.Conn, n int)) string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	must(err)
	e.stops = append(e.stops, func() { l.Close() })
	e.label(l.Addr().String(), fmt.Sprintf("S%d", len(e.stops)))
	go func() {
		for n := 0; ; n++ {
			got, err := l.Accept()
			if err != nil {
				return
			}
			c := hangup{got.(*net.TCPConn)}
			go func() {
				defer c.Close()
				defer func() { recover() }()
				f(c, n)
			}()
		}
	}()
	return l.Addr().String()
}

// deadPort is an address nothing listens on.
func (e *cenv) deadPort() string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	must(err)
	a := l.Addr().String()
	l.Close()
	e.label(a, "DEAD")
	return a
}

var clock = regexp.MustCompile(`current time \S+ is`)
var localPort = regexp.MustCompile(`(127\.0\.0\.1|\[::1\]):\d+`)

func (e *cenv) scrub(s string) string {
	for i := 0; i+1 < len(e.labels); i += 2 {
		if e.labels[i][0] != ':' {
			s = strings.ReplaceAll(s, e.labels[i], e.labels[i+1])
		}
	}
	for i := 0; i+1 < len(e.labels); i += 2 {
		s = strings.ReplaceAll(s, e.labels[i], e.labels[i+1])
	}
	s = sortList(clock.ReplaceAllString(s, "current time NOW is"))
	return localPort.ReplaceAllString(s, "LOCAL")
}

// proc is a running client process.
type proc struct {
	e     *cenv
	cmd   *exec.Cmd
	in    io.WriteCloser
	out   *bufio.Reader
	first string
	over  bool
}

func unhx(s string) string {
	b, _ := hex.DecodeString(s)
	return string(b)
}

func startClient(e *cenv, blood bool, kind string, args []string) *proc {
	var cmd *exec.Cmd
	if blood {
		cmd = exec.Command(peerBin, append([]string{"client-" + kind}, args...)...)
	} else {
		self, _ := os.Executable()
		cmd = exec.Command(self, append([]string{"-client", kind, "--"}, args...)...)
	}
	cmd.Env = append(os.Environ(), e.env...)
	cmd.Stderr = os.Stderr
	p := &proc{e: e, cmd: cmd}
	p.in, _ = cmd.StdinPipe()
	o, _ := cmd.StdoutPipe()
	p.out = bufio.NewReaderSize(o, 1<<20)
	must(cmd.Start())
	line := p.line()
	verb, rest, _ := strings.Cut(line, " ")
	if verb != "READY" {
		p.first = verb + " " + e.scrub(unhx(rest))
		p.over = true
	}
	return p
}

func (p *proc) line() string {
	s, err := p.out.ReadString('\n')
	if err != nil {
		werr := p.cmd.Wait()
		p.over = true
		panic(fmt.Sprintf("client ended early: %v %q", werr, s))
	}
	return strings.TrimSpace(s)
}

// q builds a command's arguments from "key=value" strings.
func q(kv ...string) string {
	var l []string
	for _, s := range kv {
		l = append(l, url.QueryEscape(s))
	}
	return strings.Join(l, "&")
}

func (p *proc) send(verb string, kv ...string) { fmt.Fprintf(p.in, "%s %s\n", verb, q(kv...)) }

func pairs(s string) string {
	var l []string
	for _, x := range strings.Split(s, ",") {
		if x == "" {
			continue
		}
		k, v, _ := strings.Cut(x, ":")
		if k, v = unhx(k), unhx(v); strings.EqualFold(k, "date") {
			continue
		}
		l = append(l, fmt.Sprintf("%s=%q", k, v))
	}
	sort.Strings(l)
	return "{" + strings.Join(l, " ") + "}"
}

var codeNames = []string{"OK", "Canceled", "Unknown", "InvalidArgument", "DeadlineExceeded", "NotFound", "AlreadyExists", "PermissionDenied",
	"ResourceExhausted", "FailedPrecondition", "Aborted", "OutOfRange", "Unimplemented", "Internal", "Unavailable", "DataLoss", "Unauthenticated"}

// seen decodes the values of a "see" report, which are in hex.
func seen(b string) string {
	lines := strings.Split(b, "\n")
	for i, l := range lines[1:] {
		if k, v, ok := strings.Cut(l, "="); ok {
			if len(v) > 300 {
				v = fmt.Sprintf("<%d>", len(v))
			}
			lines[i+1] = k + "=" + strconv.Quote(unhx(v))
		}
	}
	return strings.Join(lines, "\n")
}

type reply struct {
	text string
	ms   int64
	code string
}

func (p *proc) reply(line string) reply {
	r := reply{}
	var l []string
	for _, f := range strings.Fields(line)[1:] {
		k, v, _ := strings.Cut(f, "=")
		switch k {
		case "code":
			r.code = v
			if n, _ := strconv.Atoi(v); n < len(codeNames) {
				r.code = codeNames[n]
			}
			l = append(l, r.code)
		case "msg", "err", "berr":
			l = append(l, strings.TrimPrefix(k+"=", "msg=")+strconv.Quote(p.e.scrub(unhx(v))))
		case "ms":
			r.ms, _ = strconv.ParseInt(v, 10, 64)
		case "h", "t":
			l = append(l, k+"="+pairs(v))
		case "body":
			b := unhx(v)
			if strings.Contains(b, "\n") {
				// The "see" report; each line on its own.
				l = append(l, "\n"+p.e.scrub(seen(b)))
			} else {
				l = append(l, strconv.Quote(p.e.scrub(b)))
			}
		default:
			l = append(l, f)
		}
	}
	r.text = strings.Join(l, " ")
	return r
}

func (p *proc) call(kv ...string) reply {
	p.send("call", kv...)
	return p.reply(p.line())
}

func (p *proc) do(kv ...string) string { return p.call(kv...).text + "\n" }

func (p *proc) join() []reply {
	p.send("join")
	var l []reply
	for {
		s := p.line()
		if s == "JOINED" {
			return l
		}
		l = append(l, p.reply(s))
	}
}

func (p *proc) many(kv ...string) string {
	p.send("many", kv...)
	out := ""
	for _, f := range strings.Fields(p.line())[1:] {
		n, v, _ := strings.Cut(f, "=")
		out += n + "×" + strconv.Quote(p.e.scrub(unhx(v))) + " "
	}
	return out + "\n"
}

func (p *proc) close() string {
	if p.over {
		return p.first
	}
	start := time.Now()
	p.send("close")
	s := p.line()
	p.over = true
	if err := p.cmd.Wait(); err != nil {
		s += " " + err.Error()
	}
	if d := time.Since(start); d > 3*time.Second {
		s += " (slow close)"
	}
	return s
}

// cl adds a client case. prepare starts servers and returns the client's arguments.
func cl(name, kind string, prepare func(e *cenv) []string, script func(e *cenv, p *proc) string) {
	ccases = append(ccases, ccase{name, func() outcome {
		var res [2]string
		var wg sync.WaitGroup
		for i := range res {
			wg.Add(1)
			go func() {
				defer wg.Done()
				res[i] = guard(func() (s string) {
					e := &cenv{}
					defer func() {
						for _, f := range e.stops {
							f()
						}
					}()
					p := startClient(e, i == 0, kind, prepare(e))
					defer func() {
						if !p.over {
							p.cmd.Process.Kill()
							p.cmd.Wait()
						}
					}()
					if p.over {
						p.cmd.Wait()
						return p.first
					}
					s = script(e, p)
					if !p.over {
						s += p.close()
					}
					return s
				})
			}()
		}
		wg.Wait()
		return outcome{name: name, ok: res[0] == res[1], got: res[0], exp: res[1]}
	}})
}

func clientCases() {
	grpcClientCases()
	rawClientCases()
	httpClientCases()
}
