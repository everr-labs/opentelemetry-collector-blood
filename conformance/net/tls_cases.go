package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"time"

	"golang.org/x/net/http2"
)

func serverCert(name string, more ...string) []string {
	return append([]string{"cert_file=" + cf(name+".crt"), "key_file=" + cf(name+".key")}, more...)
}

func clientCfg(edit func(*tls.Config)) *tls.Config {
	c := &tls.Config{RootCAs: pool("ca.crt"), ServerName: "localhost"}
	if edit != nil {
		edit(c)
	}
	return c
}

// shake reports the client's view of a handshake and of one byte read after it, which is where
// TLS 1.3 delivers the server's verdict on the client certificate.
func shake(t *target, c *tls.Config) string {
	n, err := net.Dial("tcp", t.addr)
	must(err)
	defer n.Close()
	n.SetDeadline(time.Now().Add(700 * time.Millisecond))
	tc := tls.Client(n, c)
	if err := tc.Handshake(); err != nil {
		return "handshake: " + scrub(err.Error(), t)
	}
	st := tc.ConnectionState()
	s := fmt.Sprintf("%s %s alpn=%q", tls.VersionName(st.Version), tls.CipherSuiteName(st.CipherSuite), st.NegotiatedProtocol)
	if st.Version < tls.VersionTLS13 {
		return s
	}
	if _, err := tc.Read(make([]byte, 1)); err != nil && !os.IsTimeout(err) {
		s += " read: " + scrub(err.Error(), t)
	}
	return s
}

func scrub(s string, t *target) string {
	if i := strings.Index(s, "127.0.0.1:"); i >= 0 && !strings.HasPrefix(s[i:], t.addr) {
		j := i + 10
		for j < len(s) && s[j] >= '0' && s[j] <= '9' {
			j++
		}
		s = s[:i] + "LOCAL" + s[j:]
	}
	return strings.ReplaceAll(s, t.addr, "ADDR")
}

