package main

import (
	"bytes"
	"compress/gzip"
	"crypto/tls"
	"encoding/binary"
	"fmt"
	"io"
	"math/rand"
	"net"
	"sort"
	"strings"
	"time"

	"golang.org/x/net/http2"
	"golang.org/x/net/http2/hpack"
)

// h2raw speaks frames directly so that broken input can be sent and every reply frame seen.
type h2raw struct {
	c     net.Conn
	f     *http2.Framer
	enc   *hpack.Encoder
	hb    bytes.Buffer
	dec   *hpack.Decoder
	quiet time.Duration
	pings bool
	all   bool
}

func openRaw(t *target, cfg *tls.Config) *h2raw {
	c, err := net.Dial("tcp", t.addr)
	must(err)
	if cfg != nil {
		tc := tls.Client(c, cfg)
		must(tc.Handshake())
		c = tc
	}
	h := &h2raw{c: c, f: http2.NewFramer(c, c), quiet: 400 * time.Millisecond}
	h.f.AllowIllegalReads, h.f.AllowIllegalWrites = true, true
	h.f.SetMaxReadFrameSize(1<<24 - 1)
	h.enc = hpack.NewEncoder(&h.hb)
	h.dec = hpack.NewDecoder(4096, nil)
	return h
}

func (h *h2raw) hello(s ...http2.Setting) *h2raw {
	io.WriteString(h.c, http2.ClientPreface)
	h.f.WriteSettings(s...)
	return h
}

func (h *h2raw) block(kv ...string) []byte {
	h.hb.Reset()
	for i := 0; i+1 < len(kv); i += 2 {
		h.enc.WriteField(hpack.HeaderField{Name: kv[i], Value: kv[i+1]})
	}
	return append([]byte{}, h.hb.Bytes()...)
}

func (h *h2raw) headers(id uint32, end bool, kv ...string) {
	h.f.WriteHeaders(http2.HeadersFrameParam{StreamID: id, BlockFragment: h.block(kv...), EndHeaders: true, EndStream: end})
}

func (h *h2raw) data(id uint32, end bool, b []byte) { h.f.WriteData(id, end, b) }

func grpcHead(more ...string) []string {
	return append([]string{":method", "POST", ":scheme", "http", ":path", unary, ":authority", "x", "content-type", "application/grpc", "te", "trailers"}, more...)
}

func msg(flag byte, b []byte) []byte {
	o := make([]byte, 5, 5+len(b))
	o[0] = flag
	binary.BigEndian.PutUint32(o[1:], uint32(len(b)))
	return append(o, b...)
}

