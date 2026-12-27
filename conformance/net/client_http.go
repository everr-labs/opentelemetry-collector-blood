package main

import (
	"bufio"
	"compress/gzip"
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"golang.org/x/net/http2"
)

// webServe runs a net/http server for the HTTP client cases. The path chooses the answer.
func (e *cenv) webServe(cfg *tls.Config, addr string) string {
	if addr == "" {
		addr = "127.0.0.1:0"
	}
	l, err := net.Listen("tcp", addr)
	must(err)
	name := fmt.Sprintf("S%d", len(e.stops)+1)
	var conns atomic.Int64
	s := &http.Server{ErrorLog: log.New(io.Discard, "", 0), TLSConfig: cfg, ConnContext: func(ctx context.Context, c net.Conn) context.Context {
		return context.WithValue(ctx, connKey{}, conns.Add(1))
	}}
	s.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { webAnswer(w, r, &conns) })
	e.stops = append(e.stops, func() { s.Close() })
	e.label(l.Addr().String(), name)
	if cfg != nil {
		go s.ServeTLS(l, "", "")
		return "https://" + l.Addr().String()
	}
	go s.Serve(l)
	return "http://" + l.Addr().String()
}

type connKey struct{}

func webAnswer(w http.ResponseWriter, r *http.Request, conns *atomic.Int64) {
	body, _ := io.ReadAll(r.Body)
	p := strings.Split(strings.TrimPrefix(r.URL.Path, "/"), "/")
	w.Header().Set("Content-Type", "application/octet-stream")
	n := 0
	if len(p) > 1 {
		n, _ = strconv.Atoi(p[1])
	}
	switch p[0] {
	case "see":
		t := "plain"
		if r.TLS != nil {
			t = tlsText(r.TLS.Version, r.TLS.PeerCertificates, r.TLS.ServerName)
		}
		w.Write(seeLine(r.Method, r.URL.Path, r.URL.RawQuery, r.Host, t, len(body), false, r.Header))
	case "status":
		w.Header().Set("Retry-After", "7")
		w.WriteHeader(n)
		if n != 204 && n != 304 {
			fmt.Fprintf(w, "status %d", n)
		}
	case "size":
		w.Header().Set("Content-Length", strconv.Itoa(n))
		io.WriteString(w, strings.Repeat("z", n))
	case "chunks":
		for i := 0; i < n; i++ {
			fmt.Fprintf(w, "chunk %d;", i)
			w.(http.Flusher).Flush()
		}
	case "slow":
		w.WriteHeader(200)
		io.WriteString(w, "first ")
		w.(http.Flusher).Flush()
		select {
		case <-time.After(time.Duration(n) * time.Millisecond):
		case <-r.Context().Done():
		}
		io.WriteString(w, "second")
	case "sleep":
		select {
		case <-time.After(time.Duration(n) * time.Millisecond):
		case <-r.Context().Done():
		}
		io.WriteString(w, "slept")
	case "gzip":
		if r.Header.Get("Accept-Encoding") == "gzip" {
			w.Header().Set("Content-Encoding", "gzip")
			g := gzip.NewWriter(w)
			io.WriteString(g, strings.Repeat("g", n))
			g.Close()
			return
		}
		io.WriteString(w, "not asked: "+r.Header.Get("Accept-Encoding"))
	case "conn":
		fmt.Fprintf(w, "connection %v of %d", r.Context().Value(connKey{}), conns.Load())
	case "drop":
		panic(http.ErrAbortHandler)
	case "redirect":
		if n > 0 {
			w.Header().Set("Location", fmt.Sprintf("/redirect/%d", n-1))
			w.WriteHeader(302)
			return
		}
		w.Write(seeLine(r.Method, r.URL.Path, r.URL.RawQuery, r.Host, "", len(body), false, r.Header))
	case "to":
		// /to/<status>?<location>
		w.Header()["Location"] = []string{r.URL.RawQuery}
		w.WriteHeader(n)
		io.WriteString(w, "moved")
	case "cookie":
		for _, c := range r.URL.Query()["c"] {
			w.Header().Add("Set-Cookie", c)
		}
		io.WriteString(w, "got "+r.Header.Get("Cookie"))
	case "trailer":
		w.Header().Set("Trailer", "X-After")
		io.WriteString(w, "body")
		w.Header().Set("X-After", "1")
	default:
		w.Write(body)
	}
}

// hc is a case of the HTTP client against one net/http server.
func hc(name string, srv *tls.Config, cli []string, script func(e *cenv, p *proc) string) {
	cl("client/http/"+name, "http", func(e *cenv) []string { return append([]string{"endpoint=" + e.webServe(srv, "")}, cli...) }, script)
}

// rawHTTP answers the first request of every connection with fixed bytes, then closes.
func rawHTTP(name, answer string, cli ...string) {
	cl("client/http/answer/"+name, "http", func(e *cenv) []string {
		return append([]string{"endpoint=http://" + e.listen(func(c net.Conn, n int) {
			br := bufio.NewReader(c)
			r, err := http.ReadRequest(br)
			if err != nil {
				return
			}
			io.Copy(io.Discard, r.Body)
			io.WriteString(c, answer)
		})}, cli...)
	}, func(e *cenv, p *proc) string {
		return p.do("body=x", "timeout=5000") + p.do("method=GET", "timeout=5000") + p.do("method=HEAD", "timeout=5000")
	})
}

func webTLS(name string, protos ...string) *tls.Config {
	if len(protos) == 0 {
		protos = []string{"h2", "http/1.1"}
	}
	return &tls.Config{Certificates: []tls.Certificate{pair(name)}, NextProtos: protos}
}

func rawHead(c net.Conn) string {
	br := bufio.NewReader(c)
	var l []string
	for {
		s, err := br.ReadString('\n')
		if err != nil || s == "\r\n" {
			return strings.Join(l, "")
		}
		l = append(l, s)
	}
}

