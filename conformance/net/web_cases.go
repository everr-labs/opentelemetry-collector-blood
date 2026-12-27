package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"math/rand"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/golang/snappy"
	"github.com/klauspost/compress/zstd"
	"github.com/pierrec/lz4/v4"
	"golang.org/x/net/http2"
)

func headText(h http.Header) string {
	var l []string
	for k, vs := range h {
		if k == "Date" {
			vs = []string{"D"}
		}
		for _, v := range vs {
			l = append(l, k+": "+v)
		}
	}
	sort.Strings(l)
	return strings.Join(l, "\n")
}

// talk writes the pieces to a plain connection and describes every response that comes back.
func talk(t *target, wait time.Duration, pause time.Duration, pieces ...string) string {
	network := "tcp"
	if strings.HasPrefix(t.addr, "/") {
		network = "unix"
	}
	c, err := net.Dial(network, t.addr)
	must(err)
	defer c.Close()
	go func() {
		for i, p := range pieces {
			if i > 0 {
				time.Sleep(pause)
			}
			if p == "EOF" {
				c.(interface{ CloseWrite() error }).CloseWrite()
				return
			}
			io.WriteString(c, p)
		}
	}()
	var all bytes.Buffer
	state := "closed"
	local := c.LocalAddr().String()
	for {
		c.SetReadDeadline(time.Now().Add(wait))
		b := make([]byte, 65536)
		n, err := c.Read(b)
		all.Write(b[:n])
		if err != nil {
			if ne, ok := err.(net.Error); ok && ne.Timeout() {
				state = "open"
			}
			break
		}
	}
	methods := []string{}
	for _, l := range strings.Split(strings.Join(pieces, ""), "\r\n") {
		if strings.Contains(l, " HTTP/1") {
			methods = append(methods, strings.SplitN(l, " ", 2)[0])
		}
	}
	r := bufio.NewReader(&all)
	s := ""
	for i := 0; ; i++ {
		if _, err := r.Peek(1); err != nil {
			break
		}
		m := "GET"
		if i < len(methods) {
			m = methods[i]
		}
		rsp, err := http.ReadResponse(r, &http.Request{Method: m})
		if err != nil {
			rest, _ := io.ReadAll(r)
			s += fmt.Sprintf("UNPARSED %v %q\n", err, rest)
			break
		}
		if rsp.StatusCode == 100 {
			i--
		}
		b, err := io.ReadAll(rsp.Body)
		s += fmt.Sprintf("%s %s close=%v len=%d\n%s\n[%s] %v\n", rsp.Proto, rsp.Status, rsp.Close, rsp.ContentLength, headText(rsp.Header), shortBody(b), err)
	}
	return strings.ReplaceAll(strings.ReplaceAll(s, local, "LOCAL"), t.addr, "ADDR") + state
}

func http1(name string, o []string, pieces ...string) {
	add("http1/"+name, "http", o, func(t *target) string {
		s := talk(t, 400*time.Millisecond, 60*time.Millisecond, pieces...)
		return strings.ReplaceAll(s, t.addr, "ADDR") + webAlive(t)
	})
}

func webAlive(t *target) string {
	return "\nafter: " + talk(t, 2*time.Second, 0, "POST /a HTTP/1.1\r\nHost: x\r\nConnection: close\r\nContent-Length: 5\r\n\r\nalive")
}

func pack(kind string, b []byte) []byte {
	var o bytes.Buffer
	var w io.WriteCloser
	switch kind {
	case "gzip":
		w = gzip.NewWriter(&o)
	case "zlib", "deflate":
		w = zlib.NewWriter(&o)
	case "zstd":
		w, _ = zstd.NewWriter(&o)
	case "snappy":
		w = snappy.NewBufferedWriter(&o)
	case "x-snappy-framed":
		w = snappy.NewBufferedWriter(&o)
	case "lz4":
		w = lz4.NewWriter(&o)
	case "snappy-block":
		return snappy.Encode(nil, b)
	default:
		return b
	}
	w.Write(b)
	w.Close()
	return o.Bytes()
}