// drain describes everything the server sends until it closes or goes quiet.
func (h *h2raw) drain() string {
	type st struct {
		log    []string
		data   []byte
		coding string
	}
	streams := map[uint32]*st{}
	get := func(id uint32) *st {
		if streams[id] == nil {
			streams[id] = &st{}
		}
		return streams[id]
	}
	flush := func(s *st) {
		if s.data != nil {
			s.log = append(s.log, "DATA "+shortBody(plain(s.data, s.coding)))
			s.data = nil
		}
	}
	end := "open"
	var conn []string
	for {
		h.c.SetReadDeadline(time.Now().Add(h.quiet))
		f, err := h.f.ReadFrame()
		if err != nil {
			if ne, ok := err.(net.Error); !ok || !ne.Timeout() {
				end = "closed"
			}
			break
		}
		switch f := f.(type) {
		case *http2.HeadersFrame:
			s := get(f.StreamID)
			flush(s)
			fr := append([]byte{}, f.HeaderBlockFragment()...)
			for !f.HeadersEnded() {
				c, err := h.f.ReadFrame()
				if err != nil {
					break
				}
				cf := c.(*http2.ContinuationFrame)
				fr = append(fr, cf.HeaderBlockFragment()...)
				if cf.HeadersEnded() {
					break
				}
			}
			fs, err := h.dec.DecodeFull(fr)
			var l []string
			for _, x := range fs {
				if x.Name == "date" {
					x.Value = "D"
				}
				if x.Name == "grpc-encoding" {
					s.coding = x.Value
				}
				l = append(l, fmt.Sprintf("%s=%q", x.Name, x.Value))
			}
			sort.Strings(l)
			s.log = append(s.log, fmt.Sprintf("HEADERS end=%v %s %v", f.StreamEnded(), strings.Join(l, " "), err))
		case *http2.DataFrame:
			s := get(f.StreamID)
			s.data = append(s.data, f.Data()...)
			if s.data == nil {
				s.data = []byte{}
			}
			if f.StreamEnded() {
				flush(s)
				s.log = append(s.log, "END")
			}
			if h.all && len(f.Data()) > 0 {
				h.f.WriteWindowUpdate(0, uint32(len(f.Data())))
				h.f.WriteWindowUpdate(f.StreamID, uint32(len(f.Data())))
			}
		case *http2.RSTStreamFrame:
			s := get(f.StreamID)
			flush(s)
			s.log = append(s.log, "RST "+f.ErrCode.String())
		case *http2.GoAwayFrame:
			conn = append(conn, fmt.Sprintf("GOAWAY last=%d %s %q", f.LastStreamID, f.ErrCode, f.DebugData()))
		case *http2.PingFrame:
			if f.IsAck() {
				conn = append(conn, fmt.Sprintf("PONG %x", f.Data))
			} else if h.pings {
				h.f.WritePing(true, f.Data)
			}
		}
	}
	var ids []int
	for id := range streams {
		ids = append(ids, int(id))
	}
	sort.Ints(ids)
	out := ""
	for _, id := range ids {
		s := streams[uint32(id)]
		flush(s)
		out += fmt.Sprintf("%d: %s\n", id, strings.Join(s.log, " | "))
	}
	return out + strings.Join(append(conn, end), "\n")
}

// plain decodes a gzip message: encoders may differ in the bytes they pick.
func plain(b []byte, coding string) []byte {
	if coding != "gzip" || len(b) < 5 || b[0] != 1 {
		return b
	}
	r, err := gzip.NewReader(bytes.NewReader(b[5:]))
	if err != nil {
		return b
	}
	o, err := io.ReadAll(r)
	if err != nil {
		return b
	}
	return append([]byte("gzip:"), o...)
}

func rawGrpc(name string, o []string, f func(h *h2raw)) {
	add("raw/"+name, "grpc", o, func(t *target) string {
		h := openRaw(t, nil).hello()
		defer h.c.Close()
		f(h)
		return h.drain() + alive(t)
	})
}

// alive checks that the server still answers a well-formed call.
func alive(t *target) string {
	cc := dialGrpc(t)
	defer cc.Close()
	ctx, cancel := short()
	defer cancel()
	return "\nafter: " + call(ctx, cc, unary, "", []byte("still here"))
}