func httpClientCases() {
	ca := "ca_file=" + cf("ca.crt")
	both := func(name string, cli []string, script func(e *cenv, p *proc) string) {
		hc("h1/"+name, nil, cli, script)
		hc("tls/"+name, webTLS("server", "http/1.1"), append([]string{ca}, cli...), script)
		hc("h2/"+name, webTLS("server"), append([]string{ca}, cli...), script)
	}
	get := func(url string, kv ...string) []string {
		return append([]string{"method=GET", "url=" + url, "timeout=15000"}, kv...)
	}
	both("echo", nil, func(e *cenv, p *proc) string {
		return p.do("body=hello", "url=/") + p.do("body=", "url=/a?b=c") + p.do("body=x") + p.do(get("/x")...)
	})
	both("see", []string{"header=x-one:1", "header=X-Two:two words"}, func(e *cenv, p *proc) string {
		return p.do("url=/see/a%20b?q=1&r=%zz", "body=abc", "h=X-Mine:m", "h=x-mine:n") + p.do(get("/see/", "h=X-One:over", "h=Cookie:a=b; c=d")...) + p.do("url=/see", "method=PUT") +
			p.do("url=/see", "method=DELETE") + p.do("url=/see", "method=PATCH", "body=1") + p.do("url=/see", "method=", "body=1") + p.do("url=/see/h", "method=HEAD")
	})
	both("agent", []string{"header=User-Agent:mine/1"}, func(e *cenv, p *proc) string { return p.do("url=/see") + p.do("url=/see", "h=User-Agent:other") })
	both("agent/empty", nil, func(e *cenv, p *proc) string { return p.do("url=/see", "h=User-Agent:") })
	both("host", []string{"header=Host:other.example"}, func(e *cenv, p *proc) string { return p.do("url=/see") + p.do("url=/see", "h=Host:third") })
	both("host/bad", []string{"header=Host:a b/c"}, func(e *cenv, p *proc) string { return p.do("url=/see") })
	both("headers/special", nil, func(e *cenv, p *proc) string {
		return p.do("url=/see", "h=Content-Length:99", "body=abc") + p.do("url=/see", "h=Transfer-Encoding:chunked", "body=abc") + p.do("url=/see", "h=Connection:keep-alive") +
			p.do("url=/see", "h=Connection:upgrade") + p.do("url=/see", "h=Upgrade:x") + p.do("url=/see", "h=Range:bytes=1-") + p.do("url=/see", "h=Accept-Encoding:br") + p.do("url=/see", "h=Te:trailers")
	})
	both("headers/bad", nil, func(e *cenv, p *proc) string {
		return p.do("h=a b:c") + p.do("h=x:a\nb") + p.do("h=:v") + p.do("h=x:é", "url=/see") + p.do("h=é:1") + p.do("body=fine")
	})
	both("auth", nil, func(e *cenv, p *proc) string {
		base := e.labels[0]
		scheme := "http"
		if strings.Contains(p.do("url=/see"), "TLS") {
			scheme = "https"
		}
		return p.do("url="+scheme+"://us%20er:p%40ss@"+base+"/see") + p.do("url="+scheme+"://only@"+base+"/see", "h=Authorization:mine") + p.do("url="+scheme+"://u:pw@"+base+"/drop")
	})
	for _, n := range []int{1, 100, 32767, 32768, 32769, 65535, 200000, 3 << 20} {
		both(fmt.Sprintf("size/%d", n), nil, func(e *cenv, p *proc) string {
			return p.do(fmt.Sprintf("size=%d", n)) + p.do(get(fmt.Sprintf("/size/%d", n))...) + p.do("body=again")
		})
	}
	both("chunks", nil, func(e *cenv, p *proc) string {
		return p.do(get("/chunks/50")...) + p.do(get("/trailer")...) + p.do(get("/conn")...)
	})
	for _, n := range []int{200, 201, 204, 300, 304, 305, 400, 404, 429, 500, 503, 599, 999} {
		both(fmt.Sprintf("status/%d", n), nil, func(e *cenv, p *proc) string { return p.do(fmt.Sprintf("url=/status/%d", n)) + p.do(get("/conn")...) })
	}
	both("gzip", nil, func(e *cenv, p *proc) string {
		return p.do(get("/gzip/100000")...) + p.do(get("/gzip/5", "h=Accept-Encoding:gzip")...) + p.do(get("/gzip/5", "h=Range:bytes=0-")...) + p.do(get("/gzip/0")...) + p.do("url=/gzip/9", "method=HEAD")
	})
	for _, m := range []string{"0", "1", "10", "100000"} {
		both("max-body/"+m, []string{"max_body=" + m}, func(e *cenv, p *proc) string {
			return p.do(get("/size/10")...) + p.do(get("/size/11")...) + p.do(get("/chunks/3")...) + p.do(get("/gzip/200000")...) + p.do(get("/size/100001")...) + p.do(get("/conn")...)
		})
		both("max-body-strict/"+m, []string{"max_body=" + m, "strict_body=true"}, func(e *cenv, p *proc) string {
			return p.do(get("/size/10")...) + p.do(get("/size/11")...) + p.do(get("/chunks/3")...) + p.do(get("/gzip/200000")...) + p.do(get("/size/0")...)
		})
	}
	for _, c := range []string{"gzip", "zlib", "deflate", "snappy", "x-snappy-framed", "zstd", "lz4", "none", ""} {
		cl("client/http/coding/"+c, "http", func(e *cenv) []string {
			t := e.serve("http")
			return []string{"endpoint=http://" + t.addr, "compression=" + c}
		}, func(e *cenv, p *proc) string {
			return p.do("body=hello") + p.do("size=300000") + p.do("body=") + p.do("method=GET") + p.do("body=plain", "h=Content-Encoding:identity")
		})
		hc("coding/see/"+c, nil, []string{"compression=" + c}, func(e *cenv, p *proc) string {
			var b strings.Builder
			for _, l := range strings.Split(p.do("url=/see", "size=5000"), "\n") {
				// How far each library packs is its own affair.
				if !strings.HasPrefix(strings.ToLower(l), "content-length=") {
					l, _, _ = strings.Cut(l, " n=")
					b.WriteString(l + "\n")
				}
			}
			return b.String()
		})
	}
	for _, l := range []string{"-3", "-2", "-1", "1", "5", "9", "10"} {
		for _, c := range []string{"gzip", "zstd", "snappy", "lz4", "deflate", "nope", "none"} {
			cl("client/http/level/"+c+l, "http", func(e *cenv) []string {
				t := e.serve("http")
				return []string{"endpoint=http://" + t.addr, "compression=" + c, "level=" + l}
			}, func(e *cenv, p *proc) string { return p.do("size=30000") })
		}
	}

	// Redirects.
	both("redirect", nil, func(e *cenv, p *proc) string {
		return p.do("url=/redirect/2", "body=abc", "h=X-A:b") + p.do(get("/redirect/9")...) + p.do(get("/redirect/10")...) + p.do(get("/redirect/11")...)
	})
	for _, s := range []string{"301", "302", "303", "307", "308", "300", "305"} {
		both("redirect/"+s, nil, func(e *cenv, p *proc) string {
			o := ""
			for _, m := range []string{"POST", "GET", "HEAD", "PUT"} {
				o += p.do("method="+m, "url=/to/"+s+"?/see/x%3Fa=b", "body=abc", "h=Content-Type:text/plain", "h=X-Keep:1", "h=Referer:here")
			}
			return o
		})
	}
	for i, l := range []string{"", "see", "../see", "./see", "?see", "//ADDR/see", "http://ADDR/see/../see/./a//b/", "http://[::1", "ftp://x/y", "http://", "/see%zz", "http://ADDR/see#frag", "SEE:x", "../../../see/..", "http://localhost:PORT/see"} {
		both(fmt.Sprintf("redirect/location/%02d", i), nil, func(e *cenv, p *proc) string {
			_, port, _ := net.SplitHostPort(e.labels[0])
			return p.do(get("/to/302/deep?"+strings.NewReplacer("ADDR", e.labels[0], "PORT", port).Replace(l), "h=Authorization:secret", "h=Cookie:a=b", "h=X-Other:kept")...)
		})
	}
	hc("redirect/compressed", nil, []string{"compression=gzip", "header=Authorization:cfg"}, func(e *cenv, p *proc) string {
		return regexp.MustCompile(`(?i) n=\d+|content-length="\d+"`).ReplaceAllString(p.do("url=/to/307?/see", "body=abc")+p.do("url=/to/302?/see", "body=abc"), "")
	})

	// Cookies.
	both("cookies", []string{"cookies=true"}, func(e *cenv, p *proc) string {
		set := func(l ...string) string {
			u := "/cookie/dir/x?"
			for _, c := range l {
				u += "c=" + strings.NewReplacer(" ", "%20", ";", "%3B", "\"", "%22", ",", "%2C", "+", "%2B").Replace(c) + "&"
			}
			return p.do(get(u)...)
		}
		return set("a=1", "b=2; Path=/", "c=3; Path=/cookie") + set() + p.do(get("/cookie")...) + p.do(get("/cookie/dir")...) + p.do(get("/see")...) + p.do(get("/cookie/dir/z", "h=Cookie:own=1")...) +
			set("a=; Max-Age=0", "b=9; Path=/") + set("d=4; Domain=example.com", "e=5; Secure; Path=/", "f=\"quo ted\"; Path=/", "=x", "novalue", "g=a,b; Path=/", "h=6; Expires=Wed, 21 Oct 2015 07:28:00 GMT", "i=7; Max-Age=1; Path=/", "j=8; Expires=Wed, 21 Oct 2099 07:28:00 GMT; Path=/", "k=9; Expires=Wed, 21-Oct-2099 07:28:00 GMT; HttpOnly; Path=/") +
			set() + set("z z=1", "l=; Path=/", "m=1; Path=nope", "n=1; Max-Age=x; Path=/", "o=1; Domain=127.0.0.1; Path=/") + set()
	})
	hc("cookies/off", nil, nil, func(e *cenv, p *proc) string { return p.do(get("/cookie?c=a%3D1")...) + p.do(get("/cookie")...) })

	// Connections.
	both("reuse", nil, func(e *cenv, p *proc) string {
		o := ""
		for i := 0; i < 4; i++ {
			o += p.do(get("/conn")...) + p.do("body=x") + p.do(get("/size/70000")...)
		}
		return o
	})
	both("reuse/off", []string{"no_keepalive=true"}, func(e *cenv, p *proc) string {
		return p.do(get("/conn")...) + p.do(get("/conn")...) + p.do(get("/see")...)
	})
	both("reuse/negative", []string{"max_idle_per_host=-1"}, func(e *cenv, p *proc) string { return p.do(get("/conn")...) + p.do(get("/conn")...) })
	both("idle-timeout", []string{"idle_timeout=200"}, func(e *cenv, p *proc) string {
		o := p.do(get("/conn")...) + p.do(get("/conn")...)
		time.Sleep(500 * time.Millisecond)
		return o + p.do(get("/conn")...)
	})
	both("idle-many", []string{"max_idle_per_host=3"}, func(e *cenv, p *proc) string {
		for i := 0; i < 6; i++ {
			p.send("go", get("/sleep/300")...)
		}
		p.join()
		for i := 0; i < 6; i++ {
			p.send("go", get("/sleep/300")...)
		}
		p.join()
		// Which of the kept connections answers is chance; how many were made is not.
		_, n, _ := strings.Cut(p.do(get("/conn")...), " of ")
		return n
	})
	hc("max-conns", nil, []string{"max_conns=2"}, func(e *cenv, p *proc) string {
		start := time.Now()
		for i := 0; i < 6; i++ {
			p.send("go", get("/sleep/200")...)
		}
		n := len(p.join())
		d := time.Since(start)
		s := p.do(get("/conn")...)
		return fmt.Sprint(n, d > 590*time.Millisecond && d < 900*time.Millisecond, strings.Contains(s, "of 2"), "\n")
	})
	hc("max-conns/late", nil, []string{"max_conns=1"}, func(e *cenv, p *proc) string {
		p.send("go", get("/sleep/500")...)
		time.Sleep(100 * time.Millisecond)
		return p.do(get("/conn", "timeout=100")[1:]...) + p.join()[0].text + "\n"
	})
	both("many", []string{"max_idle_per_host=16"}, func(e *cenv, p *proc) string {
		return p.many("threads=16", "n=40", "size=3000") + p.many("threads=8", "n=5", "size=700000")
	})
	hc("h2/many-one-connection", webTLS("server"), []string{ca}, func(e *cenv, p *proc) string {
		p.do("body=x")
		return p.many("threads=64", "n=10", "size=100") + p.do(get("/conn")...)
	})

	// Time.
	both("timeout/client", []string{"client_timeout=200"}, func(e *cenv, p *proc) string {
		r := clientLate(p, "method=GET", "url=/sleep/2000")
		return r.text + fmt.Sprintf(" %v\n", r.ms >= 199 && r.ms < 400) + clientLate(p, "method=GET", "url=/slow/2000").text + "\n" + p.do("body=ok")
	})
	both("timeout/request", nil, func(e *cenv, p *proc) string {
		r := p.call("method=GET", "url=/sleep/2000", "timeout=200")
		return r.text + fmt.Sprintf(" %v\n", r.ms >= 199 && r.ms < 400) + p.do("method=GET", "url=/slow/2000", "timeout=200") + p.do("body=ok")
	})
	both("timeout/both", []string{"client_timeout=5000"}, func(e *cenv, p *proc) string { return p.do("method=GET", "url=/sleep/2000", "timeout=200") })
	both("drop", nil, func(e *cenv, p *proc) string {
		return p.do("url=/drop", "body=x") + p.do("body=fine") + p.do("url=/drop", "body=x") + p.do(get("/conn")...)
	})

	// Addresses.
	bad := func(name, url string, cli ...string) {
		cl("client/http/address/"+name, "http", func(e *cenv) []string {
			a := e.deadPort()
			_, port, _ := net.SplitHostPort(a)
			return append([]string{"endpoint=" + strings.NewReplacer("DEAD", a, "PORT", port).Replace(url)}, cli...)
		}, func(e *cenv, p *proc) string { return p.do("body=x", "timeout=5000") })
	}
	for i, u := range []string{"http://DEAD/", "https://DEAD/", "http://localhost:PORT", "http://[::1]:PORT/x", "", "nope", "ftp://DEAD", "http://", "http:///x", "http://DEAD:x/", "http://a b/", "http://nonexistent.invalid/",
		"https://nonexistent.invalid:1", "HTTP://DEAD/a b", "http://127.0.0.1:99999/", "http://[::1/", "://x", "http://user:secret@DEAD/x?y#z", "http://%zz/", "\x01", "http://DEAD/\x7f", "http://127.0.0.1:0/"} {
		bad(fmt.Sprintf("%02d", i), u)
	}
	for i, m := range []string{"get", "G T", "", "PoSt", "é", "OPTIONS"} {
		hc(fmt.Sprintf("method/%d", i), nil, nil, func(e *cenv, p *proc) string { return p.do("method="+m, "url=/see") + p.do("method="+m, "url=/drop") })
	}

	// TLS.
	tl := func(name string, srv *tls.Config, cli ...string) {
		cl("client/http/cert/"+name, "http", func(e *cenv) []string {
			_, port, _ := net.SplitHostPort(strings.TrimPrefix(e.webServe(srv, ""), "https://"))
			return append([]string{"endpoint=https://localhost:" + port}, cli...)
		}, func(e *cenv, p *proc) string { return p.do("url=/see", "timeout=8000") })
	}
	tl("fine", webTLS("server"), ca)
	tl("h1-server", webTLS("server", "http/1.1"), ca)
	tl("no-alpn-server", &tls.Config{Certificates: []tls.Certificate{pair("server")}, NextProtos: []string{"other"}}, ca)
	tl("no-h2", webTLS("server"), ca, "no_http2=true")
	tl("no-h2-but-ping", webTLS("server"), ca, "no_http2=true", "read_idle=60000")
	tl("unknown-ca", webTLS("server"), "ca_file="+cf("otherca.crt"))
	tl("wrong-name", webTLS("wrongname"), ca)
	tl("name-override", webTLS("wrongname"), ca, "server_name=elsewhere.test")
	tl("expired", webTLS("expiredserver"), ca)
	tl("skip-verify", webTLS("expiredserver"), "skip_verify=true")
	tl("insecure-flag-with-ca", webTLS("server"), ca, "insecure=true")
	mt := webTLS("server")
	mt.ClientAuth, mt.ClientCAs = tls.RequireAndVerifyClientCert, pool("ca.crt")
	tl("mtls", mt, ca, "cert_file="+cf("client.crt"), "key_file="+cf("client.key"))
	tl("mtls-missing", mt, ca)
	cl("client/http/cert/reload", "http", func(e *cenv) []string {
		dir, err := os.MkdirTemp(certDir, "live")
		must(err)
		e.dir = dir
		live(e, "client")
		return []string{"endpoint=" + e.webServe(mt, ""), ca, "cert_file=" + dir + "/crt", "key_file=" + dir + "/key", "reload_interval=100", "no_keepalive=true"}
	}, func(e *cenv, p *proc) string {
		o := p.do("url=/see")
		live(e, "clientonly")
		time.Sleep(250 * time.Millisecond)
		o += p.do("url=/see")
		must(os.WriteFile(e.dir+"/key", []byte("junk"), 0o600))
		time.Sleep(250 * time.Millisecond)
		o += p.do("url=/see")
		live(e, "client")
		return o + p.do("url=/see")
	})
	old := webTLS("server")
	old.MaxVersion = tls.VersionTLS12
	tl("version-clash", old, ca, "min_version=1.3")
	tl("tls12", old, ca)
	tl("missing-ca", webTLS("server"), "ca_file=/no/such")
	cl("client/http/cert/plain-server", "http", func(e *cenv) []string {
		return []string{"endpoint=" + strings.Replace(e.webServe(nil, ""), "http:", "https:", 1), ca}
	}, func(e *cenv, p *proc) string { return p.do("timeout=5000", "body=x") })
	cl("client/http/cert/garbage-server", "http", func(e *cenv) []string {
		return []string{"endpoint=https://" + e.listen(func(c net.Conn, n int) {
			c.Read(make([]byte, 100))
			io.WriteString(c, "garbage garbage")
			time.Sleep(50 * time.Millisecond)
		}), ca}
	}, func(e *cenv, p *proc) string { return p.do("timeout=5000", "body=x") })
	cl("client/http/cert/closing-server", "http", func(e *cenv) []string {
		return []string{"endpoint=https://" + e.listen(func(c net.Conn, n int) { b := bufio.NewReader(c); b.Peek(1); b.Discard(b.Buffered()) }), ca}
	}, func(e *cenv, p *proc) string { return p.do("timeout=5000", "body=x") })
	cl("client/http/cert/silent-server", "http", func(e *cenv) []string {
		return []string{"endpoint=https://" + e.listen(func(c net.Conn, n int) { time.Sleep(15 * time.Second) }), ca}
	}, func(e *cenv, p *proc) string {
		r := p.call("body=x")
		return r.text + fmt.Sprintf(" %v\n", r.ms > 9900 && r.ms < 10500)
	})
	hc("cert/plain-to-tls", webTLS("server"), nil, func(e *cenv, p *proc) string {
		return p.do("url=http://"+e.labels[0]+"/see", "body=x")
	})

	// Broken and unusual answers.
	ok := "HTTP/1.1 200 OK\r\n"
	for name, a := range map[string]string{
		"length": ok + "Content-Length: 5\r\n\r\nhello", "until-close": ok + "\r\nto the end", "http10": "HTTP/1.0 200 OK\r\nContent-Length: 2\r\n\r\nhi",
		"http10-keep": "HTTP/1.0 200 OK\r\nConnection: keep-alive\r\nContent-Length: 2\r\n\r\nhi", "nothing": "", "partial-line": "HTTP/1.1 20", "partial-head": ok + "A: b\r\n", "garbage": "SSH-2.0-x\r\n",
		"garbage-long": strings.Repeat("x", 5000), "bad-code": "HTTP/1.1 2000 OK\r\n\r\n", "bad-code-2": "HTTP/1.1 abc OK\r\n\r\n", "bad-version": "HTTP/x.1 200 OK\r\n\r\n", "http2": "HTTP/2.0 200 OK\r\nContent-Length: 1\r\n\r\nx",
		"no-reason": "HTTP/1.1 200\r\nContent-Length: 1\r\n\r\nx", "bare-lf": "HTTP/1.1 200 OK\nContent-Length: 1\n\nx", "spaces": "HTTP/1.1   200 OK\r\nContent-Length: 1\r\n\r\nx",
		"short": ok + "Content-Length: 10\r\n\r\nabc", "long": ok + "Content-Length: 3\r\n\r\nabcdef", "two-lengths": ok + "Content-Length: 1\r\nContent-Length: 1\r\n\r\nx", "other-lengths": ok + "Content-Length: 1\r\nContent-Length: 2\r\n\r\nx",
		"bad-length": ok + "Content-Length: x\r\n\r\n", "negative-length": ok + "Content-Length: -1\r\n\r\n", "empty-length": ok + "Content-Length: \r\n\r\n", "plus-length": ok + "Content-Length: +1\r\n\r\nx", "huge-length": ok + "Content-Length: 99999999999999999999\r\n\r\n",
		"chunked": ok + "Transfer-Encoding: chunked\r\n\r\n3\r\nabc\r\n2;x=y\r\nde\r\n0\r\nT: v\r\n\r\n", "chunked-short": ok + "Transfer-Encoding: chunked\r\n\r\n3\r\nab", "chunked-bad": ok + "Transfer-Encoding: chunked\r\n\r\nzz\r\nab",
		"chunked-no-crlf": ok + "Transfer-Encoding: chunked\r\n\r\n1\r\nabc\r\n0\r\n\r\n", "chunked-end-missing": ok + "Transfer-Encoding: chunked\r\n\r\n1\r\na\r\n", "chunked-and-length": ok + "Transfer-Encoding: chunked\r\nContent-Length: 3\r\n\r\n1\r\na\r\n0\r\n\r\n",
		"coding-gzip": ok + "Transfer-Encoding: gzip\r\n\r\n", "coding-two": ok + "Transfer-Encoding: chunked\r\nTransfer-Encoding: chunked\r\n\r\n", "coding-identity": ok + "Transfer-Encoding: identity\r\n\r\nx", "chunked-10": "HTTP/1.0 200 OK\r\nTransfer-Encoding: chunked\r\n\r\n1\r\na\r\n0\r\n\r\n",
		"trailer-bad": ok + "Transfer-Encoding: chunked\r\nTrailer: Content-Length\r\n\r\n0\r\n\r\n", "no-colon": ok + "what\r\n\r\n", "space-name": ok + "a b: c\r\nContent-Length: 0\r\n\r\n", "space-first": ok + " a: b\r\n\r\n",
		"bad-name": ok + "a@b: c\r\n\r\n", "empty-name": ok + ": c\r\n\r\n", "folded": ok + "A: b\r\n  c\r\nContent-Length: 0\r\n\r\n", "bad-value": ok + "A: b\x01c\r\n\r\n", "case": ok + "cOnTeNt-lEnGtH: 1\r\nx-fOO: 1\r\n\r\nx",
		"continue": "HTTP/1.1 100 Continue\r\n\r\n" + ok + "Content-Length: 1\r\n\r\nx", "early-hints": "HTTP/1.1 103 Early Hints\r\nLink: x\r\n\r\nHTTP/1.1 102 P\r\n\r\n" + ok + "Content-Length: 1\r\n\r\nx", "only-continue": "HTTP/1.1 100 Continue\r\n\r\n",
		"switch": "HTTP/1.1 101 Switching\r\nContent-Length: 1\r\n\r\nx", "204-body": "HTTP/1.1 204 No\r\nContent-Length: 1\r\n\r\nx", "304-length": "HTTP/1.1 304 No\r\nContent-Length: 10\r\n\r\n",
		"gzip-bad": ok + "Content-Encoding: gzip\r\nContent-Length: 12\r\n\r\nnot gzip....", "gzip-empty": ok + "Content-Encoding: gzip\r\nContent-Length: 0\r\n\r\n", "gzip-short": ok + "Content-Encoding: GZIP\r\n\r\n" + string(gz([]byte("hello hello hello"))[:20]),
		"gzip-fine": ok + "Content-Encoding: gzip\r\nX: y\r\n\r\n" + string(gz([]byte("hello hello hello"))), "big-head": ok + "A: " + strings.Repeat("a", 1<<20) + "\r\n\r\n", "nearly-big-head": ok + "A: " + strings.Repeat("a", 1<<20-100) + "\r\nContent-Length: 0\r\n\r\n",
		"pragma": ok + "Pragma: no-cache\r\nContent-Length: 0\r\n\r\n", "http09": "<html>", "close": ok + "Connection: close\r\nContent-Length: 1\r\n\r\nx", "connection-list": ok + "Connection: foo, Close\r\nContent-Length: 1\r\n\r\nx", "utf8": ok + "A: é\r\nB: \xff\r\nContent-Length: 0\r\n\r\n",
	} {
		rawHTTP(name, a)
	}
	rawHTTP("strict-over", ok+"Content-Length: 5\r\n\r\nhello", "max_body=3", "strict_body=true")
	cl("client/http/stale", "http", func(e *cenv) []string {
		// Every connection serves one request and then closes, a moment later or at the next request.
		return []string{"endpoint=http://" + e.listen(func(c net.Conn, n int) {
			br := bufio.NewReader(c)
			for i := 0; i < 2; i++ {
				r, err := http.ReadRequest(br)
				if err != nil {
					return
				}
				io.Copy(io.Discard, r.Body)
				if i == 1 {
					return
				}
				fmt.Fprintf(c, "HTTP/1.1 200 OK\r\nContent-Length: 1\r\n\r\n%d", n%10)
			}
		})}
	}, func(e *cenv, p *proc) string {
		o := p.do("body=x") + p.do("body=x") + p.do("body=x") + p.do(get("/")...) + p.do(get("/")...)
		return o + p.do("body=x", "h=Idempotency-Key:1") + p.do("body=x", "h=Idempotency-Key:1")
	})
	cl("client/http/stale/closed", "http", func(e *cenv) []string {
		return []string{"endpoint=http://" + e.listen(func(c net.Conn, n int) {
			r, err := http.ReadRequest(bufio.NewReader(c))
			if err == nil {
				io.Copy(io.Discard, r.Body)
				fmt.Fprintf(c, "HTTP/1.1 200 OK\r\nContent-Length: 1\r\n\r\n%d", n%10)
			}
		})}
	}, func(e *cenv, p *proc) string {
		o := ""
		for i := 0; i < 4; i++ {
			o += p.do("body=x")
			time.Sleep(50 * time.Millisecond)
		}
		return o
	})
	cl("client/http/early-answer", "http", func(e *cenv) []string {
		return []string{"endpoint=http://" + e.listen(func(c net.Conn, n int) {
			rawHead(c)
			io.WriteString(c, "HTTP/1.1 413 Too Large\r\nContent-Length: 3\r\n\r\nbig")
			time.Sleep(300 * time.Millisecond)
		})}
	}, func(e *cenv, p *proc) string { return p.do("size=20000000", "timeout=5000") })

	// Proxies.
	proxied := func(name string, tlsTarget bool, prepare func(e *cenv, proxy, target string) []string, serve func(c net.Conn, target string), script func(e *cenv, p *proc) string) {
		cl("client/http/proxy/"+name, "http", func(e *cenv) []string {
			var cfg *tls.Config
			if tlsTarget {
				cfg = webTLS("server")
			}
			t := e.webServe(cfg, "")
			_, target, _ := strings.Cut(t, "://")
			a := e.listen(func(c net.Conn, n int) { serve(c, target) })
			return append([]string{ca}, prepare(e, a, target)...)
		}, script)
	}
	see := func(e *cenv, p *proc) string {
		return p.do("url=/see/x?y=z", "body=x", "timeout=5000") + p.do(get("/conn")...)
	}
	byEnv := func(l ...string) func(e *cenv, proxy, target string) []string {
		return func(e *cenv, proxy, target string) []string {
			for _, x := range l {
				e.env = append(e.env, strings.ReplaceAll(x, "PROXY", proxy))
			}
			return []string{"endpoint=http://web.test:81"}
		}
	}
	proxied("env", false, func(e *cenv, proxy, target string) []string {
		e.env = []string{"HTTP_PROXY=http://" + proxy}
		return []string{"endpoint=http://web.test:81"}
	}, webProxy, see)
	proxied("config", false, func(e *cenv, proxy, target string) []string {
		return []string{"endpoint=http://web.test:81", "proxy_url=http://us%20er:p%40ss@" + proxy}
	}, webProxy, see)
	proxied("config-localhost", false, func(e *cenv, proxy, target string) []string {
		return []string{"endpoint=http://localhost:81", "proxy_url=http://" + proxy}
	}, webProxy, see)
	proxied("no-proxy", false, func(e *cenv, proxy, target string) []string {
		e.env = []string{"HTTP_PROXY=http://" + proxy, "NO_PROXY=web.test:81,x"}
		return []string{"endpoint=http://web.test:81"}
	}, webProxy, see)
	proxied("cgi", false, func(e *cenv, proxy, target string) []string {
		e.env = []string{"HTTP_PROXY=http://" + proxy, "REQUEST_METHOD=GET"}
		return []string{"endpoint=http://web.test:81"}
	}, webProxy, see)
	_ = byEnv
	proxied("tunnel", true, func(e *cenv, proxy, target string) []string {
		e.env = []string{"HTTPS_PROXY=" + proxy}
		return []string{"endpoint=https://localhost.test:4318", "server_name=localhost"}
	}, webProxy, see)
	proxied("tunnel-auth", true, func(e *cenv, proxy, target string) []string {
		return []string{"endpoint=https://localhost.test:4318", "server_name=localhost", "proxy_url=http://u:p@" + proxy}
	}, webProxy, see)
	for name, a := range map[string]string{"refused": "HTTP/1.1 403 Not You\r\nContent-Length: 0\r\n\r\n", "no-text": "HTTP/1.1 500\r\n\r\n", "garbage": "nope\r\n\r\n", "nothing": ""} {
		proxied("tunnel-"+name, true, func(e *cenv, proxy, target string) []string {
			return []string{"endpoint=https://localhost.test:4318", "proxy_url=http://" + proxy}
		}, func(c net.Conn, target string) { rawHead(c); io.WriteString(c, a) }, see)
	}
	for _, scheme := range []string{"socks5", "socks5h"} {
		proxied(scheme, false, func(e *cenv, proxy, target string) []string {
			return []string{"endpoint=http://web.test:81", "proxy_url=" + scheme + "://" + proxy}
		}, socksServer(0, 0), see)
		proxied(scheme+"-tls-auth", true, func(e *cenv, proxy, target string) []string {
			return []string{"endpoint=https://web.test:81", "server_name=localhost", "proxy_url=" + scheme + "://user:pass@" + proxy}
		}, socksServer(2, 0), see)
	}
	for i, r := range [][2]byte{{0, 5}, {0, 77}, {255, 0}, {2, 0}, {9, 0}} {
		proxied(fmt.Sprintf("socks-bad-%d", i), false, func(e *cenv, proxy, target string) []string {
			return []string{"endpoint=http://web.test:81", "proxy_url=socks5://" + []string{"", "", "", "u:wrong@", "u:p@"}[i] + proxy}
		}, socksServer(r[0], r[1]), see)
	}
	secure := func(cert string, inner func(c net.Conn, target string)) func(c net.Conn, target string) {
		return func(c net.Conn, target string) {
			t := tls.Server(c, webTLS(cert, "http/1.1"))
			defer t.Close()
			if t.Handshake() == nil {
				inner(t, target)
			}
		}
	}
	proxied("https-plain", false, func(e *cenv, proxy, target string) []string {
		return []string{"endpoint=http://web.test:81", "proxy_url=https://us%20er:p%40ss@" + proxy}
	}, secure("server", webProxy), see)
	proxied("https-tunnel", true, func(e *cenv, proxy, target string) []string {
		return []string{"endpoint=https://localhost.test:4318", "server_name=localhost", "proxy_url=https://u:p@" + proxy}
	}, secure("server", webProxy), func(e *cenv, p *proc) string {
		return see(e, p) + p.do("size=3000000", "timeout=5000") + p.do(get("/size/3000000")...) + p.do(get("/chunks/500")...)
	})
	proxied("https-tunnel-h1", true, func(e *cenv, proxy, target string) []string {
		return []string{"endpoint=https://localhost.test:4318", "server_name=localhost", "proxy_url=https://" + proxy, "no_http2=true"}
	}, secure("server", webProxy), func(e *cenv, p *proc) string {
		return see(e, p) + p.do("size=3000000", "timeout=5000") + p.do(get("/size/3000000")...) + p.do(get("/chunks/500")...)
	})
	proxied("https-tunnel-refused", true, func(e *cenv, proxy, target string) []string {
		return []string{"endpoint=https://localhost.test:4318", "proxy_url=https://" + proxy}
	}, secure("server", func(c net.Conn, target string) { rawHead(c); io.WriteString(c, "HTTP/1.1 407 Who are you\r\n\r\n") }), see)
	proxied("https-tunnel-wrong-name", true, func(e *cenv, proxy, target string) []string {
		return []string{"endpoint=https://localhost.test:4318", "proxy_url=https://" + proxy}
	}, secure("server", webProxy), see)
	proxied("https-expired", true, func(e *cenv, proxy, target string) []string {
		return []string{"endpoint=https://localhost.test:4318", "proxy_url=https://" + proxy}
	}, secure("wrongname", webProxy), see)
	proxied("https-not-tls", true, func(e *cenv, proxy, target string) []string {
		return []string{"endpoint=https://localhost.test:4318", "proxy_url=https://" + proxy}
	}, func(c net.Conn, target string) {
		c.Read(make([]byte, 10))
		io.WriteString(c, "HTTP/1.1 400 Bad\r\n\r\n")
	}, see)
	proxied("https-tunnel-to-plain", false, func(e *cenv, proxy, target string) []string {
		return []string{"endpoint=https://localhost.test:4318", "server_name=localhost", "proxy_url=https://" + proxy}
	}, secure("server", webProxy), see)
	cl("client/http/proxy/https-h2", "http", func(e *cenv) []string {
		return []string{ca, "endpoint=http://web.test:81", "proxy_url=" + strings.Replace(e.webServe(webTLS("server"), ""), "://", "://u:p@", 1)}
	}, func(e *cenv, p *proc) string { return see(e, p) + p.many("threads=8", "n=5", "size=700") })
	cl("client/http/proxy/dead", "http", func(e *cenv) []string {
		return []string{"endpoint=http://web.test:81", "proxy_url=http://" + e.deadPort()}
	}, see)
	for i, u := range []string{"nope", "http://a b", "%zz", "ftp://x:1", "/x"} {
		cl(fmt.Sprintf("client/http/proxy/bad-url-%d", i), "http", func(e *cenv) []string { return []string{"endpoint=http://127.0.0.1:1", "proxy_url=" + u} }, func(e *cenv, p *proc) string { return p.do("timeout=3000") })
	}
	httpRawH2()
}