func post(more string, body string) string {
	return fmt.Sprintf("POST /v1/x HTTP/1.1\r\nHost: h\r\nContent-Length: %d\r\n%s\r\n%s", len(body), more, body)
}

func webCases() {
	get := "GET / HTTP/1.1\r\nHost: h\r\n"
	http1("get", nil, get+"\r\n")
	http1("see", nil, get+"X-Do: see\r\nx-lower: v\r\nX-Two: 1\r\nX-Two: 2\r\n\r\n")
	http1("post", nil, post("", "hello"))
	http1("post-ct", nil, post("Content-Type: application/json\r\n", "{}"))
	http1("pipeline", nil, post("", "one")+post("", "two")+get+"\r\n"+post("X-Do: sleep 60\r\n", "three")+post("", "four"))
	http1("pipeline-close", nil, post("Connection: close\r\n", "one")+post("", "two"))
	http1("split", nil, "PO", "ST / HT", "TP/1.1\r", "\nHost: h\r\nContent-", "Length: 6\r\n\r\nab", "cd", "ef")
	http1("chunked", nil, "POST / HTTP/1.1\r\nHost: h\r\nTransfer-Encoding: chunked\r\nX-Do: see\r\n\r\n5\r\nhello\r\n6;ext=1\r\n world\r\n0\r\n\r\n", get+"\r\n")
	http1("chunked-echo", nil, "POST / HTTP/1.1\r\nHost: h\r\nTransfer-Encoding: chunked\r\n\r\n5\r\nhello\r\nA\r\n0123456789\r\n0\r\nX-T: 1\r\n\r\n")
	http1("chunked-split", nil, "POST / HTTP/1.1\r\nHost: h\r\nTransfer-Encoding: chunked\r\n\r\n", "5\r", "\nhel", "lo", "\r\n0", "\r\n", "\r\n")
	for n, b := range map[string]string{"bad-size": "zz\r\nhello\r\n0\r\n\r\n", "no-crlf": "5\r\nhelloX0\r\n\r\n", "huge": "fffffffffffffffff\r\nhello", "lf-only": "5\nhello\n0\n\n", "neg": "-5\r\nhello\r\n0\r\n\r\n", "empty-size": "\r\nhello", "bad-trailer": "1\r\na\r\n0\r\nbad trailer\r\n\r\n"} {
		http1("chunked-"+n, nil, "POST / HTTP/1.1\r\nHost: h\r\nTransfer-Encoding: chunked\r\n\r\n"+b, get+"\r\n")
	}
	http1("te-and-cl", nil, "POST / HTTP/1.1\r\nHost: h\r\nContent-Length: 3\r\nTransfer-Encoding: chunked\r\nX-Do: see\r\n\r\n5\r\nhello\r\n0\r\n\r\n")
	http1("te-gzip", nil, "POST / HTTP/1.1\r\nHost: h\r\nTransfer-Encoding: gzip\r\n\r\n")
	for n, v := range map[string]string{"bad": "8:", "minus": "-1", "empty": "", "two": "3\r\nContent-Length: 4", "same": "3\r\nContent-Length: 3", "huge": "99999999999999999999"} {
		http1("te-and-cl-"+n, nil, "POST / HTTP/1.1\r\nHost: h\r\nContent-Length: "+v+"\r\nTransfer-Encoding: chunked\r\n\r\n5\r\nhello\r\n0\r\n\r\n", get+"\r\n")
	}
	http1("te-list", nil, "POST / HTTP/1.1\r\nHost: h\r\nTransfer-Encoding: gzip, chunked\r\n\r\n0\r\n\r\n")
	http1("te-identity", nil, "POST / HTTP/1.1\r\nHost: h\r\nTransfer-Encoding: identity\r\n\r\n")
	http1("te-twice", nil, "POST / HTTP/1.1\r\nHost: h\r\nTransfer-Encoding: chunked\r\nTransfer-Encoding: chunked\r\n\r\n0\r\n\r\n")
	http1("te-http10", nil, "POST / HTTP/1.0\r\nHost: h\r\nTransfer-Encoding: chunked\r\n\r\n0\r\n\r\n")
	for _, v := range []string{"abc", "-1", "+3", "", "3, 3", "99999999999999999999", "0x3", " 3 ", "3 3"} {
		http1("cl/"+v, nil, "POST / HTTP/1.1\r\nHost: h\r\nContent-Length: "+v+"\r\n\r\nabc", get+"\r\n")
	}
	http1("cl-same-twice", nil, "POST / HTTP/1.1\r\nHost: h\r\nContent-Length: 3\r\nContent-Length: 3\r\n\r\nabc")
	http1("cl-differ", nil, "POST / HTTP/1.1\r\nHost: h\r\nContent-Length: 3\r\nContent-Length: 4\r\n\r\nabcd")
	http1("cl-get", nil, "GET / HTTP/1.1\r\nHost: h\r\nContent-Length: 3\r\n\r\nabc"+get+"\r\n")
	http1("no-host", nil, "GET / HTTP/1.1\r\n\r\n")
	http1("two-hosts", nil, "GET / HTTP/1.1\r\nHost: a\r\nHost: b\r\n\r\n")
	http1("empty-host", nil, "GET / HTTP/1.1\r\nHost:\r\nX-Do: see\r\n\r\n")
	http1("bad-host", nil, "GET / HTTP/1.1\r\nHost: a b\r\n\r\n")
	http1("bad-host-slash", nil, "GET / HTTP/1.1\r\nHost: a/b\r\nX-Do: see\r\n\r\n")
	for _, p := range []string{"HTTP/1.0", "HTTP/0.9", "HTTP/1.2", "HTTP/2.0", "HTTP/3.0", "HTTP/1", "HTTP/1.10", "http/1.1", "FOO", ""} {
		http1("proto/"+p, nil, "GET / "+p+"\r\nHost: h\r\nX-Do: see\r\n\r\n")
	}
	http1("http10-keepalive", nil, "GET / HTTP/1.0\r\nConnection: keep-alive\r\n\r\n"+"GET / HTTP/1.0\r\n\r\n")
	http1("connection-close", nil, get+"Connection: close\r\n\r\n")
	http1("connection-list", nil, get+"Connection: foo, Close\r\n\r\n")
	http1("connection-keep", nil, get+"Connection: keep-alive\r\n\r\n")
	for i, l := range []string{"GET /", "GET  / HTTP/1.1", " GET / HTTP/1.1", "GET / HTTP/1.1 x", "G@T / HTTP/1.1", "get / HTTP/1.1", "FOO / HTTP/1.1", "/ HTTP/1.1", "GET x HTTP/1.1", "GET http://other/p?q HTTP/1.1", "GET * HTTP/1.1", "OPTIONS * HTTP/1.1", "CONNECT a:1 HTTP/1.1", "CONNECT / HTTP/1.1", "GET /%zz HTTP/1.1", "GET /a%2Fb%20c?x=%zz&y HTTP/1.1", "GET //a/../b/./c HTTP/1.1", "GET /a\x7f HTTP/1.1", "GET /\xc3\xa9 HTTP/1.1", "GET /a#frag HTTP/1.1", "GET ? HTTP/1.1", "GET /? HTTP/1.1", "GET /a;b=c HTTP/1.1", "HEAD / HTTP/1.1", "PUT / HTTP/1.1", "DELETE / HTTP/1.1", "TRACE / HTTP/1.1", "GET http:/// HTTP/1.1", "GET http://u:p@h:9/x HTTP/1.1", "GET http://[::1 HTTP/1.1", "GET http://[::1]:80/x HTTP/1.1", "GET http://[1.2.3.4]/ HTTP/1.1", "GET http://a:b/ HTTP/1.1", "GET http://a%41/ HTTP/1.1", "GET http://a<b/ HTTP/1.1", "GET http://a^b/ HTTP/1.1", "GET http://u#p@h/ HTTP/1.1", "GET http://a%c3%a9/ HTTP/1.1", "GET /a b HTTP/1.1", "GET /:x HTTP/1.1", "GET /\x01 HTTP/1.1"} {
		http1(fmt.Sprintf("line/%02d %q", i, l), nil, l+"\r\nHost: h\r\nX-Do: see\r\n\r\n")
	}
	for i, l := range []string{"NoColon", ": empty", "A B: 1", "A : 1", " Lead: 1", "X: a\x00b", "X: a\x01b", "X: a\tb", "X: \xff\xfe", "X\xff: 1", "X:", "X:   padded   ", "X: a\r\n folded", "X: a\rb", "X(: 1", "X_y: 1", "Cookie: a=b\r\nCookie: c=d"} {
		http1(fmt.Sprintf("field/%02d %q", i, l), nil, get+"X-Do: see\r\n"+l+"\r\n\r\n")
	}
	http1("leading-crlf", nil, "\r\n"+get+"\r\n")
	http1("lf-only", nil, "GET / HTTP/1.1\nHost: h\nX-Do: see\n\n")
	http1("many-headers", nil, get+"X-Do: size 3\r\n"+strings.Repeat("X-A: 0123456789\r\n", 5000)+"\r\n")
	http1("head-too-large", nil, get+"X-A: "+strings.Repeat("a", 1<<20+8192)+"\r\n\r\n")
	http1("head-large-ok", nil, get+"X-Do: size 3\r\nX-A: "+strings.Repeat("a", 1<<20-300)+"\r\n\r\n")
	http1("uri-long", nil, "GET /"+strings.Repeat("a", 100000)+" HTTP/1.1\r\nHost: h\r\nX-Do: size 1\r\n\r\n")
	http1("garbage", nil, string(pattern(5000)))
	http1("garbage-line", nil, "\x16\x03\x01\x02\x00\x01\x00\x01\xfc\x03\x03garbage\r\n\r\n")
	http1("tls-hello", nil, "\x16\x03\x01\x00\x05hello")
	http1("h2-preface", nil, http2.ClientPreface)
	http1("expect", nil, "POST / HTTP/1.1\r\nHost: h\r\nExpect: 100-continue\r\nContent-Length: 3\r\n\r\n", "abc")
	http1("expect-eager", nil, "POST / HTTP/1.1\r\nHost: h\r\nExpect: 100-continue\r\nContent-Length: 3\r\n\r\nabc")
	http1("expect-other", nil, "POST / HTTP/1.1\r\nHost: h\r\nExpect: tea\r\nContent-Length: 3\r\n\r\nabc")
	http1("expect-get", nil, get+"Expect: 100-continue\r\n\r\n")
	http1("upgrade-h2c", nil, get+"Connection: Upgrade, HTTP2-Settings\r\nUpgrade: h2c\r\nHTTP2-Settings: AAMAAABkAAQAAP__\r\nX-Do: see\r\n\r\n")
	http1("short-body", nil, "POST / HTTP/1.1\r\nHost: h\r\nContent-Length: 10\r\n\r\nabc")
	http1("eof/start", nil, "EOF")
	http1("eof/line", nil, "GET / HT", "EOF")
	http1("eof/fields", nil, "GET / HTTP/1.1\r\nHo", "EOF")
	http1("eof/body", nil, "POST / HTTP/1.1\r\nHost: h\r\nContent-Length: 10\r\n\r\nabc", "EOF")
	http1("eof/chunk", nil, "POST / HTTP/1.1\r\nHost: h\r\nTransfer-Encoding: chunked\r\n\r\n5\r\nab", "EOF")
	http1("eof/chunk-size", nil, "POST / HTTP/1.1\r\nHost: h\r\nTransfer-Encoding: chunked\r\n\r\n5", "EOF")
	http1("eof/trailer", nil, "POST / HTTP/1.1\r\nHost: h\r\nTransfer-Encoding: chunked\r\n\r\n0\r\nX: 1\r\n", "EOF")
	http1("eof/trailer-start", nil, "POST / HTTP/1.1\r\nHost: h\r\nTransfer-Encoding: chunked\r\n\r\n0\r\n\r", "EOF")
	http1("eof/busy", nil, get+"X-Do: sleep 150\r\n\r\n", "EOF")
	http1("eof/busy-pipelined", nil, get+"X-Do: sleep 150\r\n\r\n"+post("", "next"), "EOF")
	http1("eof/after", nil, post("", "whole"), "EOF")
	http1("eof/over", []string{"max_body=2"}, "POST / HTTP/1.1\r\nHost: h\r\nContent-Length: 10\r\n\r\nabcd", "EOF")
	http1("options-star-body", nil, "OPTIONS * HTTP/1.1\r\nHost: h\r\nContent-Length: 3\r\n\r\nabc", get+"\r\n")
	http1("chunk-overhead", nil, "POST / HTTP/1.1\r\nHost: h\r\nTransfer-Encoding: chunked\r\n\r\n1;"+strings.Repeat("x", 3000)+"\r\na\r\n"+strings.Repeat("1;"+strings.Repeat("x", 3000)+"\r\na\r\n", 9)+"0\r\n\r\n")
	http1("chunk-long-line", nil, "POST / HTTP/1.1\r\nHost: h\r\nTransfer-Encoding: chunked\r\n\r\n1;"+strings.Repeat("x", 5000)+"\r\na\r\n0\r\n\r\n")
	http1("chunk-cr", nil, "POST / HTTP/1.1\r\nHost: h\r\nTransfer-Encoding: chunked\r\n\r\n1;\rx\r\na\r\n0\r\n\r\n")
	http1("only-gzip-plain", []string{"coding=gzip"}, post("", "x"))
	http1("coding-unknown-used", []string{"coding=nope"}, post("Content-Encoding: nope\r\n", "x"))
	http1("fail", nil, post("X-Do: fail 503 try later\r\n", "x"), get+"\r\n")
	http1("fail-head", nil, "HEAD / HTTP/1.1\r\nHost: h\r\nX-Do: fail 404 nope\r\n\r\n")
	http1("fail-204", nil, post("X-Do: fail 204 x\r\n", "x"))
	http1("fail-304", nil, post("X-Do: fail 304 x\r\n", "x"))
	http1("size", nil, get+"X-Do: size 300000\r\n\r\n")
	http1("size-head", nil, "HEAD / HTTP/1.1\r\nHost: h\r\nX-Do: size 300000\r\n\r\n")

	for _, faults := range []string{"false", "true"} {
		f := "faults=" + faults
		pre := "limit-" + faults + "/"
		http1(pre+"exact", []string{f, "max_body=10"}, post("", "0123456789"))
		http1(pre+"over", []string{f, "max_body=10"}, post("", "0123456789a"), get+"\r\n")
		http1(pre+"over-large", []string{f, "max_body=10"}, post("", strings.Repeat("a", 1<<20)))
		http1(pre+"chunked", []string{f, "max_body=10"}, "POST / HTTP/1.1\r\nHost: h\r\nTransfer-Encoding: chunked\r\n\r\n8\r\n01234567\r\n8\r\n01234567\r\n0\r\n\r\n", get+"\r\n")
		http1(pre+"zip", []string{f, "max_body=100"}, post("Content-Encoding: gzip\r\n", string(pack("gzip", make([]byte, 5000)))), get+"\r\n")
		http1(pre+"zip-ok", []string{f, "max_body=5000"}, post("Content-Encoding: gzip\r\n", string(pack("gzip", make([]byte, 5000)))))
		http1(pre+"zip-over", []string{f, "max_body=5"}, post("Content-Encoding: gzip\r\n", string(pack("gzip", pattern(5000)))))
		for _, k := range []string{"gzip", "zlib", "deflate", "zstd", "snappy", "snappy-block", "x-snappy-framed", "lz4", "identity", "br", "", "GZIP", "gzip, zstd"} {
			name := strings.TrimSuffix(k, "-block")
			for _, n := range []int{0, 5, 70000} {
				http1(fmt.Sprintf("%scoding/%s/%d", pre, k, n), []string{f}, post("Content-Encoding: "+name+"\r\n", string(pack(strings.ToLower(k), pattern(n)))), get+"\r\n")
			}
			http1(pre+"corrupt/"+k, []string{f}, post("Content-Encoding: "+name+"\r\n", "certainly not compressed data, any of it"), get+"\r\n")
			http1(pre+"cut/"+k, []string{f}, post("Content-Encoding: "+name+"\r\n", cut(pack(strings.ToLower(k), pattern(70000)))), get+"\r\n")
			http1(pre+"empty/"+k, []string{f}, post("Content-Encoding: "+name+"\r\n", ""), get+"\r\n")
		}
		http1(pre+"only-gzip", []string{f, "coding=gzip"}, post("Content-Encoding: zstd\r\n", string(pack("zstd", pattern(50)))))
		http1(pre+"only-gzip-ok", []string{f, "coding=gzip"}, post("Content-Encoding: gzip\r\n", string(pack("gzip", pattern(50)))))
		http1(pre+"see", []string{f}, post("Content-Encoding: gzip\r\nX-Do: see\r\n", string(pack("gzip", pattern(50)))))
	}
	http1("coding-unknown-config", []string{"coding=nope"}, post("", "x"))
	http1("response-headers", []string{"response_header=X-Extra:1", "response_header=server:mine"}, get+"\r\n", get+"X-Do: fail 500 x\r\n\r\n")

	preflight := func(o, m, h string) string {
		s := "OPTIONS /v1/x HTTP/1.1\r\nHost: h\r\n"
		if o != "" {
			s += "Origin: " + o + "\r\n"
		}
		if m != "" {
			s += "Access-Control-Request-Method: " + m + "\r\n"
		}
		if h != "" {
			s += "Access-Control-Request-Headers: " + h + "\r\n"
		}
		return s + "\r\n"
	}
	for i, c := range [][]string{
		{"origin=*"}, {"origin=http://a.b"}, {"origin=http://*.b"}, {"origin=http://a.b", "origin=https://c", "allow_header=X-A", "allow_header=x-b", "cors_max_age=7"},
		{"origin=*", "allow_header=*"}, {"origin=http://a.b", "expose_header=x-out", "expose_header=Y"}, {"origin=http://A.b", "cors_max_age=-1"},
	} {
		n := fmt.Sprintf("cors/%d/", i)
		http1(n+"simple", c, get+"Origin: http://a.b\r\n\r\n", get+"Origin: http://z\r\n\r\n", get+"\r\n")
		http1(n+"preflight", c, preflight("http://a.b", "POST", ""), preflight("http://a.b", "POST", "x-a"), preflight("http://a.b", "PUT", "x-a,x-b"), preflight("http://a.b", "FOO", "x-b, x-a"), preflight("http://z", "POST", ""), preflight("", "POST", ""), preflight("http://a.b", "", ""), preflight("http://a.b", "GET", "content-type"), preflight("http://x.b", "GET", "accept,content-type,x-requested-with"))
	}

	timing := func(name string, o []string, wait time.Duration, pause time.Duration, pieces ...string) {
		add("http1/time/"+name, "http", o, func(t *target) string {
			t0 := time.Now()
			s := talk(t, wait, pause, pieces...)
			d := time.Since(t0)
			return fmt.Sprintf("%s in %d", s, (d+100*time.Millisecond)/(200*time.Millisecond))
		})
	}
	timing("read-header", []string{"read_header_timeout=600"}, 2*time.Second, 0, "GET / HTTP/1.1\r\nHo")
	timing("read-header-nothing", []string{"read_header_timeout=600"}, 2*time.Second, 0, "")
	timing("read-body", []string{"read_timeout=600"}, 2*time.Second, 0, "POST / HTTP/1.1\r\nHost: h\r\nContent-Length: 10\r\n\r\nabc")
	timing("read-body-slow", []string{"read_timeout=600"}, 2*time.Second, 250*time.Millisecond, "POST / HTTP/1.1\r\nHost: h\r\nContent-Length: 10\r\n\r\n", "a", "b", "c", "d", "e", "f")
	timing("idle", []string{"idle_timeout=600"}, 2*time.Second, 0, get+"\r\n")
	timing("idle-from-read", []string{"idle_timeout=0", "read_timeout=600"}, 2*time.Second, 0, get+"\r\n")
	timing("idle-none", []string{"idle_timeout=0"}, 1*time.Second, 0, get+"\r\n")
	timing("write", []string{"write_timeout=300"}, 2*time.Second, 0, get+"X-Do: sleep 900\r\n\r\n")
	timing("second-request-late", []string{"idle_timeout=5000", "read_header_timeout=600"}, 2*time.Second, 900*time.Millisecond, get+"\r\n", get+"\r\n", "GET /")

	add("http/client", "http", nil, func(t *target) string {
		c := &http.Client{}
		defer c.CloseIdleConnections()
		s := ""
		for _, n := range []int{0, 1, 5000, 3 << 20, 20<<20 - 1, 20 << 20, 20<<20 + 1} {
			r, err := c.Post("http://"+t.addr+"/x", "application/x-protobuf", bytes.NewReader(pattern(n)))
			if err != nil {
				s += "error\n"
				continue
			}
			b, err := io.ReadAll(r.Body)
			r.Body.Close()
			s += fmt.Sprintln(r.Status, headText(r.Header), shortBody(b), err)
		}
		return s
	})
	add("http/many", "http", nil, func(t *target) string { return webMany("http://"+t.addr, &http.Transport{MaxIdleConnsPerHost: 64}) })
	add("http/disconnect", "http", nil, func(t *target) string {
		for i := 0; i < 4; i++ {
			c, err := net.Dial("tcp", t.addr)
			must(err)
			io.WriteString(c, get+"X-Do: wait\r\n\r\n")
			time.AfterFunc(100*time.Millisecond, func() { c.Close() })
		}
		time.Sleep(400 * time.Millisecond)
		return talk(t, 300*time.Millisecond, 0, get+"X-Do: cancelled\r\n\r\n")
	})
	add("http/slow-reader", "http", nil, func(t *target) string {
		c, err := net.Dial("tcp", t.addr)
		must(err)
		defer c.Close()
		c.(*net.TCPConn).SetReadBuffer(4096)
		io.WriteString(c, get+"X-Do: size 3000000\r\nConnection: close\r\n\r\n")
		time.Sleep(200 * time.Millisecond)
		r, err := http.ReadResponse(bufio.NewReader(slowConn{c}), nil)
		must(err)
		b, err := io.ReadAll(r.Body)
		return fmt.Sprint(shortBody(b), err)
	})
	add("http/unix", "http", []string{"transport=unix", "endpoint=" + sock("http")}, func(t *target) string {
		return talk(t, 300*time.Millisecond, 0, get+"X-Do: see\r\n\r\n")
	})
	add("stop/http-idle", "http", nil, func(t *target) string {
		c, err := net.Dial("tcp", t.addr)
		must(err)
		defer c.Close()
		io.WriteString(c, get+"\r\n")
		r, err := http.ReadResponse(bufio.NewReader(c), nil)
		must(err)
		time.Sleep(50 * time.Millisecond)
		s := r.Status + t.stop(3000)
		c.SetReadDeadline(time.Now().Add(time.Second))
		_, err = c.Read(make([]byte, 1))
		return s + fmt.Sprint(err)
	})
	add("stop/http-busy", "http", nil, func(t *target) string {
		ch := make(chan string)
		go func() { ch <- talk(t, 1500*time.Millisecond, 0, get+"X-Do: sleep 500\r\n\r\n"+get+"\r\n") }()
		time.Sleep(150 * time.Millisecond)
		return t.stop(5000) + <-ch
	})
	add("stop/http-deadline", "http", nil, func(t *target) string {
		ch := make(chan string)
		go func() { ch <- talk(t, 2500*time.Millisecond, 0, get+"X-Do: wait 20000\r\n\r\n") }()
		time.Sleep(150 * time.Millisecond)
		return t.stop(300) + <-ch
	})
	for seed := int64(0); seed < 40; seed++ {
		add(fmt.Sprintf("http1/fuzz/%02d", seed), "http", nil, func(t *target) string {
			r := rand.New(rand.NewSource(seed))
			seeds := []string{post("Content-Encoding: gzip\r\n", string(pack("gzip", pattern(300)))), "POST / HTTP/1.1\r\nHost: h\r\nTransfer-Encoding: chunked\r\n\r\n5\r\nhello\r\nA\r\n0123456789\r\n0\r\nX-T: 1\r\n\r\n", post("Content-Encoding: zstd\r\n", string(pack("zstd", pattern(300)))), post("Content-Encoding: snappy\r\n", string(pack("snappy", pattern(300)))), post("Content-Encoding: lz4\r\n", string(pack("lz4", pattern(300)))), post("Content-Encoding: deflate\r\n", string(pack("zlib", pattern(300))))}
			for i := 0; i < 60; i++ {
				c, err := net.Dial("tcp", t.addr)
				if err != nil {
					return err.Error()
				}
				go io.Copy(io.Discard, c)
				b := []byte(seeds[r.Intn(len(seeds))])
				for j := 0; j < 1+r.Intn(4); j++ {
					switch r.Intn(3) {
					case 0:
						b[r.Intn(len(b))] = byte(r.Intn(256))
					case 1:
						k := r.Intn(len(b))
						b = append(b[:k:k], b[min(len(b), k+r.Intn(20)):]...)
					case 2:
						k := r.Intn(len(b))
						b = append(b[:k:k], append([]byte(strings.Repeat(string(b[k:min(len(b), k+4)]), r.Intn(5))), b[k:]...)...)
					}
					if len(b) == 0 {
						b = []byte("x")
					}
				}
				c.Write(b)
				if r.Intn(2) == 0 {
					c.Write(b)
				}
				c.Close()
			}
			return webAlive(t)
		})
	}
}

