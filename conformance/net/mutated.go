package main

import (
	"bufio"
	"bytes"
	"crypto/tls"
	"fmt"
	"math/rand"
	"net"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/http2"
)

// Damaged input whose outcome is compared with Go's. The damage depends on the seed alone, so both
// sides see the same bytes.

var bits = []string{"\r\n", "\n", "\r", " ", "\t", ":", ",", ";", "=", "\"", "0", "-1", "+", "\x00", "\x7f", "\xff", "é", "%", "%00", "%2F", "//", "?", "#", "@", "HTTP/1.0", "HTTP/1.1",
	"chunked", "Content-Length: 3\r\n", "Transfer-Encoding: chunked\r\n", "Connection: close\r\n", "Connection: keep-alive\r\n", "Host: x\r\n", "Expect: 100-continue\r\n", "Content-Encoding: gzip\r\n", "\r\n\r\n"}

func mutate(r *rand.Rand, b []byte) []byte {
	b = bytes.Clone(b)
	for range 1 + r.Intn(3) {
		if len(b) == 0 {
			return []byte("x")
		}
		k := r.Intn(len(b))
		switch r.Intn(6) {
		case 0:
			b[k] = byte(r.Intn(256))
		case 1:
			b[k] ^= 1 << r.Intn(8)
		case 2:
			b = append(b[:k:k], b[min(len(b), k+1+r.Intn(8)):]...)
		case 3:
			e := min(len(b), k+1+r.Intn(12))
			b = append(b[:e:e], b[k:]...)
		case 4:
			b = append(b[:k:k], append([]byte(bits[r.Intn(len(bits))]), b[k:]...)...)
		case 5:
			if r.Intn(4) == 0 {
				b = b[:k]
			}
		}
	}
	return b
}

var unread = regexp.MustCompile(`(?m)^(\w+ "grpc: .*) t=\{.*?\}`)

// shown is a reply with bytes that are not UTF-8 as U+FFFD, the form this package's texts have, and
// the lengths of such replies left out.
func shown(s string) string {
	parts := strings.Split(string([]rune(s)), "\nHTTP/1.")
	for i, p := range parts {
		if strings.ContainsRune(p, '\ufffd') {
			parts[i] = lengths.ReplaceAllString(p, "$1=N")
		}
	}
	return strings.Join(parts, "\nHTTP/1.")
}

var lengths = regexp.MustCompile(`(len|Content-Length)(=|: )\d+`)

// drip sends b frame by frame, as the peer will cut it up, with time to react in between: grpc-go
// and net/http lose queued replies when a later frame breaks the connection. False, with nothing
// sent, for a frame that only net/http takes, which offers 1 MiB where this server offers 16 KiB.
func drip(c net.Conn, b []byte, web bool) bool {
	var parts [][]byte
	for len(b) > 0 {
		n := len(b)
		if n >= 9 {
			size := int(b[0])<<16 | int(b[1])<<8 | int(b[2])
			if web && size > 16384 && size <= 1<<20 {
				return false
			}
			n = min(n, 9+size)
		}
		parts = append(parts, b[:n])
		b = b[n:]
	}
	for _, p := range parts {
		c.Write(p)
		time.Sleep(12 * time.Millisecond)
	}
	return true
}

func shortQuote(b []byte) string {
	if len(b) > 400 {
		b = b[:400]
	}
	return strconv.Quote(string(b))
}

// seedBase moves every seed, for longer runs with fresh damage.
var seedBase = new(int64)

// showSent prints the damaged answers the scripted servers send.
var showSent = new(bool)

// alone tells whether every damaged h2 answer of a seed gets a connection of its own, which ends
// after it. Otherwise one connection carries them all, and with it whatever the damage left behind.
func alone(seed int64) bool { return seed < 30 }