// clientLate repeats a request until the error names http.Client's timeout: in Go that timer races
// the context's own, and the text depends on which of the two came first.
func clientLate(p *proc, kv ...string) reply {
	for i := 0; ; i++ {
		r := p.call(kv...)
		if i == 9 || strings.Contains(r.text, "(Client.Timeout") {
			r.text = strings.ReplaceAll(r.text, "net/http: request canceled (Client", "context deadline exceeded (Client")
			return r
		}
	}
}

// live makes name the certificate of the files a client reloads.
func live(e *cenv, name string) {
	for _, x := range []string{"crt", "key"} {
		b, err := os.ReadFile(cf(name + "." + x))
		must(err)
		must(os.WriteFile(e.dir+"/"+x, b, 0o600))
	}
}

// webProxy is a small HTTP proxy that shows the server what it was asked.
func webProxy(c net.Conn, target string) {
	br := bufio.NewReader(c)
	for {
		r, err := http.ReadRequest(br)
		if err != nil {
			return
		}
		up, err := net.Dial("tcp", target)
		if err != nil {
			return
		}
		if r.Method == "CONNECT" {
			if r.Host != "localhost.test:4318" || (r.Header.Get("Proxy-Authorization") != "" && r.Header.Get("Proxy-Authorization") != "Basic dTpw") {
				io.WriteString(c, "HTTP/1.1 400 "+r.Host+"\r\n\r\n")
				return
			}
			io.WriteString(c, "HTTP/1.1 200 OK\r\n\r\n")
			go func() { io.Copy(up, br); up.Close() }()
			io.Copy(c, up)
			return
		}
		r.Header.Set("X-Asked", r.RequestURI)
		r.Header.Set("X-Auth", r.Header.Get("Proxy-Authorization"))
		r.RequestURI = ""
		r.Write(up)
		resp, err := http.ReadResponse(bufio.NewReader(up), r)
		if err != nil {
			return
		}
		resp.Write(c)
		up.Close()
	}
}

