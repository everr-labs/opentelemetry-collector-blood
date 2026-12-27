package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/http2"
	"golang.org/x/net/http2/hpack"
)

// h2srv is a scripted HTTP/2 server connection.
type h2srv struct {
	h2raw
	path string // of the latest request
	mute bool   // PING and DATA go unanswered
	mu   sync.Mutex
}

// serveRaw reads the client's preface, sends SETTINGS and leaves the rest to the script.
func serveRaw(c net.Conn, s ...http2.Setting) *h2srv {
	h := &h2srv{h2raw: h2raw{c: c, f: http2.NewFramer(c, c)}}
	h.f.AllowIllegalReads, h.f.AllowIllegalWrites = true, true
	h.f.SetMaxReadFrameSize(1<<24 - 1)
	h.enc = hpack.NewEncoder(&h.hb)
	h.dec = hpack.NewDecoder(4096, nil)
	b := make([]byte, len(http2.ClientPreface))
	if _, err := io.ReadFull(c, b); err != nil || string(b) != http2.ClientPreface {
		panic("bad preface")
	}
	h.f.WriteSettings(s...)
	return h
}

// each runs f at the end of every request, answering SETTINGS and PING itself.
func (h *h2srv) each(f func(id uint32, n int)) {
	n := 0
	for {
		fr, err := h.f.ReadFrame()
		if err != nil {
			return
		}
		switch fr := fr.(type) {
		case *http2.SettingsFrame:
			if !fr.IsAck() {
				h.f.WriteSettingsAck()
			}
		case *http2.PingFrame:
			if !fr.IsAck() && !h.mute {
				h.f.WritePing(true, fr.Data)
			}
		case *http2.DataFrame:
			if len(fr.Data()) > 0 && !h.mute {
				h.f.WriteWindowUpdate(0, uint32(len(fr.Data())))
			}
			if fr.StreamEnded() {
				f(fr.StreamID, n)
				n++
			}
		case *http2.HeadersFrame:
			if l, err := h.dec.DecodeFull(fr.HeaderBlockFragment()); err == nil {
				for _, x := range l {
					if x.Name == ":path" {
						h.path = x.Value
					}
				}
			}
			if fr.StreamEnded() {
				f(fr.StreamID, n)
				n++
			}
		}
	}
}

var okHead = []string{":status", "200", "content-type", "application/grpc"}

// fine is a whole normal answer.
func (h *h2srv) fine(id uint32, text string) {
	h.headers(id, false, okHead...)
	h.data(id, false, msg(0, []byte(text)))
	h.headers(id, true, "grpc-status", "0")
}

func proxyConn(c net.Conn, target, answer string) {
	br := bufio.NewReader(c)
	req, err := http.ReadRequest(br)
	if err != nil {
		return
	}
	if answer == "-" {
		return
	}
	if answer != "" {
		io.WriteString(c, answer)
		time.Sleep(50 * time.Millisecond)
		return
	}
	up, err := net.Dial("tcp", target)
	if err != nil {
		return
	}
	defer up.Close()
	// The request itself comes back as a header of the proxied call's peer: tunnel it as metadata
	// is impossible, so a wrong one is refused with a text naming it.
	want := req.Method == "CONNECT" && req.Host == "target.test:4317" && req.URL.Host == "target.test:4317"
	auth := req.Header.Get("Proxy-Authorization")
	if !want || (auth != "" && auth != "Basic dXMgZXI6cEBzcw==") {
		fmt.Fprintf(c, "HTTP/1.1 400 %s %s %s %q\r\n\r\n", req.Method, req.Host, req.URL, auth)
		return
	}
	io.WriteString(c, "HTTP/1.1 200 Connection established\r\n\r\n")
	go func() { io.Copy(up, br); up.Close() }()
	io.Copy(c, up)
}

