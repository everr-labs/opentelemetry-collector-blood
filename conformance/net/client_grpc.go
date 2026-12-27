package main

import (
	"crypto/tls"
	"fmt"
	"net"
	"os"
	"strings"
	"time"
)

var proxyAnswers map[string]string

// gc is a gRPC client case against one echo server.
func gc(name string, srv []string, cli []string, script func(e *cenv, p *proc) string) {
	cl("client/grpc/"+name, "grpc", func(e *cenv) []string {
		t := e.serve("grpc", srv...)
		a := t.addr
		if strings.HasPrefix(a, "/") {
			a = "unix://" + a
		}
		return append([]string{"endpoint=" + a, "insecure=true"}, cli...)
	}, script)
}

func once(kv ...string) func(e *cenv, p *proc) string {
	return func(e *cenv, p *proc) string { return p.do(append([]string{"timeout=15000"}, kv...)...) }
}

// settle keeps calling until the text stops changing, for states that take a moment to appear.
func settle(p *proc, want string, kv ...string) string {
	last := ""
	for i := 0; i < 100; i++ {
		if last = p.do(kv...); strings.Contains(last, want) {
			return last
		}
		time.Sleep(20 * time.Millisecond)
	}
	return "never saw " + want + ": " + last
}

func grpcClientCases() {
	gc("echo", nil, nil, func(e *cenv, p *proc) string {
		return p.do("body=hello") + p.do("body=") + p.do("body=x", "method=/test.Echo/Other") + p.do("body=y", "timeout=5000")
	})
	for _, n := range []int{1, 5, 100, 16379, 16384, 65535, 65536, 100000, 1 << 20, 4<<20 - 1} {
		gc(fmt.Sprintf("size/%d", n), nil, nil, once(fmt.Sprintf("size=%d", n)))
	}
	gc("size/request-20MiB", []string{"max_recv_mib=64"}, []string{"max_recv=33554432"}, once("size=20971520"))
	gc("size/response", nil, nil, func(e *cenv, p *proc) string {
		s := ""
		for _, n := range []string{"0", "1", "100000", "4194304", "4194305", "9000000"} {
			s += p.do("do=size " + n)
		}
		return s + p.do("body=still alive")
	})
	gc("size/max-recv", nil, []string{"max_recv=100"}, func(e *cenv, p *proc) string {
		return p.do("do=size 100") + p.do("do=size 101") + p.do("do=size 100000") + p.do("body=ok")
	})
	gc("size/server-limit", []string{"max_recv_mib=1"}, nil, func(e *cenv, p *proc) string {
		return p.do("size=1048576") + p.do("size=1048577") + p.do("size=3000000") + p.do("body=ok")
	})
	for _, c := range []string{"gzip", "snappy", "zstd", "none", ""} {
		gc("coding/"+c, nil, []string{"compression=" + c}, func(e *cenv, p *proc) string {
			return p.do("size=0") + p.do("size=10") + p.do("size=300000") + p.do("do=size 1000000") + p.do("do=size 5000000") + p.do("do=see", "size=50")
		})
	}
	gc("coding/per-call", nil, []string{"compression=gzip"}, func(e *cenv, p *proc) string {
		return p.do("do=see", "body=abc") + p.do("do=see", "compression=zstd", "body=abc") + p.do("do=see", "compression=nope", "body=abc")
	})
	gc("coding/deflate", nil, []string{"compression=deflate"}, once("body=x"))
	gc("coding/lz4", nil, []string{"compression=lz4"}, once("body=x"))
	gc("metadata/answer", nil, nil, func(e *cenv, p *proc) string { return p.do("do=md", "body=b") + p.do("do=mdfail") + p.do("do=details") })
	for i := 0; i <= 17; i++ {
		gc(fmt.Sprintf("status/%d", i), nil, nil, once(fmt.Sprintf("do=fail %d message é %% \"q\" %d", i, i)))
	}
	gc("method/unknown", nil, nil, func(e *cenv, p *proc) string {
		return p.do("method=/test.Echo/Nope") + p.do("method=/nope.X/Y") + p.do("method=/bad") + p.do("method=nope")
	})
	gc("headers/see", nil, []string{"header=x-one:1", "header=X-Two:two words", "header=y-bin:raw\x01", "user_agent=agent/1.0"}, func(e *cenv, p *proc) string {
		return p.do("do=see", "body=abc") + p.do("do=see", "h=x-one:mine", "h=x-one:again") + p.do("do=see", "h=X-New: v ", "timeout=4000000")
	})
	gc("headers/plain-agent", nil, nil, once("do=see"))
	gc("headers/reserved", nil, []string{"header=te:x", "header=content-type:text/plain", "header=grpc-timeout:1S"}, once("do=see"))
	gc("headers/bad", nil, nil, func(e *cenv, p *proc) string {
		return p.do("h=bad key:v") + p.do("h=x:a\x01b") + p.do("h=x:é") + p.do("h=UPPER:v", "do=see") + p.do("h=x-bin:é", "do=see")
	})
	gc("headers/bad-configured", nil, []string{"header=a b:c"}, once("body=x"))
	gc("headers/large", nil, nil, func(e *cenv, p *proc) string {
		return p.do("h=x-big:"+strings.Repeat("v", 40000), "body=x") + p.do("h=x-big:"+strings.Repeat("v", 5000), "do=see")
	})
	gc("authority", nil, []string{"authority=other.example:99"}, once("do=see"))

	gc("deadline", nil, nil, func(e *cenv, p *proc) string {
		r, calls := p.call("do=wait", "timeout=200"), 1
		for ; calls < 6 && strings.Contains(r.text, "RST_STREAM"); calls++ {
			// The Go server's own timer won the race against the client's.
			r = p.call("do=wait", "timeout=200")
		}
		s := r.text + fmt.Sprintf(" about 200ms: %v\n", r.ms >= 199 && r.ms < 320)
		time.Sleep(100 * time.Millisecond)
		return s + strings.Replace(p.do("do=cancelled"), fmt.Sprintf("%q", fmt.Sprint(calls)), "all", 1) + p.do("do=sleep 50", "timeout=3000") + oneDeadline(p.do("timeout=1", "do=wait"))
	})
	gc("deadline/queue", []string{"max_streams=1"}, nil, func(e *cenv, p *proc) string {
		p.send("go", "do=sleep 600")
		time.Sleep(150 * time.Millisecond)
		r := p.call("timeout=150", "body=x")
		return r.text + "\n" + p.join()[0].text + "\n" + p.do("body=after")
	})
	gc("many/small", nil, nil, func(e *cenv, p *proc) string { return p.many("threads=32", "n=100", "size=200") })
	gc("many/large", []string{"max_recv_mib=8"}, nil, func(e *cenv, p *proc) string { return p.many("threads=16", "n=6", "size=900000") })
	gc("many/limited", []string{"max_streams=3"}, nil, func(e *cenv, p *proc) string { return p.many("threads=24", "n=20", "size=20000") })
	gc("many/slow", nil, nil, func(e *cenv, p *proc) string {
		start := time.Now()
		s := p.many("threads=40", "n=2", "do=sleep 100")
		return s + fmt.Sprintf("together: %v\n", time.Since(start) < 1500*time.Millisecond)
	})
	gc("many/tls", serverCert("server", "max_recv_mib=8"), []string{"insecure=false", "ca_file=" + cf("ca.crt")}, func(e *cenv, p *proc) string {
		return p.many("threads=16", "n=20", "size=70000")
	})
	gc("shutdown", nil, nil, func(e *cenv, p *proc) string {
		p.send("go", "do=wait")
		p.send("go", "do=wait", "timeout=20000")
		time.Sleep(200 * time.Millisecond)
		p.send("shutdown")
		s := p.line() + "\n"
		for _, r := range p.join() {
			s += r.text + "\n"
		}
		return s + p.do("body=x") + p.do("body=x", "wfr=true", "timeout=100")
	})

	// Connections that come and go.
	gc("age", []string{"max_age=300", "max_age_grace=2000"}, nil, func(e *cenv, p *proc) string {
		p.send("go", "do=sleep 900", "body=long")
		s := p.many("threads=4", "n=25", "do=sleep 40")
		return s + p.join()[0].text + "\n"
	})
	gc("age/cut", []string{"max_age=250", "max_age_grace=100"}, nil, func(e *cenv, p *proc) string {
		return p.do("do=wait") + p.do("body=again")
	})
	gc("idle", []string{"max_idle=150"}, nil, func(e *cenv, p *proc) string {
		s := p.do("body=a")
		time.Sleep(400 * time.Millisecond)
		s += p.do("body=b")
		time.Sleep(400 * time.Millisecond)
		return s + p.do("body=c")
	})
	gc("idle/pick-first", []string{"max_idle=150"}, []string{"balancer=pick_first"}, func(e *cenv, p *proc) string {
		s := p.do("body=a")
		time.Sleep(400 * time.Millisecond)
		return s + p.do("body=b")
	})
	cl("client/grpc/restart", "grpc", func(e *cenv) []string {
		t := e.serve("grpc")
		e.env = append(e.env, "ADDR="+t.addr)
		return []string{"endpoint=" + t.addr, "insecure=true"}
	}, func(e *cenv, p *proc) string {
		addr := strings.TrimPrefix(e.env[0], "ADDR=")
		s := p.do("body=before")
		p.send("go", "do=wait")
		time.Sleep(150 * time.Millisecond)
		e.stops[0]()
		s += p.join()[0].text + "\n"
		s += settle(p, "refused", "body=down")
		p.send("go", "body=patient", "wfr=true", "timeout=10000")
		time.Sleep(100 * time.Millisecond)
		t := e.serve("grpc", "endpoint="+addr)
		_ = t
		s += p.join()[0].text + "\n"
		return s + p.do("body=after")
	})
	for _, b := range []string{"round_robin", "pick_first"} {
		cl("client/grpc/refused/"+b, "grpc", func(e *cenv) []string {
			return []string{"endpoint=" + e.deadPort(), "insecure=true", "balancer=" + b}
		}, func(e *cenv, p *proc) string {
			s := p.do("body=x") + p.do("body=x")
			r := p.call("body=x", "wfr=true", "timeout=300")
			return s + r.text + fmt.Sprintf(" waited: %v\n", r.ms >= 299)
		})
	}
	cl("client/grpc/refused/config-wait", "grpc", func(e *cenv) []string {
		return []string{"endpoint=" + e.deadPort(), "insecure=true", "wait_for_ready=true"}
	}, func(e *cenv, p *proc) string { return p.do("timeout=300") + p.do("wfr=false") })
	cl("client/grpc/silent", "grpc", func(e *cenv) []string {
		return []string{"endpoint=" + e.listen(func(c net.Conn, n int) { time.Sleep(20 * time.Second) }), "insecure=true"}
	}, func(e *cenv, p *proc) string { return p.do("timeout=300") + p.do("timeout=300", "wfr=true") })

	// Targets.
	target := func(name, form string, o ...string) {
		cl("client/grpc/target/"+name, "grpc", func(e *cenv) []string {
			t := e.serve("grpc", o...)
			_, port, _ := net.SplitHostPort(t.addr)
			f := strings.NewReplacer("ADDR", t.addr, "PORT", port).Replace(form)
			return []string{"endpoint=" + f, "insecure=true"}
		}, once("do=see"))
	}
	target("http", "http://ADDR")
	target("dns", "dns:///ADDR")
	target("dns-single-slash", "dns:/ADDR")
	target("dns-bare", "dns:ADDR")
	target("passthrough", "passthrough:///ADDR")
	target("passthrough-name", "passthrough:///localhost:PORT")
	target("name", "localhost:PORT")
	target("name-dns", "dns:///localhost:PORT")
	target("port-only", ":PORT")
	target("ipv6", "[::1]:PORT", "endpoint=[::1]:0")
	target("name-ipv6", "localhost:PORT", "endpoint=[::1]:0")
	for i, bad := range []string{"", "localhost", "127.0.0.1", "nope", "a:b:c", "dns:///", "dns:///x:", "unix://", "unix://host/x", "unix:///no/such/socket", "unix:rel.sock",
		"localhost:http", "localhost:99999", "passthrough:///", "bogus:///x:1", "http://", "http://localhost", "%zz:1", "dns:///nonexistent.invalid:1",
		"passthrough:///nonexistent.invalid:1", "[::1", "http://nonexistent.invalid:1/path", "ftp://a:1"} {
		cl(fmt.Sprintf("client/grpc/target/bad-%02d", i), "grpc", func(e *cenv) []string { return []string{"endpoint=" + bad, "insecure=true"} },
			func(e *cenv, p *proc) string { return bad + ": " + p.do("timeout=2000") })
		cl(fmt.Sprintf("client/grpc/target/bad-%02d-first", i), "grpc", func(e *cenv) []string { return []string{"endpoint=" + bad, "insecure=true", "balancer=pick_first"} },
			func(e *cenv, p *proc) string { return bad + ": " + p.do("timeout=2000") })
	}
	cl("client/grpc/unix", "grpc", func(e *cenv) []string {
		path := fmt.Sprintf("%s/u%d-%d.sock", certDir, os.Getpid(), time.Now().UnixNano())
		e.serve("grpc", "transport=unix", "endpoint="+path)
		return []string{"endpoint=unix://" + path, "insecure=true"}
	}, once("do=see"))
	for i, c := range [][]string{{"balancer=nope"}, {"balancer=round_robin", "shuffle=true"}, {"balancer=", "shuffle=true"}, {"balancer=pick_first", "shuffle=false"}, {"balancer="}} {
		gc(fmt.Sprintf("balancer/%d", i), nil, c, once("body=x"))
	}
	cl("client/grpc/balancer/two-ports", "grpc", func(e *cenv) []string {
		// One name, two families, one of them dead.
		t := e.serve("grpc")
		_, port, _ := net.SplitHostPort(t.addr)
		return []string{"endpoint=localhost:" + port, "insecure=true", "balancer=pick_first"}
	}, func(e *cenv, p *proc) string { return p.many("threads=8", "n=20", "size=10") })
	cl("client/grpc/balancer/both-families", "grpc", func(e *cenv) []string {
		t := e.serve("grpc")
		_, port, _ := net.SplitHostPort(t.addr)
		e.serve("grpc", "endpoint=[::1]:"+port)
		return []string{"endpoint=localhost:" + port, "insecure=true"}
	}, func(e *cenv, p *proc) string {
		seen := map[string]bool{}
		s := ""
		for i := 0; i < 20; i++ {
			s = p.do("do=cancelled")
			seen[s] = true
			time.Sleep(5 * time.Millisecond)
		}
		return s + p.many("threads=8", "n=20", "size=10")
	})
	cl("client/grpc/keepalive/dead-peer", "grpc", func(e *cenv) []string {
		return []string{"endpoint=" + e.listen(func(c net.Conn, n int) {
			h := serveRaw(c)
			for {
				if f, err := h.f.ReadFrame(); err != nil || f == nil {
					return
				}
			}
		}), "insecure=true", "ka_time=1000", "ka_timeout=1000"}
	}, func(e *cenv, p *proc) string {
		r := p.call("do=wait", "timeout=20000")
		return r.text + fmt.Sprintf(" at 11 s: %v\n", r.ms > 10500 && r.ms < 12500)
	})
	gc("keepalive/too-many-pings", []string{"min_time=60000"}, []string{"ka_time=1000", "permit=true"}, once("do=sleep 100"))

	// TLS.
	type tcase struct {
		name     string
		srv, cli []string
	}
	ca := "ca_file=" + cf("ca.crt")
	for _, t := range []tcase{
		{"plain-verified", serverCert("server"), []string{ca}},
		{"rsa", serverCert("rsaserver"), []string{ca}},
		{"chain", []string{"cert_file=" + cf("chain.crt"), "key_file=" + cf("chained.key")}, []string{ca}},
		{"unknown-ca", serverCert("server"), []string{"ca_file=" + cf("otherca.crt")}},
		{"no-ca", serverCert("server"), nil},
		{"wrong-name", serverCert("wrongname"), []string{ca}},
		{"no-san", serverCert("nosan"), []string{ca}},
		{"name-override", serverCert("wrongname"), []string{ca, "server_name=elsewhere.test"}},
		{"name-override-bad", serverCert("server"), []string{ca, "server_name=elsewhere.test"}},
		{"name-authority-clash", serverCert("server"), []string{ca, "server_name=a.test", "authority=b.test"}},
		{"authority-name", serverCert("wrongname"), []string{ca, "authority=elsewhere.test:1"}},
		{"expired", serverCert("expiredserver"), []string{ca}},
		{"client-only-cert", serverCert("clientonly"), []string{ca}},
		{"skip-verify", serverCert("expiredserver"), []string{"skip_verify=true"}},
		{"skip-verify-ca", serverCert("wrongname"), []string{"skip_verify=true", "ca_file=" + cf("otherca.crt")}},
		{"insecure-with-ca", serverCert("server"), []string{ca, "insecure=true"}},
		{"tls12", serverCert("server", "max_version=1.2"), []string{ca}},
		{"tls13-only", serverCert("server", "min_version=1.3"), []string{ca}},
		{"version-clash", serverCert("server", "max_version=1.2"), []string{ca, "min_version=1.3"}},
		{"version-clash-2", serverCert("server", "min_version=1.3"), []string{ca, "max_version=1.2"}},
		{"cipher", serverCert("server", "max_version=1.2"), []string{ca, "cipher=TLS_ECDHE_ECDSA_WITH_CHACHA20_POLY1305_SHA256"}},
		{"cipher-clash", serverCert("server", "max_version=1.2", "cipher=TLS_ECDHE_ECDSA_WITH_AES_256_GCM_SHA384"), []string{ca, "cipher=TLS_ECDHE_ECDSA_WITH_CHACHA20_POLY1305_SHA256"}},
		{"curve", serverCert("server"), []string{ca, "curve=P384"}},
		{"curve-clash", serverCert("server", "curve=P256"), []string{ca, "curve=X25519"}},
		{"mtls", serverCert("server", "client_ca_file="+cf("ca.crt")), []string{ca, "cert_file=" + cf("client.crt"), "key_file=" + cf("client.key")}},
		{"mtls-missing", serverCert("server", "client_ca_file="+cf("ca.crt")), []string{ca}},
		{"mtls-missing-12", serverCert("server", "max_version=1.2", "client_ca_file="+cf("ca.crt")), []string{ca}},
		{"mtls-wrong-ca", serverCert("server", "client_ca_file="+cf("ca.crt")), []string{ca, "cert_file=" + cf("client2.crt"), "key_file=" + cf("client2.key")}},
		{"mtls-expired", serverCert("server", "client_ca_file="+cf("ca.crt")), []string{ca, "cert_file=" + cf("expired.crt"), "key_file=" + cf("expired.key")}},
		{"to-plain", nil, []string{ca}},
		{"from-plain", serverCert("server"), []string{"insecure=true"}},
		{"missing-ca", serverCert("server"), []string{"ca_file=/no/such/ca"}},
		{"garbage-ca", serverCert("server"), []string{"ca_file=" + cf("garbage.crt")}},
		{"missing-key", serverCert("server"), []string{ca, "cert_file=" + cf("client.crt")}},
		{"mismatched-key", serverCert("server"), []string{ca, "cert_file=" + cf("client.crt"), "key_file=" + cf("server.key")}},
		{"bad-version", serverCert("server"), []string{ca, "min_version=1.9"}},
		{"bad-order", serverCert("server"), []string{ca, "min_version=1.3", "max_version=1.2"}},
		{"bad-curve", serverCert("server"), []string{ca, "curve=P1"}},
	} {
		cl("client/grpc/tls/"+t.name, "grpc", func(e *cenv) []string {
			s := e.serve("grpc", t.srv...)
			_, port, _ := net.SplitHostPort(s.addr)
			e.env = []string{"SSL_CERT_FILE=/dev/null", "SSL_CERT_DIR=/dev/null"}
			return append([]string{"endpoint=localhost:" + port, "balancer=pick_first"}, t.cli...)
		}, func(e *cenv, p *proc) string {
			return strings.ReplaceAll(p.do("do=see", "timeout=8000"), "\n", "\n  ")
		})
	}
	cl("client/grpc/tls/https-scheme", "grpc", func(e *cenv) []string {
		s := e.serve("grpc", serverCert("server")...)
		_, port, _ := net.SplitHostPort(s.addr)
		return []string{"endpoint=https://localhost:" + port, "insecure=true", "skip_verify=true", "balancer=pick_first"}
	}, once("do=see"))
	cl("client/grpc/tls/no-alpn", "grpc", func(e *cenv) []string {
		a := e.listen(func(c net.Conn, n int) {
			t := tls.Server(c, &tls.Config{Certificates: []tls.Certificate{pair("server")}})
			t.Handshake()
			t.Read(make([]byte, 100))
		})
		_, port, _ := net.SplitHostPort(a)
		return []string{"endpoint=127.0.0.1:" + port, ca}
	}, once("body=x"))
	cl("client/grpc/tls/closed-in-handshake", "grpc", func(e *cenv) []string {
		return []string{"endpoint=" + e.listen(func(c net.Conn, n int) { soak(c) }), ca}
	}, once("body=x"))

	// Proxies.
	proxy := func(name string, env func(addr string) []string, answer string, script func(e *cenv, p *proc) string) {
		cl("client/grpc/proxy/"+name, "grpc", func(e *cenv) []string {
			s := e.serve("grpc")
			a := e.listen(func(c net.Conn, n int) { proxyConn(c, s.addr, answer) })
			e.env = env(a)
			return []string{"endpoint=target.test:4317", "insecure=true"}
		}, script)
	}
	httpsProxy := func(a string) []string { return []string{"HTTPS_PROXY=http://" + a} }
	proxy("connect", httpsProxy, "", once("do=see"))
	proxy("bare", func(a string) []string { return []string{"https_proxy=" + a, "HTTPS_PROXY=http://127.0.0.1:1"} }, "", once("do=see"))
	proxy("auth", func(a string) []string { return []string{"HTTPS_PROXY=http://us%20er:p%40ss@" + a} }, "", once("do=see"))
	proxy("refused", httpsProxy, "HTTP/1.1 403 Forbidden\r\nContent-Length: 4\r\nX-A: b\r\n\r\nnope", once("body=x"))
	proxy("garbage", httpsProxy, "what\r\n\r\n", once("body=x"))
	proxy("hangup", httpsProxy, "-", once("body=x"))
	for name, answer := range proxyAnswers {
		proxy("answer/"+name, httpsProxy, answer, once("body=x"))
	}
	proxy("http-only", func(a string) []string { return []string{"HTTP_PROXY=http://" + a} }, "", once("body=x", "timeout=3000"))
	proxy("no-proxy", func(a string) []string { return []string{"HTTPS_PROXY=http://" + a, "NO_PROXY=.test"} }, "", once("body=x", "timeout=3000"))
}