func socksServer(method, answer byte) func(c net.Conn, target string) {
	return func(c net.Conn, target string) {
		br := bufio.NewReader(c)
		br.ReadByte()
		n, _ := br.ReadByte()
		br.Discard(int(n))
		c.Write([]byte{5, method})
		if method == 2 {
			br.ReadByte()
			var up [2]string
			for i := range up {
				n, _ := br.ReadByte()
				b := make([]byte, n)
				io.ReadFull(br, b)
				up[i] = string(b)
			}
			if up != [2]string{"user", "pass"} {
				c.Write([]byte{1, 1})
				return
			}
			c.Write([]byte{1, 0})
		}
		h := make([]byte, 5)
		if _, err := io.ReadFull(br, h); err != nil {
			return
		}
		b := make([]byte, int(h[4])+2)
		io.ReadFull(br, b)
		if h[3] != 3 || string(b[:len(b)-2]) != "web.test" || b[len(b)-1] != 81 {
			c.Write([]byte{5, 99, 0, 1})
			return
		}
		c.Write([]byte{5, answer, 0, 1, 1, 2, 3, 4, 0, 80})
		if answer != 0 {
			return
		}
		up, err := net.Dial("tcp", target)
		if err != nil {
			return
		}
		go func() { io.Copy(up, br); up.Close() }()
		io.Copy(c, up)
	}
}