func tlsCases() {
	tcase := func(name string, kind string, o []string, edit func(*tls.Config)) {
		add("tls/"+kind+"/"+name, kind, o, func(t *target) string { return shake(t, clientCfg(edit)) })
	}
	h2only := func(c *tls.Config) { c.NextProtos = []string{"h2"} }
	for _, kind := range []string{"grpc", "http"} {
		tcase("h2", kind, serverCert("server"), h2only)
		tcase("both", kind, serverCert("server"), func(c *tls.Config) { c.NextProtos = []string{"h2", "http/1.1"} })
		tcase("both-reversed", kind, serverCert("server"), func(c *tls.Config) { c.NextProtos = []string{"http/1.1", "h2"} })
		tcase("http1", kind, serverCert("server"), func(c *tls.Config) { c.NextProtos = []string{"http/1.1"} })
		tcase("other-alpn", kind, serverCert("server"), func(c *tls.Config) { c.NextProtos = []string{"foo"} })
		tcase("no-alpn", kind, serverCert("server"), nil)
		tcase("rsa", kind, serverCert("rsaserver"), h2only)
		tcase("tls12", kind, serverCert("server"), func(c *tls.Config) { h2only(c); c.MaxVersion = tls.VersionTLS12 })
		tcase("tls11", kind, serverCert("server"), func(c *tls.Config) { h2only(c); c.MinVersion = 0x301; c.MaxVersion = tls.VersionTLS11 })
		tcase("min13", kind, serverCert("server", "min_version=1.3"), func(c *tls.Config) { h2only(c); c.MaxVersion = tls.VersionTLS12 })
		tcase("min11", kind, serverCert("server", "min_version=1.1"), func(c *tls.Config) { h2only(c); c.MinVersion = 0x301; c.MaxVersion = tls.VersionTLS11 })
		tcase("max12", kind, serverCert("server", "max_version=1.2"), h2only)
		tcase("cipher", kind, serverCert("server", "max_version=1.2", "cipher=TLS_ECDHE_ECDSA_WITH_AES_256_GCM_SHA384"), h2only)
		tcase("cipher-mismatch", kind, serverCert("server", "max_version=1.2", "cipher=TLS_ECDHE_ECDSA_WITH_AES_256_GCM_SHA384"), func(c *tls.Config) {
			h2only(c)
			c.CipherSuites = []uint16{tls.TLS_ECDHE_ECDSA_WITH_AES_128_GCM_SHA256}
		})
		tcase("curve", kind, serverCert("server", "curve=P384"), func(c *tls.Config) { h2only(c); c.CurvePreferences = []tls.CurveID{tls.CurveP384} })
		tcase("curve-mismatch", kind, serverCert("server", "curve=P384"), func(c *tls.Config) { h2only(c); c.CurvePreferences = []tls.CurveID{tls.CurveP256} })
		tcase("curve-mlkem", kind, serverCert("server", "curve=X25519MLKEM768"), h2only)
		mtls := serverCert("server", "client_ca_file="+cf("ca.crt"))
		for _, c := range []string{"client", "client2", "expired", "serveronly", "chained"} {
			for _, v := range []uint16{tls.VersionTLS12, tls.VersionTLS13} {
				tcase(fmt.Sprintf("mtls/%s/%s", c, tls.VersionName(v)), kind, mtls, func(cc *tls.Config) {
					h2only(cc)
					cc.MaxVersion = v
					// Always present it, whatever CAs the server names.
					p := pair(c)
					cc.GetClientCertificate = func(*tls.CertificateRequestInfo) (*tls.Certificate, error) { return &p, nil }
				})
			}
		}
		for _, v := range []uint16{tls.VersionTLS12, tls.VersionTLS13} {
			tcase("mtls/none/"+tls.VersionName(v), kind, mtls, func(cc *tls.Config) { h2only(cc); cc.MaxVersion = v })
		}
	}
	bad := func(name string, o ...string) {
		add("tls/config/"+name, "grpc", o, func(t *target) string { return "started" })
	}
	// Go lists the curve names in map order.
	bad("missing-cert", "cert_file=/no/such.crt", "key_file="+cf("server.key"))
	bad("missing-key", "cert_file="+cf("server.crt"), "key_file=/no/such.key")
	bad("no-key", "cert_file="+cf("server.crt"))
	bad("garbage-cert", "cert_file="+cf("garbage.crt"), "key_file="+cf("server.key"))
	bad("garbage-key", "cert_file="+cf("server.crt"), "key_file="+cf("garbage.crt"))
	bad("key-mismatch", "cert_file="+cf("server.crt"), "key_file="+cf("server2.key"))
	bad("key-type-mismatch", "cert_file="+cf("server.crt"), "key_file="+cf("rsaserver.key"))
	bad("swapped", "cert_file="+cf("server.key"), "key_file="+cf("server.crt"))
	bad("bad-ca", serverCert("server", "ca_file="+cf("garbage.crt"))...)
	bad("missing-ca", serverCert("server", "ca_file=/no/such.ca")...)
	bad("bad-client-ca", serverCert("server", "client_ca_file="+cf("garbage.crt"))...)
	bad("missing-client-ca", serverCert("server", "client_ca_file=/no/such.ca")...)
	bad("min-version", serverCert("server", "min_version=1.9")...)
	bad("max-version", serverCert("server", "max_version=asd")...)
	bad("min-over-max", serverCert("server", "min_version=1.3", "max_version=1.2")...)
	bad("cipher", serverCert("server", "cipher=NOPE")...)
	bad("cipher-insecure", serverCert("server", "cipher=TLS_RSA_WITH_RC4_128_SHA")...)
	bad("curve", serverCert("server", "curve=P111")...)
	bad("curve-ok", serverCert("server", "curve=X25519", "curve=P521")...)

	add("tls/see-grpc", "grpc", serverCert("server", "client_ca_file="+cf("ca.crt")), func(t *target) string {
		cc := dialGrpc(t, withTLS(clientCfg(func(c *tls.Config) { c.Certificates = []tls.Certificate{pair("client")} })))
		defer cc.Close()
		return strings.ReplaceAll(call(context.Background(), cc, unary, "see", []byte("abc")), t.addr, "ADDR") + call(context.Background(), cc, unary, "", pattern(3<<20))
	})
	add("tls/see-chain", "grpc", serverCert("server", "client_ca_file="+cf("ca.crt")), func(t *target) string {
		ch, err := tls.LoadX509KeyPair(cf("chain.crt"), cf("chained.key"))
		must(err)
		cc := dialGrpc(t, withTLS(clientCfg(func(c *tls.Config) { c.Certificates = []tls.Certificate{ch} })))
		defer cc.Close()
		return strings.ReplaceAll(call(context.Background(), cc, unary, "see", []byte("abc")), t.addr, "ADDR")
	})
	add("tls/plain-to-tls", "grpc", serverCert("server"), func(t *target) string {
		h := openRaw(t, nil).hello()
		defer h.c.Close()
		h.quiet = time.Second
		return h.drain()
	})
	add("tls/plain-to-https", "http", serverCert("server"), func(t *target) string {
		return talk(t, time.Second, 0, "GET / HTTP/1.1\r\nHost: h\r\n\r\n")
	})
	for _, v2 := range []bool{true, false} {
		web := func(name string, o []string, f func(t *target, c *http.Client) string) {
			add(fmt.Sprintf("https/h2=%v/%s", v2, name), "http", append(serverCert("server"), o...), func(t *target) string {
				tr := &http.Transport{TLSClientConfig: clientCfg(nil), ForceAttemptHTTP2: v2}
				defer tr.CloseIdleConnections()
				return strings.ReplaceAll(f(t, &http.Client{Transport: tr}), t.addr, "ADDR")
			})
		}
		do := func(c *http.Client, t *target, method, path string, body []byte, kv ...string) string {
			rq, err := http.NewRequest(method, "https://"+t.addr+path, bytes.NewReader(body))
			must(err)
			for i := 0; i+1 < len(kv); i += 2 {
				rq.Header.Add(kv[i], kv[i+1])
			}
			rs, err := c.Do(rq)
			if err != nil {
				return scrub(err.Error(), t) + "\n"
			}
			defer rs.Body.Close()
			b, err := io.ReadAll(rs.Body)
			return fmt.Sprintf("%s %s len=%d\n%s\n%s %v\n", rs.Proto, rs.Status, rs.ContentLength, headText(rs.Header), shortBody(b), err)
		}
		web("mix", nil, func(t *target, c *http.Client) string {
			return do(c, t, "GET", "/a?b=c", nil, "x-do", "see") + do(c, t, "POST", "/a", pattern(3<<20)) + do(c, t, "POST", "/a", pattern(100), "x-do", "size 2000000") +
				do(c, t, "HEAD", "/a", nil, "x-do", "size 20") + do(c, t, "POST", "/a", nil, "x-do", "fail 404 not here") + do(c, t, "OPTIONS", "/a", nil) + do(c, t, "POST", "/a", []byte("b"), "x-do", "sleep 50")
		})
		web("coding", nil, func(t *target, c *http.Client) string {
			s := ""
			for _, k := range []string{"gzip", "zstd", "deflate", "snappy-block", "lz4", "br"} {
				s += do(c, t, "POST", "/a", pack(k, pattern(200000)), "content-encoding", strings.TrimSuffix(k, "-block"))
			}
			return s + do(c, t, "POST", "/a", []byte("not gzip at all..."), "content-encoding", "gzip")
		})
		web("limit", []string{"max_body=1000"}, func(t *target, c *http.Client) string {
			return do(c, t, "POST", "/a", pattern(1000)) + do(c, t, "POST", "/a", pattern(1001)) + do(c, t, "POST", "/a", pack("gzip", make([]byte, 100000)), "content-encoding", "gzip") + do(c, t, "POST", "/a", pattern(10))
		})
		web("cors", []string{"origin=http://a.b", "response_header=X-Extra:1"}, func(t *target, c *http.Client) string {
			return do(c, t, "OPTIONS", "/a", nil, "origin", "http://a.b", "access-control-request-method", "POST") + do(c, t, "GET", "/a", nil, "origin", "http://a.b")
		})
		web("many", nil, func(t *target, c *http.Client) string {
			return webMany("https://"+t.addr, c.Transport.(*http.Transport).Clone())
		})
		web("mtls-refused", []string{"client_ca_file=" + cf("ca.crt")}, func(t *target, c *http.Client) string {
			// Go's client loses the alert now and then to a race of its own.
			s := ""
			for range 50 {
				if s = do(c, t, "GET", "/", nil); strings.Contains(s, `": remote error`) {
					break
				}
			}
			return s
		})
	}
	h2web := func(name string, o []string, f func(h *h2raw)) {
		add("https/raw/"+name, "http", append(serverCert("server"), o...), func(t *target) string {
			h := openRaw(t, clientCfg(h2only)).hello()
			defer h.c.Close()
			f(h)
			return h.drain()
		})
	}
	pseudo := func(more ...string) []string {
		return append([]string{":method", "POST", ":scheme", "https", ":path", "/p", ":authority", "h"}, more...)
	}
	h2web("ok", nil, func(h *h2raw) {
		h.headers(1, false, pseudo("x-do", "see")...)
		h.f.WriteData(1, true, []byte("abc"))
	})
	h2web("get", nil, func(h *h2raw) {
		h.headers(1, true, ":method", "GET", ":scheme", "https", ":path", "/p?q", ":authority", "h", "x-do", "see")
	})
	h2web("no-path", nil, func(h *h2raw) { h.headers(1, true, ":method", "GET", ":scheme", "https", ":authority", "h") })
	h2web("bad-path", nil, func(h *h2raw) {
		h.headers(1, true, ":method", "GET", ":scheme", "https", ":path", "p", ":authority", "h", "x-do", "see")
	})
	h2web("bad-escape", nil, func(h *h2raw) {
		h.headers(1, true, ":method", "GET", ":scheme", "https", ":path", "/%zz", ":authority", "h", "x-do", "see")
	})
	h2web("no-method", nil, func(h *h2raw) { h.headers(1, true, ":scheme", "https", ":path", "/", ":authority", "h") })
	h2web("no-scheme", nil, func(h *h2raw) { h.headers(1, true, ":method", "GET", ":path", "/", ":authority", "h") })
	h2web("bad-scheme", nil, func(h *h2raw) {
		h.headers(1, true, ":method", "GET", ":scheme", "ftp", ":path", "/", ":authority", "h", "x-do", "see")
	})
	h2web("no-authority", nil, func(h *h2raw) { h.headers(1, true, ":method", "GET", ":scheme", "https", ":path", "/", "x-do", "see") })
	h2web("host", nil, func(h *h2raw) {
		h.headers(1, true, ":method", "GET", ":scheme", "https", ":path", "/", "host", "other", "x-do", "see")
	})
	h2web("star", nil, func(h *h2raw) {
		h.headers(1, true, ":method", "OPTIONS", ":scheme", "https", ":path", "*", ":authority", "h", "x-do", "see")
	})
	h2web("connect", nil, func(h *h2raw) { h.headers(1, true, ":method", "CONNECT", ":authority", "h:1", "x-do", "see") })
	h2web("connection", nil, func(h *h2raw) { h.headers(1, true, pseudo("connection", "close")...) })
	h2web("te", nil, func(h *h2raw) { h.headers(1, true, pseudo("te", "gzip")...) })
	h2web("te-trailers", nil, func(h *h2raw) { h.headers(1, true, pseudo("te", "trailers", "x-do", "see")...) })
	h2web("upper", nil, func(h *h2raw) { h.headers(1, true, pseudo("X-Up", "1")...) })
	h2web("cookies", nil, func(h *h2raw) { h.headers(1, true, pseudo("cookie", "a=1", "cookie", "b=2", "x-do", "see")...) })
	h2web("cl-mismatch", nil, func(h *h2raw) {
		h.headers(1, false, pseudo("content-length", "10")...)
		h.f.WriteData(1, true, []byte("abc"))
	})
	h2web("cl-over", nil, func(h *h2raw) {
		h.headers(1, false, pseudo("content-length", "2")...)
		h.f.WriteData(1, true, []byte("abc"))
	})
	h2web("trailers", nil, func(h *h2raw) {
		h.headers(1, false, pseudo("trailer", "x-t")...)
		h.f.WriteData(1, false, []byte("abc"))
		h.headers(1, true, "x-t", "1")
	})
	h2web("trailers-no-end", nil, func(h *h2raw) {
		h.headers(1, false, pseudo()...)
		h.headers(1, false, "x-t", "1")
	})
	h2web("trailers-pseudo", nil, func(h *h2raw) {
		h.headers(1, false, pseudo()...)
		h.headers(1, true, ":path", "1")
	})
	h2web("data-after-end", nil, func(h *h2raw) {
		h.headers(1, true, pseudo("x-do", "sleep 50")...)
		h.f.WriteData(1, true, []byte("abc"))
	})
	h2web("expect", nil, func(h *h2raw) {
		h.headers(1, false, pseudo("expect", "100-continue")...)
		time.Sleep(50 * time.Millisecond)
		h.f.WriteData(1, true, []byte("abc"))
	})
	h2web("over-limit", []string{"max_body=10"}, func(h *h2raw) {
		h.headers(1, false, pseudo()...)
		h.f.WriteData(1, false, make([]byte, 5000))
	})
	h2web("over-limit-declared", []string{"max_body=10"}, func(h *h2raw) {
		h.headers(1, false, pseudo("content-length", "5000")...)
	})
	h2web("rst", nil, func(h *h2raw) {
		h.headers(1, true, pseudo("x-do", "wait 300")...)
		time.Sleep(50 * time.Millisecond)
		h.f.WriteRSTStream(1, http2.ErrCodeCancel)
		time.Sleep(100 * time.Millisecond)
		h.headers(3, true, pseudo("x-do", "cancelled")...)
	})
	h2web("ping", nil, func(h *h2raw) { h.f.WritePing(false, [8]byte{1, 2}) })
	h2web("even", nil, func(h *h2raw) { h.headers(2, true, pseudo()...) })
	h2web("backwards", nil, func(h *h2raw) { h.headers(5, true, pseudo("x-do", "sleep 100")...); h.headers(3, true, pseudo()...) })
	h2web("window-zero", nil, func(h *h2raw) { h.f.WriteWindowUpdate(0, 0) })
	h2web("settings-bad", nil, func(h *h2raw) { h.f.WriteSettings(http2.Setting{ID: http2.SettingInitialWindowSize, Val: 1 << 31}) })
	h2web("data-idle", nil, func(h *h2raw) { h.f.WriteData(9, true, []byte("x")) })
	h2web("too-large", nil, func(h *h2raw) {
		h.quiet = 1500 * time.Millisecond
		h.f.WriteRawFrame(http2.FrameData, 0, 1, make([]byte, 1<<20+1))
	})
	h2web("push", nil, func(h *h2raw) {
		h.f.WritePushPromise(http2.PushPromiseParam{StreamID: 1, PromiseID: 2, BlockFragment: h.block("a", "b"), EndHeaders: true})
	})
	h2web("goaway", nil, func(h *h2raw) {
		h.headers(1, true, pseudo("x-do", "sleep 50")...)
		h.f.WriteGoAway(0, 0, nil)
	})
	h2web("idle", []string{"idle_timeout=300"}, func(h *h2raw) { h.quiet = 2 * time.Second; h.headers(1, true, pseudo()...) })
	h2web("read-timeout", []string{"read_timeout=300"}, func(h *h2raw) { h.quiet = 2 * time.Second; h.headers(1, false, pseudo()...) })
	h2web("write-timeout", []string{"write_timeout=300"}, func(h *h2raw) { h.quiet = 2 * time.Second; h.headers(1, true, pseudo("x-do", "sleep 900")...) })
	h2web("hpack-garbage", nil, func(h *h2raw) {
		h.f.WriteHeaders(http2.HeadersFrameParam{StreamID: 1, BlockFragment: []byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff}, EndHeaders: true})
	})
	h2web("late-data", nil, func(h *h2raw) {
		h.headers(1, true, pseudo()...)
		time.Sleep(50 * time.Millisecond)
		h.f.WriteData(1, true, []byte("x"))
	})
	h2web("rst-idle", nil, func(h *h2raw) { h.f.WriteRSTStream(7, 0) })
	h2web("window-idle", nil, func(h *h2raw) { h.f.WriteWindowUpdate(7, 1) })
	h2web("settings-twice", nil, func(h *h2raw) {
		h.f.WriteSettings(http2.Setting{ID: 3, Val: 1}, http2.Setting{ID: 3, Val: 2})
	})
	h2web("settings-push", nil, func(h *h2raw) { h.f.WriteSettings(http2.Setting{ID: 2, Val: 2}) })
	h2web("settings-frame", nil, func(h *h2raw) { h.f.WriteSettings(http2.Setting{ID: 5, Val: 2}) })
	h2web("settings-acks", nil, func(h *h2raw) { h.f.WriteSettingsAck(); h.f.WriteSettingsAck() })
	h2web("userinfo", nil, func(h *h2raw) {
		h.headers(1, true, ":method", "GET", ":scheme", "https", ":path", "/", ":authority", "u@h")
	})
	h2web("cl-ended", nil, func(h *h2raw) { h.headers(1, true, pseudo("content-length", "4", "x-do", "see")...) })
	h2web("coding-missing", []string{"coding=nope"}, func(h *h2raw) { h.headers(1, true, pseudo("content-encoding", "nope")...) })
	h2web("max-streams", []string{"workers=256"}, func(h *h2raw) {
		h.quiet = 2 * time.Second
		// In one piece, so that the last request arrives while the first is still busy.
		var all bytes.Buffer
		was := h.f
		h.f = http2.NewFramer(&all, h.c)
		h.f.WriteSettingsAck()
		for i := uint32(0); i < 251; i++ {
			h.headers(i*2+1, true, pseudo("x-do", "sleep 1000")...)
		}
		h.f = was
		h.c.Write(all.Bytes())
	})
	h2web("large-head", nil, func(h *h2raw) {
		h.f.WriteHeaders(http2.HeadersFrameParam{StreamID: 1, BlockFragment: h.block(pseudo()...), EndStream: true})
		for i := 0; i < 70; i++ {
			h.f.WriteContinuation(1, i == 69, h.block("x-pad", strings.Repeat("a", 16000)))
		}
	})

	add("stop/h2-idle", "http", serverCert("server"), func(t *target) string {
		h := openRaw(t, clientCfg(h2only)).hello()
		defer h.c.Close()
		h.headers(1, true, pseudo()...)
		time.Sleep(100 * time.Millisecond)
		return t.stop(3000) + h.drain()
	})
	add("stop/h2-busy", "http", serverCert("server"), func(t *target) string {
		h := openRaw(t, clientCfg(h2only)).hello()
		defer h.c.Close()
		h.headers(1, true, pseudo("x-do", "sleep 500")...)
		time.Sleep(100 * time.Millisecond)
		return t.stop(3000) + h.drain()
	})
	add("tls/reload", "grpc", nil, nil)
	scases[len(scases)-1].o = func() opts {
		copyFile("server", "live")
		return opts{"cert_file=" + cf("live.crt"), "key_file=" + cf("live.key"), "reload_interval=100"}
	}
	scases[len(scases)-1].run = func(t *target) string {
		who := func() string {
			c, err := tls.Dial("tcp", t.addr, clientCfg(h2only))
			if err != nil {
				return err.Error()
			}
			defer c.Close()
			return c.ConnectionState().PeerCertificates[0].Subject.CommonName
		}
		s := who()
		copyFile("server2", "live")
		time.Sleep(250 * time.Millisecond)
		who()
		time.Sleep(50 * time.Millisecond)
		s += " " + who()
		os.WriteFile(cf("live.crt"), []byte("broken"), 0o600)
		time.Sleep(250 * time.Millisecond)
		return s + " " + who() + " " + who()
	}
	add("tls/reload-client-ca", "grpc", nil, nil)
	scases[len(scases)-1].o = func() opts {
		b, _ := os.ReadFile(cf("ca.crt"))
		os.WriteFile(cf("liveca.crt"), b, 0o600)
		return append(serverCert("server"), "client_ca_file="+cf("liveca.crt"), "client_ca_reload=true")
	}
	scases[len(scases)-1].run = func(t *target) string {
		try := func(n string) string {
			return shake(t, clientCfg(func(c *tls.Config) {
				h2only(c)
				p := pair(n)
				c.GetClientCertificate = func(*tls.CertificateRequestInfo) (*tls.Certificate, error) { return &p, nil }
			})) + "\n"
		}
		s := try("client") + try("client2")
		b, _ := os.ReadFile(cf("otherca.crt"))
		os.WriteFile(cf("liveca.crt"), b, 0o600)
		time.Sleep(500 * time.Millisecond)
		return s + try("client") + try("client2")
	}
}

func copyFile(from, to string) {
	for _, e := range []string{".crt", ".key"} {
		b, err := os.ReadFile(cf(from + e))
		must(err)
		must(os.WriteFile(cf(to+e), b, 0o600))
	}
}