func mutatedCases() {
	body := func(kind string) string { return string(pack(kind, []byte("some words, some more words"))) }
	asks := []string{
		"GET /a/b%20c?q=1&r HTTP/1.1\r\nHost: h.test:80\r\nAccept: */*\r\nX-Do: see\r\n\r\n",
		post("Content-Type: application/json\r\n", "{\"a\": 1}"),
		"POST /v1/x HTTP/1.1\r\nHost: h\r\nTransfer-Encoding: chunked\r\nTrailer: X-T\r\n\r\n5;a=b\r\nhello\r\nA\r\n0123456789\r\n0\r\nX-T: 1\r\n\r\n",
		post("Content-Encoding: gzip\r\nX-A: 1\r\n", body("gzip")), post("Content-Encoding: snappy\r\n", body("snappy")), post("Content-Encoding: zlib\r\n", body("zlib")),
		"POST http://h/v1/x HTTP/1.0\r\nContent-Length: 2\r\nConnection: keep-alive\r\n\r\nhi" + post("", "next"),
	}
	for seed := int64(0); seed < 40; seed++ {
		add(fmt.Sprintf("http1/mutated/%02d", seed), "http", nil, func(t *target) string {
			r := rand.New(rand.NewSource(*seedBase*100000 + 1000 + seed))
			var o strings.Builder
			for range 40 {
				b := mutate(r, []byte(asks[r.Intn(len(asks))]))
				fmt.Fprintf(&o, "%s => %s\n", shortQuote(b), strconv.Quote(shown(talk(t, 1500*time.Millisecond, 0, string(b), "EOF"))))
			}
			return o.String()
		})
	}

	// Every request travels alone: a connection carries one, whole or damaged, behind a sound start.
	damaged := func(kind string, seed int64, open func() *h2raw, ask func(h *h2raw, r *rand.Rand)) string {
		out := make([]string, 25)
		var wg sync.WaitGroup
		for i := range out {
			wg.Add(1)
			go func() {
				defer wg.Done()
				out[i] = guard(func() string {
					h := open()
					defer h.c.Close()
					r := rand.New(rand.NewSource(*seedBase*100000 + 4000 + seed*100 + int64(i)))
					var b bytes.Buffer
					was := h.f
					h.f = http2.NewFramer(&b, h.c)
					h.f.AllowIllegalWrites = true
					ask(h, r)
					h.f = was
					sent := mutate(r, b.Bytes())
					if !drip(h.c, sent, kind == "http") {
						return fmt.Sprintf("%d %x => larger than one side allows", i, sent)
					}
					return fmt.Sprintf("%d %x => %s", i, sent, strings.ReplaceAll(h.drain(), "\n", " / "))
				})
			}()
		}
		wg.Wait()
		return kind + "\n" + strings.Join(out, "\n")
	}
	for seed := int64(0); seed < 40; seed++ {
		add(fmt.Sprintf("raw/mutated/%02d", seed), "grpc", nil, func(t *target) string {
			return damaged("grpc", seed, func() *h2raw { return openRaw(t, nil).hello() }, func(h *h2raw, r *rand.Rand) {
				if r.Intn(3) == 0 {
					h.f.WritePing(false, [8]byte{1, 2, 3})
					h.f.WriteWindowUpdate(0, 100)
					h.f.WritePriority(1, http2.PriorityParam{Weight: 3})
				}
				h.headers(1, false, grpcHead("k-bin", "AQI", "x-a", "b")...)
				h.data(1, false, msg(0, []byte("some words")))
				h.data(1, true, nil)
			}) + alive(t)
		})
		add(fmt.Sprintf("https/mutated-h2/%02d", seed), "http", serverCert("server"), func(t *target) string {
			return damaged("http", seed, func() *h2raw {
				return openRaw(t, clientCfg(func(c *tls.Config) { c.NextProtos = []string{"h2"} })).hello()
			}, func(h *h2raw, r *rand.Rand) {
				if r.Intn(3) == 0 {
					h.f.WritePing(false, [8]byte{1, 2, 3})
					h.f.WriteWindowUpdate(0, 100)
					h.f.WritePriority(1, http2.PriorityParam{Weight: 3})
				}
				h.headers(1, false, ":method", "POST", ":scheme", "https", ":path", "/p?q", ":authority", "h", "content-length", "10", "x-do", "see", "x-a", "b")
				h.data(1, false, []byte("some "))
				h.data(1, true, []byte("words"))
			})
		})
	}

	ok := "HTTP/1.1 200 OK\r\n"
	answers := []string{
		ok + "Content-Length: 5\r\nX-A: b\r\nX-A: c\r\n\r\nhello", ok + "Transfer-Encoding: chunked\r\nTrailer: X-T\r\n\r\n5;a=b\r\nhello\r\nA\r\n0123456789\r\n0\r\nX-T: 1\r\n\r\n",
		"HTTP/1.0 503 Busy\r\nRetry-After: 3\r\n\r\nlater", "HTTP/1.1 100 Continue\r\n\r\n" + ok + "Content-Length: 2\r\n\r\nhi", ok + "Content-Encoding: gzip\r\nPragma: no-cache\r\n\r\n" + body("gzip"),
	}
	const each = 25
	run := func(e *cenv, p *proc) string {
		o := ""
		for i := range each {
			o += fmt.Sprint(i, " ") + p.do("method=GET", fmt.Sprintf("url=/%d", i), "timeout=1000")
		}
		return o
	}
	for seed := int64(0); seed < 40; seed++ {
		cl(fmt.Sprintf("client/http/mutated/%02d", seed), "http", func(e *cenv) []string {
			r := rand.New(rand.NewSource(*seedBase*100000 + 2000 + seed))
			var list [][]byte
			for range each {
				list = append(list, mutate(r, []byte(answers[r.Intn(len(answers))])))
			}
			return []string{"endpoint=http://" + e.listen(func(c net.Conn, _ int) {
				q, err := http.ReadRequest(bufio.NewReader(c))
				if err != nil {
					return
				}
				i, _ := strconv.Atoi(q.URL.Path[1:])
				if *showSent {
					fmt.Fprintf(os.Stderr, "sent seed=%d request=%d %q\n", seed, i, list[i])
				}
				c.Write(list[i])
			})}
		}, run)
	}

	// frames answers request i of a seed with damaged frames.
	frames := func(h *h2srv, seed int64, id uint32, answer func(h *h2srv, id uint32, r *rand.Rand)) {
		i, _ := strconv.Atoi(h.path[strings.LastIndexByte(h.path, '/')+1:])
		r := rand.New(rand.NewSource(*seedBase*100000 + 3000 + seed*100 + int64(i)))
		var out bytes.Buffer
		was := h.f
		h.f = http2.NewFramer(&out, h.c)
		h.f.AllowIllegalWrites = true
		answer(h, id, r)
		h.f = was
		sent := mutate(r, out.Bytes())
		if *showSent {
			fmt.Fprintf(os.Stderr, "sent seed=%d request=%d %x\n", seed, i, sent)
		}
		h.c.Write(sent)
		if alone(seed) {
			h.c.(interface{ CloseWrite() error }).CloseWrite()
		}
	}
	// pause lets the end of a connection arrive before the next request.
	pause := func(seed int64) {
		if alone(seed) {
			time.Sleep(10 * time.Millisecond)
		}
	}
	for seed := int64(0); seed < 40; seed++ {
		cl(fmt.Sprintf("client/raw/mutated/%02d", seed), "grpc", func(e *cenv) []string {
			return []string{"insecure=true", "endpoint=" + e.listen(func(c net.Conn, _ int) {
				h := serveRaw(c)
				h.mute = true
				h.each(func(id uint32, _ int) {
					frames(h, seed, id, func(h *h2srv, id uint32, r *rand.Rand) {
						if r.Intn(4) == 0 {
							h.headers(id, true, append(okHead, "grpc-status", "8", "grpc-message", "too %C3%A9 much", "x-t", "1")...)
							return
						}
						h.headers(id, false, append(okHead, "x-a", "b", "x-bin", "AAEC")...)
						h.data(id, false, msg(0, []byte("hello there")))
						h.headers(id, true, "grpc-status", "0", "x-t", "1")
					})
				})
			})}
		}, func(e *cenv, p *proc) string {
			o := ""
			for i := range each {
				// Whether trailers right behind an unreadable message are still seen is a race in grpc-go.
				o += fmt.Sprint(i, " ") + unread.ReplaceAllString(p.do(fmt.Sprintf("method=/x/%d", i), "timeout=400", "wfr=true", "body=x"), "$1 t={}")
				pause(seed)
			}
			return o
		})
		cl(fmt.Sprintf("client/http/mutated-h2/%02d", seed), "http", func(e *cenv) []string {
			return []string{"ca_file=" + cf("ca.crt"), "endpoint=https://" + e.listen(func(c net.Conn, _ int) {
				t := tls.Server(c, webTLS("server", "h2"))
				defer t.Close()
				if t.Handshake() != nil {
					return
				}
				h := serveRaw(t)
				h.mute = true
				h.each(func(id uint32, _ int) {
					frames(h, seed, id, func(h *h2srv, id uint32, r *rand.Rand) {
						h.headers(id, false, ":status", "200", "content-length", "11", "x-a", "b")
						h.data(id, false, []byte("hello "))
						h.data(id, true, []byte("there"))
					})
				})
			})}
		}, func(e *cenv, p *proc) string {
			o := ""
			for i := range each {
				o += fmt.Sprint(i, " ") + p.do("method=GET", fmt.Sprintf("url=/%d", i), "timeout=400")
				pause(seed)
			}
			return o
		})
	}
}