func init() {
	proxyAnswers = map[string]string{
		"no-length": "HTTP/1.1 502 Bad Gateway\r\nB: 2\r\nA: 1\r\nB: 1\r\n\r\nuntil the end",
		"old":       "HTTP/1.0 500 Oh\r\n\r\nold",
		"chunked":   "HTTP/1.1 407 Proxy Authentication Required\r\nTransfer-Encoding: chunked\r\nProxy-Authenticate: Basic\r\n\r\n4\r\nnope\r\n2\r\n!!\r\n0\r\n\r\n",
		"empty":     "HTTP/1.1 503 Nothing\r\nContent-Length: 0\r\n\r\n",
		"short":     "HTTP/1.1 503 Short\r\nContent-Length: 10\r\n\r\nabc",
		"bad-code":  "HTTP/1.1 2x0 Fine\r\n\r\n",
		"bad-proto": "HTTP/one 200 Fine\r\n\r\n",
		"half":      "HTTP/1.1 200 OK\r\nX: ",
		"no-colon":  "HTTP/1.1 200 OK\r\nwhat is this\r\n\r\n",
		"201":       "HTTP/1.1 201 Created\r\n\r\n",
		"204":       "HTTP/1.1 204 No Content\r\nX: y\r\n\r\n",
	}
}
