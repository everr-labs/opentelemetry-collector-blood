package main

import (
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"sync/atomic"
	"time"

	"golang.org/x/net/http2"
	"golang.org/x/net/http2/hpack"
)

// Peers that leave at once, mostly before their connection was even looked at. What each call says
// is left to chance; that the process is still there and serves the next one is not.

// leave ends a connection in a way the other side notices at the next write.
func leave(c net.Conn) {
	if t, ok := c.(*net.TCPConn); ok {
		t.SetLinger(0)
	}
	c.Close()
}

// knock dials until somebody answers: a listener whose backlog is full refuses for a moment, one
// whose process is gone does so for good.
func knock(network, addr string) net.Conn {
	for end := time.Now().Add(time.Second); ; time.Sleep(5 * time.Millisecond) {
		c, err := net.Dial(network, addr)
		if err == nil {
			return c
		}
		if time.Now().After(end) {
			panic(err)
		}
	}
}

func hangupCases() {
	h2 := func(c *tls.Config) { c.NextProtos = []string{"h2"} }
	server := func(name, kind string, o []string, cfg *tls.Config) {
		for _, network := range []string{"tcp", "unix"} {
			o := o
			if network == "unix" {
				o = append([]string{"transport=unix", "endpoint=" + sock("bye-"+name)}, o...)
			}
			add("bye/"+name+"/"+network, kind, o, func(t *target) string {
				for range 400 {
					c := knock(network, t.addr)
					w := io.Writer(c)
					if cfg != nil {
						tc := tls.Client(c, cfg)
						if tc.Handshake() != nil {
							c.Close()
							continue
						}
						w = tc
					}
					if kind == "grpc" {
						h := &h2raw{c: c, f: http2.NewFramer(w, c)}
						h.enc = hpack.NewEncoder(&h.hb)
						io.WriteString(w, "PRI * HTTP/2.0\r\n\r\nSM\r\n\r\n")
						h.f.WriteSettings()
						h.headers(1, false, grpcHead()...)
						h.data(1, true, msg(0, make([]byte, 5000)))
					} else {
						io.WriteString(w, post("", strings.Repeat("x", 5000)))
					}
					leave(c)
				}
				if kind == "grpc" && cfg == nil {
					return alive(t)
				}
				c := knock(network, t.addr)
				c.Close()
				return "still there"
			})
		}
	}
	server("http", "http", nil, nil)
	server("https", "http", serverCert("server"), clientCfg(func(*tls.Config) {}))
	server("grpc", "grpc", nil, nil)
	server("grpcs", "grpc", serverCert("server"), clientCfg(h2))

	// client has the first connections end on arrival and expects a call to work after that.
	client := func(name, kind string, listen func() (net.Listener, string), o []string, serve func(c net.Conn), call []string) {
		cl("client/bye/"+name, kind, func(e *cenv) []string {
			l, endpoint := listen()
			var open atomic.Bool
			time.AfterFunc(1500*time.Millisecond, func() { open.Store(true) })
			e.stops = append(e.stops, func() { l.Close() })
			go func() {
				for {
					c, err := l.Accept()
					if err != nil {
						return
					}
					if !open.Load() {
						leave(c)
						continue
					}
					go func() { defer c.Close(); defer func() { recover() }(); serve(c) }()
				}
			}()
			return append([]string{"endpoint=" + endpoint}, o...)
		}, func(e *cenv, p *proc) string {
			for end := time.Now().Add(1500 * time.Millisecond); time.Now().Before(end); time.Sleep(time.Millisecond) {
				p.do(call...)
			}
			s := ""
			for range 100 {
				if s = p.do(call...); strings.Contains(s, "OK") || strings.Contains(s, "status=200") {
					return "works again"
				}
				time.Sleep(50 * time.Millisecond)
			}
			return s
		})
	}
	tcp := func(scheme string) func() (net.Listener, string) {
		return func() (net.Listener, string) {
			l, err := net.Listen("tcp", "127.0.0.1:0")
			must(err)
			return l, scheme + l.Addr().String()
		}
	}
	unix := func() (net.Listener, string) {
		path := fmt.Sprintf("%s/bye%d-%d.sock", certDir, os.Getpid(), sockets.Add(1))
		l, err := net.Listen("unix", path)
		must(err)
		return l, "unix://" + path
	}
	grpcServe := func(c net.Conn) {
		h := serveRaw(c)
		h.each(func(id uint32, _ int) { h.fine(id, "x") })
	}
	client("grpc/tcp", "grpc", tcp(""), []string{"insecure=true"}, grpcServe, []string{"timeout=300", "body=x"})
	client("grpc/unix", "grpc", unix, []string{"insecure=true"}, grpcServe, []string{"timeout=300", "body=x"})
	client("http/tcp", "http", tcp("http://"), nil, func(c net.Conn) {
		c.Read(make([]byte, 65536))
		io.WriteString(c, "HTTP/1.1 200 OK\r\nContent-Length: 2\r\nConnection: close\r\n\r\nhi")
		time.Sleep(20 * time.Millisecond)
	}, []string{"method=POST", "url=/", "size=200000", "timeout=300"})
}

var sockets atomic.Int64