// soak reads what the client sends for a moment. A connection closed with input unread is reset, and
// whether the client then sees an end or a reset is chance.
func soak(c net.Conn) {
	c.SetReadDeadline(time.Now().Add(50 * time.Millisecond))
	io.Copy(io.Discard, c)
}

func rawClientCases() {
	raw := func(name string, s []http2.Setting, f func(h *h2srv, id uint32, n int), script func(e *cenv, p *proc) string, cli ...string) {
		cl("client/raw/"+name, "grpc", func(e *cenv) []string {
			return append([]string{"endpoint=" + e.listen(func(c net.Conn, _ int) {
				h := serveRaw(c, s...)
				h.each(func(id uint32, n int) { f(h, id, n) })
			}), "insecure=true"}, cli...)
		}, script)
	}
	then := func(e *cenv, p *proc) string { return p.do("timeout=3000", "body=x") + p.do("timeout=3000", "body=y") }
	single := func(e *cenv, p *proc) string { return p.do("timeout=3000", "body=x") }
	// The first request gets a broken answer, later ones a normal one.
	first := func(name string, f func(h *h2srv, id uint32)) {
		raw(name, nil, func(h *h2srv, id uint32, n int) {
			if n == 0 {
				f(h, id)
				return
			}
			h.fine(id, "fine")
		}, then)
	}
	first("fine", func(h *h2srv, id uint32) { h.fine(id, "one") })
	first("status-404", func(h *h2srv, id uint32) { h.headers(id, true, ":status", "404", "content-type", "text/plain") })
	for _, st := range []string{"200", "400", "401", "403", "404", "429", "500", "502", "503", "504", "99", "abc", "302"} {
		first("http-"+st, func(h *h2srv, id uint32) {
			h.headers(id, false, ":status", st, "content-type", "text/html; charset=utf-8")
			h.data(id, false, []byte("<b>oops</b>\n"))
			h.data(id, true, []byte("more"))
		})
		first("http-grpc-"+st, func(h *h2srv, id uint32) {
			h.headers(id, true, ":status", st, "content-type", "application/grpc", "grpc-status", "7", "grpc-message", "a%20b%zz%C3%A9")
		})
		first("http-nostatus-"+st, func(h *h2srv, id uint32) { h.headers(id, true, ":status", st, "content-type", "application/grpc") })
	}
	first("no-http-status", func(h *h2srv, id uint32) { h.headers(id, true, "content-type", "application/grpc", "grpc-status", "0") })
	first("long-html", func(h *h2srv, id uint32) {
		h.headers(id, false, ":status", "503", "content-type", "text/html")
		h.data(id, true, bytes.Repeat([]byte("0123456789"), 300))
	})
	first("no-content-type", func(h *h2srv, id uint32) { h.headers(id, false, ":status", "200"); h.data(id, true, []byte("raw")) })
	first("bad-grpc-status", func(h *h2srv, id uint32) { h.headers(id, true, append(okHead, "grpc-status", "x1")...) })
	first("big-grpc-status", func(h *h2srv, id uint32) { h.headers(id, true, append(okHead, "grpc-status", "4000000000")...) })
	first("status-77", func(h *h2srv, id uint32) {
		h.headers(id, true, append(okHead, "grpc-status", "77", "grpc-message", "strange")...)
	})
	first("bad-bin", func(h *h2srv, id uint32) {
		h.headers(id, false, append(okHead, "x-bin", "!!!")...)
		h.headers(id, true, "grpc-status", "0")
	})
	first("bad-details", func(h *h2srv, id uint32) {
		h.headers(id, true, append(okHead, "grpc-status", "3", "grpc-message", "m", "grpc-status-details-bin", "AAAA")...)
	})
	raw("other-details", nil, func(h *h2srv, id uint32, n int) {
		h.headers(id, true, append(okHead, "grpc-status", "3", "grpc-message", "m", "grpc-status-details-bin", "CAUSAW4")...)
	}, func(e *cenv, p *proc) string {
		// The protobuf text form puts one or two spaces between fields, differently in every Go build.
		return strings.ReplaceAll(then(e, p), "code:5  message", "code:5 message")
	})
	first("uppercase-header", func(h *h2srv, id uint32) { h.headers(id, true, append(okHead, "X-Up", "v", "grpc-status", "0")...) })
	first("no-message", func(h *h2srv, id uint32) { h.headers(id, false, okHead...); h.headers(id, true, "grpc-status", "0") })
	first("trailers-only-ok", func(h *h2srv, id uint32) { h.headers(id, true, append(okHead, "grpc-status", "0")...) })
	first("two-messages", func(h *h2srv, id uint32) {
		h.headers(id, false, okHead...)
		h.data(id, false, append(msg(0, []byte("a")), msg(0, []byte("b"))...))
		h.headers(id, true, "grpc-status", "0")
	})
	first("message-then-error", func(h *h2srv, id uint32) {
		h.headers(id, false, okHead...)
		h.data(id, false, msg(0, []byte("a")))
		h.headers(id, true, "grpc-status", "5", "grpc-message", "gone")
	})
	first("short-message", func(h *h2srv, id uint32) {
		h.headers(id, false, okHead...)
		h.data(id, false, []byte{0, 0, 0, 0, 9, 'a'})
		h.headers(id, true, "grpc-status", "0")
	})
	first("short-prefix", func(h *h2srv, id uint32) {
		h.headers(id, false, okHead...)
		h.data(id, false, []byte{0, 0, 0})
		h.headers(id, true, "grpc-status", "0")
	})
	first("data-end", func(h *h2srv, id uint32) { h.headers(id, false, okHead...); h.data(id, true, msg(0, []byte("a"))) })
	first("data-first", func(h *h2srv, id uint32) { h.data(id, true, msg(0, []byte("a"))) })
	first("headers-twice", func(h *h2srv, id uint32) {
		h.headers(id, false, okHead...)
		h.headers(id, false, "x", "y")
		h.headers(id, true, "grpc-status", "0")
	})
	first("headers-thrice", func(h *h2srv, id uint32) {
		h.headers(id, false, okHead...)
		h.headers(id, false, "grpc-status", "0")
		h.data(id, true, nil)
	})
	first("flag-2", func(h *h2srv, id uint32) {
		h.headers(id, false, okHead...)
		h.data(id, false, msg(2, []byte("a")))
		h.headers(id, true, "grpc-status", "0")
	})
	first("compressed-unnamed", func(h *h2srv, id uint32) {
		h.headers(id, false, okHead...)
		h.data(id, false, msg(1, []byte("a")))
		h.headers(id, true, "grpc-status", "0")
	})
	first("compressed-identity", func(h *h2srv, id uint32) {
		h.headers(id, false, append(okHead, "grpc-encoding", "identity")...)
		h.data(id, false, msg(1, []byte("a")))
		h.headers(id, true, "grpc-status", "0")
	})
	first("compressed-unknown", func(h *h2srv, id uint32) {
		h.headers(id, false, append(okHead, "grpc-encoding", "br")...)
		h.data(id, false, msg(1, []byte("a")))
		h.headers(id, true, "grpc-status", "0")
	})
	first("unknown-coding-plain", func(h *h2srv, id uint32) {
		h.headers(id, false, append(okHead, "grpc-encoding", "br")...)
		h.data(id, false, msg(0, []byte("a")))
		h.headers(id, true, "grpc-status", "0")
	})
	for _, c := range []string{"gzip", "snappy", "zstd"} {
		first("compressed-garbage-"+c, func(h *h2srv, id uint32) {
			h.headers(id, false, append(okHead, "grpc-encoding", c)...)
			h.data(id, false, msg(1, []byte("\xffgarbage and more garbage")))
			h.headers(id, true, "grpc-status", "0")
		})
	}
	first("gzip", func(h *h2srv, id uint32) {
		h.headers(id, false, append(okHead, "grpc-encoding", "gzip")...)
		h.data(id, false, msg(1, gz([]byte(strings.Repeat("zip", 100)))))
		h.headers(id, true, "grpc-status", "0")
	})
	first("gzip-bomb", func(h *h2srv, id uint32) {
		h.headers(id, false, append(okHead, "grpc-encoding", "gzip")...)
		h.data(id, false, msg(1, gz(make([]byte, 5<<20))))
		h.headers(id, true, "grpc-status", "0")
	})
	first("huge-length", func(h *h2srv, id uint32) {
		h.headers(id, false, okHead...)
		h.data(id, false, []byte{0, 0xff, 0xff, 0xff, 0xff, 'a'})
		h.headers(id, true, "grpc-status", "0")
	})
	for _, code := range []http2.ErrCode{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 99} {
		first(fmt.Sprintf("reset-%d", code), func(h *h2srv, id uint32) { h.f.WriteRSTStream(id, code) })
		first(fmt.Sprintf("reset-after-headers-%d", code), func(h *h2srv, id uint32) { h.headers(id, false, okHead...); h.f.WriteRSTStream(id, code) })
	}
	first("goaway-unprocessed", func(h *h2srv, id uint32) {
		h.f.WriteGoAway(0, http2.ErrCodeNo, nil)
		time.Sleep(50 * time.Millisecond)
		h.c.Close()
	})
	first("goaway-processed", func(h *h2srv, id uint32) {
		h.f.WriteGoAway(id, http2.ErrCodeNo, nil)
		time.Sleep(50 * time.Millisecond)
		h.fine(id, "late")
	})
	first("goaway-processed-hangup", func(h *h2srv, id uint32) {
		h.f.WriteGoAway(id, http2.ErrCodeNo, nil)
		time.Sleep(50 * time.Millisecond)
		h.c.Close()
	})
	first("goaway-error-debug", func(h *h2srv, id uint32) {
		h.f.WriteGoAway(id, http2.ErrCodeProtocol, []byte("go \"away\""))
		time.Sleep(50 * time.Millisecond)
		h.c.Close()
	})
	first("goaway-even", func(h *h2srv, id uint32) { h.f.WriteGoAway(2, http2.ErrCodeNo, nil) })
	first("goaway-rising", func(h *h2srv, id uint32) { h.f.WriteGoAway(1, 0, nil); h.f.WriteGoAway(5, 0, nil) })
	first("hangup", func(h *h2srv, id uint32) { h.c.Close() })
	first("hangup-after-headers", func(h *h2srv, id uint32) {
		h.headers(id, false, okHead...)
		time.Sleep(50 * time.Millisecond)
		h.c.Close()
	})
	first("reset-connection", func(h *h2srv, id uint32) { h.c.(hangup).SetLinger(0); h.c.(hangup).TCPConn.Close() })
	first("garbage", func(h *h2srv, id uint32) { h.c.Write([]byte("GARBAGE GARBAGE GARBAGE GARBAGE GARBAGE")) })
	first("frame-too-large", func(h *h2srv, id uint32) { h.headers(id, false, okHead...); h.data(id, false, make([]byte, 20000)) })
	first("bad-hpack", func(h *h2srv, id uint32) {
		h.f.WriteHeaders(http2.HeadersFrameParam{StreamID: id, BlockFragment: []byte{0xff, 0xff, 0xff}, EndHeaders: true})
	})
	first("bad-ping", func(h *h2srv, id uint32) { h.f.WriteRawFrame(http2.FramePing, 0, 0, []byte("123")) })
	first("bad-settings", func(h *h2srv, id uint32) { h.f.WriteSettings(http2.Setting{ID: http2.SettingMaxFrameSize, Val: 1}) })
	first("bad-window-setting", func(h *h2srv, id uint32) {
		h.f.WriteSettings(http2.Setting{ID: http2.SettingInitialWindowSize, Val: 1 << 31})
	})
	first("window-zero", func(h *h2srv, id uint32) { h.f.WriteWindowUpdate(id, 0) })
	first("window-zero-conn", func(h *h2srv, id uint32) { h.f.WriteWindowUpdate(0, 0) })
	first("window-overflow", func(h *h2srv, id uint32) {
		h.f.WriteWindowUpdate(0, 1<<31-1)
		h.f.WriteWindowUpdate(0, 1<<31-1)
		h.fine(id, "x")
	})
	first("push", func(h *h2srv, id uint32) {
		h.f.WritePushPromise(http2.PushPromiseParam{StreamID: id, PromiseID: 2, BlockFragment: h.block(":method", "GET"), EndHeaders: true})
		h.fine(id, "x")
	})
	first("unknown-frame", func(h *h2srv, id uint32) { h.f.WriteRawFrame(77, 1, id, []byte("hi")); h.fine(id, "x") })
	first("priority", func(h *h2srv, id uint32) {
		h.f.WritePriority(id, http2.PriorityParam{StreamDep: 0, Weight: 3})
		h.fine(id, "x")
	})
	first("other-stream", func(h *h2srv, id uint32) {
		h.headers(id+100, true, okHead...)
		h.data(id+100, false, []byte("x"))
		h.fine(id, "x")
	})
	first("continuation", func(h *h2srv, id uint32) {
		b := h.block(append(okHead, "x-long", strings.Repeat("a", 5000))...)
		h.f.WriteHeaders(http2.HeadersFrameParam{StreamID: id, BlockFragment: b[:10]})
		h.f.WriteContinuation(id, false, b[10:100])
		h.f.WriteContinuation(id, true, b[100:])
		h.data(id, false, msg(0, []byte("a")))
		h.headers(id, true, "grpc-status", "0")
	})
	first("continuation-broken", func(h *h2srv, id uint32) {
		b := h.block(okHead...)
		h.f.WriteHeaders(http2.HeadersFrameParam{StreamID: id, BlockFragment: b[:10]})
		h.f.WritePing(false, [8]byte{})
	})
	first("huge-headers", func(h *h2srv, id uint32) {
		for i := 0; i < 1; i++ {
			b := h.block(append(okHead, "x-a", strings.Repeat("a", 9<<20), "x-b", strings.Repeat("b", 9<<20))...)
			h.f.WriteHeaders(http2.HeadersFrameParam{StreamID: id, BlockFragment: b[:16000]})
			b = b[16000:]
			for len(b) > 16000 {
				h.f.WriteContinuation(id, false, b[:16000])
				b = b[16000:]
			}
			h.f.WriteContinuation(id, true, b)
		}
		h.headers(id, true, "grpc-status", "0")
	})
	first("byte-by-byte", func(h *h2srv, id uint32) {
		real := h.c
		r, w := net.Pipe()
		h.f = http2.NewFramer(w, real)
		go func() { h.fine(id, "slowly"); w.Close() }()
		b := make([]byte, 1)
		for {
			if _, err := r.Read(b); err != nil {
				break
			}
			real.Write(b)
			time.Sleep(500 * time.Microsecond)
		}
		h.f = http2.NewFramer(real, real)
	})
	first("silence", func(h *h2srv, id uint32) {})
	first("many-pieces", func(h *h2srv, id uint32) {
		h.headers(id, false, okHead...)
		m := msg(0, bytes.Repeat([]byte("piece "), 5000))
		for len(m) > 0 {
			n := min(len(m), 700)
			h.data(id, false, m[:n])
			m = m[n:]
		}
		h.headers(id, true, "grpc-status", "0", "x-t", "1", "x-t", "2")
	})
	raw("always-refused", nil, func(h *h2srv, id uint32, n int) { h.f.WriteRSTStream(id, http2.ErrCodeRefusedStream) }, single)
	raw("header-list-limit", []http2.Setting{{ID: http2.SettingMaxHeaderListSize, Val: 300}}, func(h *h2srv, id uint32, n int) { h.fine(id, "x") },
		func(e *cenv, p *proc) string {
			p.do("timeout=3000", "body=x")
			return p.do("timeout=3000", "body=x") + p.do("timeout=3000", "h=x-long:"+strings.Repeat("a", 400)) + p.do("timeout=3000", "body=x")
		})
	raw("no-table", []http2.Setting{{ID: http2.SettingHeaderTableSize, Val: 0}}, func(h *h2srv, id uint32, n int) { h.fine(id, "x") }, then)
	raw("small-window", []http2.Setting{{ID: http2.SettingInitialWindowSize, Val: 10}}, func(h *h2srv, id uint32, n int) { h.fine(id, "x") },
		func(e *cenv, p *proc) string { return p.do("timeout=300", "size=100") + p.do("timeout=300", "size=5") })
	raw("no-streams", []http2.Setting{{ID: http2.SettingMaxConcurrentStreams, Val: 0}}, func(h *h2srv, id uint32, n int) { h.fine(id, "x") },
		func(e *cenv, p *proc) string { return p.do("timeout=300", "size=100") })
	greet := func(name string, f func(c net.Conn)) {
		cl("client/raw/greeting/"+name, "grpc", func(e *cenv) []string {
			return []string{"endpoint=" + e.listen(func(c net.Conn, n int) { f(c) }), "insecure=true"}
		}, func(e *cenv, p *proc) string { return settle(p, "conn", "timeout=2000", "body=x") })
	}
	greet("hangup", func(c net.Conn) { soak(c) })
	greet("reset", func(c net.Conn) {
		soak(c)
		t := c.(hangup).TCPConn
		t.SetLinger(0)
		t.Close()
	})
	greet("http1", func(c net.Conn) {
		c.Read(make([]byte, 100))
		io.WriteString(c, "HTTP/1.1 400 Bad Request\r\nContent-Type: text/plain; charset=utf-8\r\nConnection: close\r\n\r\n400 Bad Request")
		soak(c)
	})
	greet("text", func(c net.Conn) { io.WriteString(c, "SSH-2.0-OpenSSH_9.6\r\n"); soak(c) })
	greet("other-frame", func(c net.Conn) {
		http2.NewFramer(c, c).WritePing(false, [8]byte{})
		soak(c)
	})
	greet("bad-settings", func(c net.Conn) {
		f := http2.NewFramer(c, c)
		f.AllowIllegalWrites = true
		f.WriteSettings(http2.Setting{ID: http2.SettingEnablePush, Val: 7})
		soak(c)
	})
	greet("goaway", func(c net.Conn) {
		f := http2.NewFramer(c, c)
		f.WriteSettings()
		f.WriteGoAway(0, http2.ErrCodeEnhanceYourCalm, []byte("too_many_pings"))
		soak(c)
	})
	raw("keepalive-ping", nil, func(h *h2srv, id uint32, n int) {
		h.mu.Lock()
		defer h.mu.Unlock()
		for i := 0; i < 5; i++ {
			h.f.WritePing(false, [8]byte{1, 2, 3, byte(i)})
			fr, err := h.f.ReadFrame()
			for err == nil {
				if p, ok := fr.(*http2.PingFrame); ok {
					if !p.IsAck() || p.Data != [8]byte{1, 2, 3, byte(i)} {
						h.fine(id, "wrong pong")
						return
					}
					break
				}
				fr, err = h.f.ReadFrame()
			}
		}
		h.fine(id, "five pongs")
	}, single)
}

func gz(b []byte) []byte {
	var o bytes.Buffer
	w := gzip.NewWriter(&o)
	w.Write(b)
	w.Close()
	return o.Bytes()
}