// httpRawH2 holds the scripted HTTP/2 answers for the HTTP client.
func httpRawH2() {
	raw := func(name string, s []http2.Setting, f func(h *h2srv, id uint32, n, conn int), script func(e *cenv, p *proc) string, cli ...string) {
		cl("client/http/raw/"+name, "http", func(e *cenv) []string {
			return append([]string{"endpoint=https://" + e.listen(func(c net.Conn, conn int) {
				t := tls.Server(c, webTLS("server", "h2"))
				defer t.Close()
				if t.Handshake() != nil {
					return
				}
				h := serveRaw(t, s...)
				h.each(func(id uint32, n int) { f(h, id, n, conn) })
			}), "ca_file=" + cf("ca.crt")}, cli...)
		}, script)
	}
	fine := func(h *h2srv, id uint32, text string) {
		h.headers(id, false, ":status", "200", "content-length", strconv.Itoa(len(text)))
		h.data(id, true, []byte(text))
	}
	then := func(e *cenv, p *proc) string {
		return p.do("timeout=2500", "body=x") + p.do("timeout=2500", "body=y") + p.do("timeout=2500", "method=HEAD")
	}
	first := func(name string, f func(h *h2srv, id uint32)) {
		raw(name, nil, func(h *h2srv, id uint32, n, conn int) {
			if n == 0 && conn == 0 {
				f(h, id)
				return
			}
			fine(h, id, "fine")
		}, then)
	}
	first("fine", func(h *h2srv, id uint32) { fine(h, id, "one") })
	first("trailers", func(h *h2srv, id uint32) {
		h.headers(id, false, ":status", "200")
		h.data(id, false, []byte("a"))
		h.headers(id, true, "x-t", "1")
	})
	first("trailers-open", func(h *h2srv, id uint32) { h.headers(id, false, ":status", "200"); h.headers(id, false, "x-t", "1") })
	first("trailers-pseudo", func(h *h2srv, id uint32) { h.headers(id, false, ":status", "200"); h.headers(id, true, ":status", "1") })
	first("no-status", func(h *h2srv, id uint32) { h.headers(id, true, "a", "b") })
	first("bad-status", func(h *h2srv, id uint32) { h.headers(id, true, ":status", "x") })
	first("odd-status", func(h *h2srv, id uint32) { h.headers(id, true, ":status", "7") })
	first("informational", func(h *h2srv, id uint32) { h.headers(id, false, ":status", "103", "link", "x"); fine(h, id, "after") })
	first("informational-end", func(h *h2srv, id uint32) { h.headers(id, true, ":status", "100") })
	first("data-first", func(h *h2srv, id uint32) { h.data(id, true, []byte("x")) })
	first("length-over", func(h *h2srv, id uint32) {
		h.headers(id, false, ":status", "200", "content-length", "2")
		h.data(id, true, []byte("abcdef"))
	})
	first("length-under", func(h *h2srv, id uint32) {
		h.headers(id, false, ":status", "200", "content-length", "20")
		h.data(id, true, []byte("abc"))
	})
	first("length-none", func(h *h2srv, id uint32) { h.headers(id, true, ":status", "200", "content-length", "20") })
	first("length-twice", func(h *h2srv, id uint32) {
		h.headers(id, false, ":status", "200", "content-length", "1", "content-length", "2")
		h.data(id, true, []byte("abc"))
	})
	first("length-bad", func(h *h2srv, id uint32) {
		h.headers(id, false, ":status", "200", "content-length", "zz")
		h.data(id, true, []byte("abc"))
	})
	first("uppercase", func(h *h2srv, id uint32) { h.headers(id, true, ":status", "200", "X-Up", "1") })
	first("gzip", func(h *h2srv, id uint32) {
		h.headers(id, false, ":status", "200", "content-encoding", "gzip", "content-length", "9999")
		h.data(id, true, gz([]byte("zipped")))
	})
	first("gzip-bad", func(h *h2srv, id uint32) {
		h.headers(id, false, ":status", "200", "content-encoding", "gzip")
		h.data(id, true, []byte("0123456789abcdef"))
	})
	for _, code := range []http2.ErrCode{0, 1, 2, 3, 5, 7, 8, 11, 13, 99} {
		first(fmt.Sprintf("reset-%d", code), func(h *h2srv, id uint32) { h.f.WriteRSTStream(id, code) })
		first(fmt.Sprintf("reset-body-%d", code), func(h *h2srv, id uint32) {
			h.headers(id, false, ":status", "200")
			h.data(id, false, []byte("part"))
			time.Sleep(50 * time.Millisecond)
			h.f.WriteRSTStream(id, code)
		})
	}
	first("goaway-0", func(h *h2srv, id uint32) { h.f.WriteGoAway(0, 0, nil) })
	first("goaway-0-error", func(h *h2srv, id uint32) { h.f.WriteGoAway(0, http2.ErrCodeInternal, []byte("why")) })
	first("goaway-then-answer", func(h *h2srv, id uint32) {
		h.f.WriteGoAway(id, 0, nil)
		time.Sleep(50 * time.Millisecond)
		fine(h, id, "late")
	})
	first("goaway-hangup", func(h *h2srv, id uint32) {
		h.f.WriteGoAway(id, http2.ErrCodeEnhanceYourCalm, []byte("slow \"down\""))
		time.Sleep(50 * time.Millisecond)
		h.c.Close()
	})
	first("hangup", func(h *h2srv, id uint32) { h.c.Close() })
	first("hangup-body", func(h *h2srv, id uint32) {
		h.headers(id, false, ":status", "200")
		h.data(id, false, []byte("part"))
		time.Sleep(50 * time.Millisecond)
		h.c.Close()
	})
	first("garbage", func(h *h2srv, id uint32) { io.WriteString(h.c, strings.Repeat("GARBAGE ", 20)) })
	first("push", func(h *h2srv, id uint32) {
		h.f.WritePushPromise(http2.PushPromiseParam{StreamID: id, PromiseID: 2, BlockFragment: h.block(":method", "GET"), EndHeaders: true})
	})
	first("window-zero", func(h *h2srv, id uint32) { h.f.WriteWindowUpdate(id, 0) })
	first("window-zero-conn", func(h *h2srv, id uint32) { h.f.WriteWindowUpdate(0, 0) })
	first("bad-hpack", func(h *h2srv, id uint32) {
		h.f.WriteHeaders(http2.HeadersFrameParam{StreamID: id, BlockFragment: []byte{0xff, 0xff, 0xff}, EndHeaders: true})
	})
	first("bad-settings", func(h *h2srv, id uint32) {
		h.f.WriteSettings(http2.Setting{ID: http2.SettingInitialWindowSize, Val: 1 << 31})
	})
	first("silence", func(h *h2srv, id uint32) {})
	first("big-head", func(h *h2srv, id uint32) {
		b := h.block(":status", "200", "x-a", strings.Repeat("a", 1<<20), "x-b", strings.Repeat("b", 1<<20))
		h.f.WriteHeaders(http2.HeadersFrameParam{StreamID: id, BlockFragment: b[:16000]})
		for b = b[16000:]; len(b) > 16000; b = b[16000:] {
			h.f.WriteContinuation(id, false, b[:16000])
		}
		h.f.WriteContinuation(id, true, b)
	})
	raw("limited", []http2.Setting{{ID: http2.SettingMaxConcurrentStreams, Val: 1}}, func(h *h2srv, id uint32, n, conn int) {
		time.Sleep(30 * time.Millisecond)
		fine(h, id, "x")
	}, func(e *cenv, p *proc) string { return p.do("body=x") + p.many("threads=4", "n=4", "do=x") })
	raw("header-limit", []http2.Setting{{ID: http2.SettingMaxHeaderListSize, Val: 400}}, func(h *h2srv, id uint32, n, conn int) { fine(h, id, "x") }, func(e *cenv, p *proc) string {
		return p.do("body=x") + p.do("body=x", "h=X-Long:"+strings.Repeat("l", 500)) + p.do("body=x")
	})
	raw("ping", nil, func(h *h2srv, id uint32, n, conn int) {
		if conn == 0 && n == 1 {
			// Never answers again, not even pings.
			io.Copy(io.Discard, h.c)
			return
		}
		fine(h, id, "ok")
	}, func(e *cenv, p *proc) string {
		o := p.do("body=x")
		r := p.call("body=x", "timeout=8000")
		return o + r.text + fmt.Sprintf(" %v\n", r.ms > 900 && r.ms < 1600) + p.do("body=x")
	}, "read_idle=500", "ping_timeout=500")
}

var _ = sort.Strings