func cut(b []byte) string { return string(b[:len(b)*2/3]) }

func webMany(base string, tr *http.Transport) string {
	defer tr.CloseIdleConnections()
	c := &http.Client{Transport: tr}
	var wg sync.WaitGroup
	var mu sync.Mutex
	bad := map[string]int{}
	for g := 0; g < 64; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := rand.New(rand.NewSource(int64(g)))
			for i := 0; i < 60; i++ {
				in := pattern(r.Intn(60000))
				kind := []string{"", "gzip", "zstd", "snappy-block", "lz4"}[r.Intn(5)]
				rq, _ := http.NewRequestWithContext(context.Background(), "POST", base+"/m", bytes.NewReader(pack(kind, in)))
				if kind != "" {
					rq.Header.Set("Content-Encoding", strings.TrimSuffix(kind, "-block"))
				}
				if r.Intn(20) == 0 {
					rq.Header.Set("X-Do", "sleep 3")
				}
				rs, err := c.Do(rq)
				var out []byte
				st := 0
				if err == nil {
					out, err = io.ReadAll(rs.Body)
					rs.Body.Close()
					st = rs.StatusCode
				}
				if err != nil || st != 200 || !bytes.Equal(in, out) {
					mu.Lock()
					bad[fmt.Sprint(err, st, kind)]++
					mu.Unlock()
				}
			}
		}()
	}
	wg.Wait()
	return fmt.Sprint(bad)
}

var _ = tls.VersionTLS12