func rawCases() {
	head := func(name string, kv ...string) {
		rawGrpc("head/"+name, nil, func(h *h2raw) {
			h.headers(1, false, kv...)
			// Refusals that do not need the body are then always seen to come before it.
			time.Sleep(40 * time.Millisecond)
			h.f.WriteData(1, true, msg(0, []byte("hi")))
		})
	}
	full := grpcHead()
	head("ok", full...)
	head("get", append([]string{":method", "GET"}, full[2:]...)...)
	head("no-method", full[2:]...)
	head("no-path", ":method", "POST", ":scheme", "http", ":authority", "x", "content-type", "application/grpc")
	head("empty-path", ":method", "POST", ":scheme", "http", ":path", "", ":authority", "x", "content-type", "application/grpc")
	head("path-no-slash", ":method", "POST", ":scheme", "http", ":path", "test.Echo/Unary", ":authority", "x", "content-type", "application/grpc")
	head("path-one-part", ":method", "POST", ":scheme", "http", ":path", "/unary", ":authority", "x", "content-type", "application/grpc")
	head("no-ct", full[:8]...)
	for _, ct := range []string{"application/grpc+proto", "application/grpc;x", "application/grpc-web", "application/json", "", "application/grpc+json", "APPLICATION/GRPC"} {
		head("ct/"+ct, append(append([]string{}, full[:8]...), "content-type", ct)...)
	}
	head("no-te", full[:10]...)
	head("no-scheme", ":method", "POST", ":path", unary, ":authority", "x", "content-type", "application/grpc")
	head("no-authority", ":method", "POST", ":scheme", "http", ":path", unary, "content-type", "application/grpc", "x-do", "see")
	head("host-only", ":method", "POST", ":scheme", "http", ":path", unary, "host", "h", "content-type", "application/grpc", "x-do", "see")
	head("host-both", grpcHead("host", "h", "x-do", "see")...)
	head("two-authority", ":method", "POST", ":scheme", "http", ":path", unary, ":authority", "x", ":authority", "y", "content-type", "application/grpc")
	head("two-host", grpcHead("host", "h", "host", "i")...)
	head("connection", grpcHead("connection", "keep-alive")...)
	head("transfer-encoding", grpcHead("transfer-encoding", "chunked", "x-do", "see")...)
	head("upper", grpcHead("X-Upper", "1")...)
	head("bad-value", grpcHead("x-v", "a\x00b")...)
	head("newline", grpcHead("x-v", "a\nb")...)
	head("bad-name", grpcHead("x v", "1")...)
	head("late-pseudo", ":method", "POST", ":scheme", "http", "x", "y", ":path", unary, ":authority", "x", "content-type", "application/grpc")
	head("unknown-pseudo", append([]string{":what", "1"}, full...)...)
	head("status-pseudo", append([]string{":status", "200"}, full...)...)
	head("bad-bin", grpcHead("k-bin", "!!!", "x-do", "see")...)
	head("bin-padded", grpcHead("k-bin", "AQI=", "x-do", "see")...)
	head("bin-list", grpcHead("k-bin", "AQI,AwQ", "x-do", "see")...)
	head("reserved", grpcHead("grpc-foo", "1", "grpc-tags-bin", "AA", "grpc-previous-rpc-attempts", "1", "user-agent", "u", "x-do", "see")...)
	for _, v := range []string{"1H", "1M", "1S", "800m", "800000u", "99999999n", "0n", "", "1", "S", "-1S", "1x", "123456789S", "99999999H", "1.5S", "+1S"} {
		head("timeout/"+v, grpcHead("grpc-timeout", v, "x-do", "wait 20")...)
	}
	head("timeout/expires", grpcHead("grpc-timeout", "50m", "x-do", "wait 5000")...)
	for _, v := range []string{"identity", "gzip", "br", "", "GZIP"} {
		head("encoding/"+v, grpcHead("grpc-encoding", v)...)
	}
	for _, v := range []string{"gzip", "br,zstd", "snappy"} {
		head("accept/"+v, grpcHead("grpc-accept-encoding", v)...)
	}
	rawGrpc("head/end-stream", nil, func(h *h2raw) { h.headers(1, true, grpcHead()...) })
	rawGrpc("head/end-stream-bad-ct", nil, func(h *h2raw) {
		h.headers(1, true, append(append([]string{}, full[:8]...), "content-type", "text/plain")...)
	})

	body := func(name string, more []string, data ...[]byte) {
		rawGrpc("body/"+name, nil, func(h *h2raw) {
			h.headers(1, false, grpcHead(more...)...)
			for i, d := range data {
				h.f.WriteData(1, i == len(data)-1, d)
			}
		})
	}
	body("empty", nil, nil)
	body("short-prefix", nil, []byte{0, 0, 0})
	body("short-message", nil, []byte{0, 0, 0, 0, 9, 1})
	body("two-messages", nil, append(msg(0, []byte("a")), msg(0, []byte("b"))...))
	body("trailing-bytes", nil, append(msg(0, []byte("a")), 1, 2))
	body("split", nil, []byte{0}, []byte{0, 0}, []byte{0, 3}, []byte("a"), []byte("bc"), nil)
	body("flag-no-encoding", nil, msg(1, []byte("x")))
	body("flag-identity", []string{"grpc-encoding", "identity"}, msg(1, []byte("x")))
	body("flag-gzip-raw", []string{"grpc-encoding", "gzip"}, msg(0, []byte("x")))
	body("flag-2", nil, msg(2, []byte("x")))
	body("flag-255", []string{"grpc-encoding", "gzip"}, msg(255, []byte("x")))
	for _, c := range []string{"gzip", "snappy", "zstd"} {
		body("corrupt/"+c, []string{"grpc-encoding", c}, msg(1, []byte("this is not compressed data at all")))
		body("corrupt-empty/"+c, []string{"grpc-encoding", c}, msg(1, nil))
	}
	body("huge-length", nil, []byte{0, 255, 255, 255, 255})
	body("over-length", nil, []byte{0, 0, 0x40, 0, 1})
	rawGrpc("body/extra-after-end", nil, func(h *h2raw) {
		h.headers(1, false, grpcHead("x-do", "sleep 100")...)
		h.f.WriteData(1, true, msg(0, []byte("a")))
		h.f.WriteData(1, true, msg(0, []byte("b")))
	})
	rawGrpc("body/padded", nil, func(h *h2raw) {
		h.headers(1, false, grpcHead()...)
		h.f.WriteDataPadded(1, true, msg(0, []byte("a")), make([]byte, 100))
	})
	rawGrpc("body/no-end", nil, func(h *h2raw) {
		h.headers(1, false, grpcHead()...)
		h.f.WriteData(1, false, msg(0, []byte("a")))
	})
	rawGrpc("body/trailers", nil, func(h *h2raw) {
		h.headers(1, false, grpcHead()...)
		h.f.WriteData(1, false, msg(0, []byte("a")))
		h.headers(1, true, "x-t", "1")
	})

	rawGrpc("streams/even", nil, func(h *h2raw) { h.headers(2, true, grpcHead()...) })
	rawGrpc("streams/zero", nil, func(h *h2raw) { h.headers(0, true, grpcHead()...) })
	rawGrpc("streams/backwards", nil, func(h *h2raw) {
		for _, id := range []uint32{5, 3} {
			h.headers(id, false, grpcHead("x-do", "sleep 100")...)
			h.f.WriteData(id, true, msg(0, []byte("a")))
		}
	})
	rawGrpc("streams/reuse", nil, func(h *h2raw) {
		h.headers(1, false, grpcHead()...)
		h.f.WriteData(1, true, msg(0, []byte("a")))
		time.Sleep(100 * time.Millisecond)
		h.headers(1, false, grpcHead()...)
	})
	rawGrpc("streams/max", []string{"max_streams=2"}, func(h *h2raw) {
		for id := uint32(1); id < 9; id += 2 {
			h.headers(id, false, grpcHead("x-do", "sleep 100")...)
			h.f.WriteData(id, true, msg(0, []byte("a")))
		}
	})
	rawGrpc("streams/rst", nil, func(h *h2raw) {
		h.headers(1, false, grpcHead("x-do", "wait 200")...)
		h.f.WriteData(1, true, msg(0, []byte("a")))
		h.f.WriteRSTStream(1, http2.ErrCodeCancel)
		h.headers(3, false, grpcHead()...)
		h.f.WriteData(3, true, msg(0, []byte("b")))
	})
	rawGrpc("streams/rst-idle", nil, func(h *h2raw) { h.f.WriteRSTStream(9, http2.ErrCodeCancel) })
	rawGrpc("streams/data-idle", nil, func(h *h2raw) { h.f.WriteData(9, true, []byte("x")) })
	rawGrpc("streams/data-zero", nil, func(h *h2raw) { h.f.WriteData(0, true, []byte("x")) })
	rawGrpc("frames/ping", nil, func(h *h2raw) { h.f.WritePing(false, [8]byte{1, 2, 3, 4, 5, 6, 7, 8}) })
	rawGrpc("frames/ping-ack", nil, func(h *h2raw) { h.f.WritePing(true, [8]byte{1}) })
	rawGrpc("frames/ping-short", nil, func(h *h2raw) { h.f.WriteRawFrame(http2.FramePing, 0, 0, []byte{1, 2, 3}) })
	rawGrpc("frames/ping-stream", nil, func(h *h2raw) { h.f.WriteRawFrame(http2.FramePing, 0, 3, make([]byte, 8)) })
	rawGrpc("frames/ping-flood", nil, func(h *h2raw) {
		for i := 0; i < 6; i++ {
			h.f.WritePing(false, [8]byte{byte(i)})
		}
	})
	rawGrpc("frames/ping-min-time", []string{"min_time=50", "permit=true"}, func(h *h2raw) {
		for i := 0; i < 6; i++ {
			h.f.WritePing(false, [8]byte{byte(i)})
			time.Sleep(80 * time.Millisecond)
		}
	})
	rawGrpc("frames/unknown", nil, func(h *h2raw) {
		h.f.WriteRawFrame(0x42, 0xff, 7, []byte("whatever"))
		h.f.WritePing(false, [8]byte{1})
	})
	rawGrpc("frames/priority", nil, func(h *h2raw) {
		h.f.WritePriority(3, http2.PriorityParam{StreamDep: 1, Weight: 3})
		h.f.WritePing(false, [8]byte{1})
	})
	rawGrpc("frames/priority-short", nil, func(h *h2raw) { h.f.WriteRawFrame(http2.FramePriority, 0, 3, []byte{1}) })
	rawGrpc("frames/push", nil, func(h *h2raw) {
		h.f.WritePushPromise(http2.PushPromiseParam{StreamID: 1, PromiseID: 2, BlockFragment: h.block("a", "b"), EndHeaders: true})
	})
	rawGrpc("frames/goaway", nil, func(h *h2raw) {
		h.headers(1, false, grpcHead("x-do", "sleep 50")...)
		h.f.WriteGoAway(0, http2.ErrCodeNo, nil)
		h.f.WriteData(1, true, msg(0, []byte("a")))
	})
	rawGrpc("frames/window-zero", nil, func(h *h2raw) { h.f.WriteWindowUpdate(0, 0) })
	rawGrpc("frames/window-zero-stream", nil, func(h *h2raw) {
		h.headers(1, false, grpcHead()...)
		h.f.WriteWindowUpdate(1, 0)
	})
	rawGrpc("frames/window-overflow", nil, func(h *h2raw) {
		h.f.WriteWindowUpdate(0, 1<<31-1)
		h.f.WriteWindowUpdate(0, 1<<31-1)
		h.f.WritePing(false, [8]byte{1})
	})
	rawGrpc("frames/window-short", nil, func(h *h2raw) { h.f.WriteRawFrame(http2.FrameWindowUpdate, 0, 0, []byte{1}) })
	rawGrpc("frames/window-idle", nil, func(h *h2raw) {
		h.f.WriteWindowUpdate(99, 5)
		h.f.WritePing(false, [8]byte{1})
	})
	rawGrpc("frames/settings-ack-body", nil, func(h *h2raw) { h.f.WriteRawFrame(http2.FrameSettings, 1, 0, []byte("abcdef")) })
	rawGrpc("frames/settings-short", nil, func(h *h2raw) { h.f.WriteRawFrame(http2.FrameSettings, 0, 0, []byte("abcd")) })
	rawGrpc("frames/settings-stream", nil, func(h *h2raw) { h.f.WriteRawFrame(http2.FrameSettings, 0, 1, nil) })
	for _, n := range []uint32{100, 150} {
		for _, do := range []string{"md", "mdfail", "details", "fail 05 " + strings.Repeat("long ", 20)} {
			rawGrpc(fmt.Sprintf("settings/list-%d/%.6s", n, do), nil, func(h *h2raw) {
				h.f.WriteSettings(http2.Setting{ID: http2.SettingMaxHeaderListSize, Val: n})
				h.headers(1, false, grpcHead("x-do", do)...)
				h.f.WriteData(1, true, msg(0, []byte("a")))
			})
		}
	}
	for _, s := range []http2.Setting{{ID: http2.SettingInitialWindowSize, Val: 1 << 31}, {ID: http2.SettingMaxFrameSize, Val: 1}, {ID: http2.SettingMaxFrameSize, Val: 1 << 24}, {ID: http2.SettingEnablePush, Val: 7}, {ID: 99, Val: 7}, {ID: http2.SettingMaxHeaderListSize, Val: 10}} {
		rawGrpc(fmt.Sprintf("settings/%d-%d", s.ID, s.Val), nil, func(h *h2raw) {
			h.f.WriteSettings(s)
			h.headers(1, false, grpcHead()...)
			h.f.WriteData(1, true, msg(0, []byte("a")))
		})
	}
	rawGrpc("frames/data-pad-long", nil, func(h *h2raw) {
		h.headers(1, false, grpcHead()...)
		h.f.WriteRawFrame(http2.FrameData, 0x8, 1, []byte{200, 1, 2})
	})
	rawGrpc("frames/headers-pad-long", nil, func(h *h2raw) { h.f.WriteRawFrame(http2.FrameHeaders, 0xc, 1, []byte{200, 1, 2}) })
	rawGrpc("frames/too-large", nil, func(h *h2raw) {
		h.headers(1, false, grpcHead()...)
		h.f.WriteRawFrame(http2.FrameData, 0, 1, make([]byte, 16385))
	})
	rawGrpc("frames/continuation-alone", nil, func(h *h2raw) { h.f.WriteContinuation(1, true, h.block("a", "b")) })
	rawGrpc("frames/continuation-broken", nil, func(h *h2raw) {
		h.f.WriteHeaders(http2.HeadersFrameParam{StreamID: 1, BlockFragment: h.block(grpcHead()...), EndHeaders: false})
		h.f.WritePing(false, [8]byte{1})
	})
	rawGrpc("frames/continuation-ok", nil, func(h *h2raw) {
		b := h.block(grpcHead("x-do", "see")...)
		h.f.WriteHeaders(http2.HeadersFrameParam{StreamID: 1, BlockFragment: b[:7]})
		h.f.WriteContinuation(1, false, b[7:20])
		h.f.WriteContinuation(1, true, b[20:])
		h.f.WriteData(1, true, msg(0, []byte("a")))
	})
	rawGrpc("frames/hpack-garbage", nil, func(h *h2raw) {
		h.f.WriteHeaders(http2.HeadersFrameParam{StreamID: 1, BlockFragment: []byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff}, EndHeaders: true})
	})
	rawGrpc("frames/hpack-index-0", nil, func(h *h2raw) {
		h.f.WriteHeaders(http2.HeadersFrameParam{StreamID: 1, BlockFragment: []byte{0x80}, EndHeaders: true})
	})
	for _, n := range []int{10 << 10, 17 << 20 >> 4, 15 << 20 >> 0} {
		rawGrpc(fmt.Sprintf("head/large-%d", n), nil, func(h *h2raw) {
			var b []byte
			for sum := 0; sum < n; sum += 8192 {
				b = append(b, h.block("x-pad", strings.Repeat("a", 8100))...)
			}
			b = append(h.block(grpcHead()...), b...)
			first := true
			for len(b) > 0 {
				k := min(len(b), 16384)
				if first {
					h.f.WriteHeaders(http2.HeadersFrameParam{StreamID: 1, BlockFragment: b[:k], EndHeaders: k == len(b)})
				} else {
					h.f.WriteContinuation(1, k == len(b), b[:k])
				}
				first, b = false, b[k:]
			}
			h.f.WriteData(1, true, msg(0, []byte("a")))
		})
	}
	rawGrpc("flow/no-window", nil, func(h *h2raw) {
		h.f.WriteSettings(http2.Setting{ID: http2.SettingInitialWindowSize, Val: 10})
		h.headers(1, false, grpcHead("x-do", "size 100")...)
		h.f.WriteData(1, true, msg(0, nil))
	})
	rawGrpc("flow/updates", nil, func(h *h2raw) {
		h.f.WriteSettings(http2.Setting{ID: http2.SettingInitialWindowSize, Val: 10})
		h.all = true
		h.headers(1, false, grpcHead("x-do", "size 1000")...)
		h.f.WriteData(1, true, msg(0, nil))
	})

	preface := func(name, text string) {
		add("raw/preface/"+name, "grpc", nil, func(t *target) string {
			h := openRaw(t, nil)
			defer h.c.Close()
			io.WriteString(h.c, text)
			h.c.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
			b, err := io.ReadAll(h.c)
			state := "closed"
			if ne, ok := err.(net.Error); ok && ne.Timeout() {
				state = "open"
			}
			// Settings parameters are the server's own choice; the frames after them are not.
			return fmt.Sprintf("%v %s", len(b) > 0, state) + alive(t)
		})
	}
	preface("http1", "GET / HTTP/1.1\r\nHost: x\r\n\r\n")
	preface("partial", "PRI * HTTP/2.0\r\n")
	preface("no-settings", http2.ClientPreface+"\x00\x00\x08\x06\x00\x00\x00\x00\x00abcdefgh")
	preface("garbage", string(pattern(3000)))
	add("raw/ka-timeout", "grpc", []string{"ka_time=1000", "ka_timeout=300"}, func(t *target) string {
		h := openRaw(t, nil).hello()
		defer h.c.Close()
		h.quiet = 4 * time.Second
		t0 := time.Now()
		s := h.drain()
		d := time.Since(t0)
		return s + fmt.Sprint(d > 1100*time.Millisecond && d < 2500*time.Millisecond)
	})
	add("raw/ka-answered", "grpc", []string{"ka_time=1000", "ka_timeout=300"}, func(t *target) string {
		h := openRaw(t, nil).hello()
		defer h.c.Close()
		h.quiet, h.pings = 1500*time.Millisecond, true
		go func() { time.Sleep(3 * time.Second); h.f.WriteGoAway(0, 0, nil) }()
		c := h.c
		time.AfterFunc(3500*time.Millisecond, func() { c.Close() })
		return h.drain()
	})
	add("raw/max-idle", "grpc", []string{"max_idle=300"}, func(t *target) string {
		h := openRaw(t, nil).hello()
		defer h.c.Close()
		h.quiet, h.pings = 2*time.Second, true
		h.headers(1, false, grpcHead()...)
		h.f.WriteData(1, true, msg(0, []byte("a")))
		return h.drain()
	})
	add("raw/max-age", "grpc", []string{"max_age=300", "max_age_grace=200"}, func(t *target) string {
		h := openRaw(t, nil).hello()
		defer h.c.Close()
		h.quiet, h.pings = 2*time.Second, true
		h.headers(1, false, grpcHead("x-do", "wait 3000")...)
		h.f.WriteData(1, true, msg(0, []byte("a")))
		return h.drain()
	})
	for seed := int64(0); seed < 40; seed++ {
		add(fmt.Sprintf("raw/fuzz/%02d", seed), "grpc", nil, func(t *target) string {
			r := rand.New(rand.NewSource(seed))
			for i := 0; i < 25; i++ {
				h := openRaw(t, nil)
				go io.Copy(io.Discard, h.c)
				if r.Intn(8) > 0 {
					h.hello()
				}
				for j := 0; j < 1+r.Intn(12); j++ {
					n := []int{r.Intn(12), r.Intn(300), r.Intn(20000)}[r.Intn(3)]
					p := make([]byte, n)
					r.Read(p)
					id := uint32(r.Intn(6))
					switch r.Intn(6) {
					case 0:
						h.headers(id|1, r.Intn(2) == 0, grpcHead("grpc-encoding", []string{"gzip", "snappy", "zstd", "x"}[r.Intn(4)], "x-do", []string{"", "wait 5", "see", "size 70000"}[r.Intn(4)])...)
					case 1:
						h.f.WriteData(id|1, r.Intn(3) == 0, msg(byte(r.Intn(3)), p))
					case 2:
						h.c.Write(p)
					default:
						h.f.WriteRawFrame(http2.FrameType(r.Intn(11)), http2.Flags(r.Intn(256)), id, p)
					}
				}
				h.c.Close()
			}
			return alive(t)
		})
	}
}
