package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"fmt"
	"math/rand"
	"net"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	_ "go.opentelemetry.io/collector/config/configgrpc"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/keepalive"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

const unary = "/test.Echo/Unary"

func dialGrpc(t *target, extra ...grpc.DialOption) *grpc.ClientConn {
	addr := t.addr
	if strings.HasPrefix(addr, "/") {
		addr = "unix://" + addr
	}
	o := append([]grpc.DialOption{
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithDefaultCallOptions(grpc.ForceCodec(raw{}), grpc.MaxCallRecvMsgSize(64<<20)),
	}, extra...)
	cc, err := grpc.NewClient(addr, o...)
	must(err)
	return cc
}

func mdText(md metadata.MD) string {
	var l []string
	for k, vs := range md {
		if k == "date" {
			continue
		}
		for _, v := range vs {
			if strings.HasSuffix(k, "-bin") {
				v = hex.EncodeToString([]byte(v))
			}
			l = append(l, fmt.Sprintf("%s=%q", k, v))
		}
	}
	sort.Strings(l)
	return "{" + strings.Join(l, " ") + "}"
}

func shortBody(b []byte) string {
	if len(b) < 600 && !bytes.ContainsRune(b, 0) {
		return string(b)
	}
	h := uint32(2166136261)
	for _, c := range b {
		h = (h ^ uint32(c)) * 16777619
	}
	return fmt.Sprintf("<%d bytes %08x>", len(b), h)
}

func call(ctx context.Context, cc *grpc.ClientConn, method, do string, in []byte, o ...grpc.CallOption) string {
	if do != "" {
		ctx = metadata.AppendToOutgoingContext(ctx, "x-do", do)
	}
	var out []byte
	var h, tr metadata.MD
	err := cc.Invoke(ctx, method, &in, &out, append(o, grpc.Header(&h), grpc.Trailer(&tr))...)
	s := status.Convert(err)
	return fmt.Sprintf("%s %q details=%d h=%s t=%s\n%s", s.Code(), s.Message(), len(s.Details()), mdText(h), mdText(tr), shortBody(out))
}

func pattern(n int) []byte {
	b := make([]byte, n)
	x := uint32(1)
	for i := range b {
		x = x*1664525 + 1013904223
		b[i] = byte(x>>24) & 0x3f
	}
	return b
}

func simple(name string, o []string, do string, in []byte, co ...grpc.CallOption) {
	add("grpc/"+name, "grpc", o, func(t *target) string {
		cc := dialGrpc(t)
		defer cc.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		return call(ctx, cc, unary, do, in, co...)
	})
}

func short() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 20*time.Second)
}

func grpcCases() {
	for _, n := range []int{0, 1, 5, 1000, 16378, 16379, 16380, 65530, 65531, 100000, 1 << 20, 4<<20 - 1, 4 << 20, 4<<20 + 1, 9 << 20} {
		simple(fmt.Sprintf("echo/%d", n), nil, "", pattern(n))
	}
	for _, c := range []string{"gzip", "snappy", "zstd"} {
		for _, n := range []int{0, 1, 5000, 300000, 4 << 20, 4<<20 + 1, 20 << 20} {
			simple(fmt.Sprintf("%s/%d", c, n), nil, "", pattern(n), grpc.UseCompressor(c))
		}
		simple(c+"/bomb", nil, "", make([]byte, 50<<20), grpc.UseCompressor(c))
		simple(c+"/bomb-1mib", []string{"max_recv_mib=1"}, "", make([]byte, 5<<20), grpc.UseCompressor(c))
		simple(c+"/size", nil, "size 100000", nil, grpc.UseCompressor(c))
		simple(c+"/fail", nil, "fail 03 bad thing", pattern(100), grpc.UseCompressor(c))
	}
	simple("max-recv-1", []string{"max_recv_mib=1"}, "", pattern(1<<20))
	simple("max-recv-1-over", []string{"max_recv_mib=1"}, "", pattern(1<<20+1))
	simple("max-recv-20", []string{"max_recv_mib=20"}, "", pattern(20<<20))
	for _, n := range []int{0, 1, 16384, 65536, 1 << 20, 30 << 20} {
		simple(fmt.Sprintf("size/%d", n), nil, fmt.Sprintf("size %d", n), nil)
	}
	simple("md", nil, "md", []byte("x"))
	simple("details", nil, "details", nil)
	simple("mdfail", nil, "mdfail", nil)
	simple("mdfail/gzip", nil, "mdfail", nil, grpc.UseCompressor("gzip"))
	simple("sleep", nil, "sleep 50", []byte("slept"))
	for i := 0; i <= 20; i++ {
		simple(fmt.Sprintf("fail/%d", i), nil, fmt.Sprintf("fail %02d code %d", i, i), nil)
	}
	simple("fail/percent", nil, "fail 05 100% of \"it\" ~ ends", nil)
	simple("fail/empty", nil, "fail 05 ", nil)
	add("grpc/methods", "grpc", nil, func(t *target) string {
		cc := dialGrpc(t)
		defer cc.Close()
		s := ""
		for _, m := range []string{"/test.Echo/Other", "/test.Echo/Nope", "/test.Nope/Unary", "/x/y/z", "/test.Echo/", "//", "/test.Echo/Unary/", "/a/\xc3\xa9"} {
			ctx, cancel := short()
			s += m + " " + call(ctx, cc, m, "", []byte("q")) + "\n"
			cancel()
		}
		return s
	})
	add("grpc/see", "grpc", nil, func(t *target) string {
		cc := dialGrpc(t, grpc.WithAuthority("auth.example"), grpc.WithUserAgent("ua/1"))
		defer cc.Close()
		ctx := metadata.AppendToOutgoingContext(context.Background(), "a", "1", "a", "2", "b-bin", "\x00\x01\x02", "c", "spa ce", "d", "", "long", strings.Repeat("q", 9000))
		s := call(ctx, cc, unary, "see", []byte("abc"))
		c2, cancel := context.WithTimeout(ctx, 30*time.Hour)
		defer cancel()
		s += call(c2, cc, unary, "see", nil)
		return strings.ReplaceAll(s, hex.EncodeToString([]byte("107999")), "T")
	})
	add("grpc/deadline", "grpc", nil, func(t *target) string {
		cc := dialGrpc(t)
		defer cc.Close()
		s := ""
		ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
		s += oneDeadline(call(ctx, cc, unary, "wait", nil))
		cancel()
		time.Sleep(200 * time.Millisecond)
		return s + call(context.Background(), cc, unary, "cancelled", nil)
	})
	add("grpc/cancel", "grpc", nil, func(t *target) string {
		cc := dialGrpc(t)
		defer cc.Close()
		s := ""
		for i := 0; i < 3; i++ {
			ctx, cancel := context.WithCancel(context.Background())
			time.AfterFunc(80*time.Millisecond, cancel)
			s += call(ctx, cc, unary, "wait", nil)
		}
		time.Sleep(200 * time.Millisecond)
		return s + call(context.Background(), cc, unary, "cancelled", nil)
	})
	add("grpc/disconnect", "grpc", nil, func(t *target) string {
		cc := dialGrpc(t)
		for i := 0; i < 3; i++ {
			go call(context.Background(), cc, unary, "wait", nil)
		}
		time.Sleep(150 * time.Millisecond)
		cc.Close()
		time.Sleep(200 * time.Millisecond)
		cc = dialGrpc(t)
		defer cc.Close()
		return call(context.Background(), cc, unary, "cancelled", nil)
	})
	add("grpc/many", "grpc", nil, func(t *target) string {
		var wg sync.WaitGroup
		var mu sync.Mutex
		bad := map[string]int{}
		for c := 0; c < 4; c++ {
			cc := dialGrpc(t)
			defer cc.Close()
			for g := 0; g < 100; g++ {
				wg.Add(1)
				go func() {
					defer wg.Done()
					r := rand.New(rand.NewSource(int64(c*1000 + g)))
					for i := 0; i < 40; i++ {
						in := pattern(r.Intn(40000))
						var out []byte
						var o []grpc.CallOption
						if k := r.Intn(6); k < 3 {
							o = append(o, grpc.UseCompressor([]string{"gzip", "snappy", "zstd"}[k]))
						}
						ctx := context.Background()
						if r.Intn(20) == 0 {
							ctx = metadata.AppendToOutgoingContext(ctx, "x-do", "sleep 3")
						}
						err := cc.Invoke(ctx, unary, &in, &out, o...)
						if err != nil || !bytes.Equal(in, out) {
							mu.Lock()
							bad[fmt.Sprint(err, len(in), len(out))]++
							mu.Unlock()
						}
					}
				}()
			}
		}
		wg.Wait()
		return fmt.Sprint(bad)
	})
	add("grpc/slow-reader", "grpc", nil, func(t *target) string {
		cc := dialGrpc(t, grpc.WithInitialWindowSize(65535), grpc.WithInitialConnWindowSize(65535), grpc.WithContextDialer(func(ctx context.Context, a string) (net.Conn, error) {
			c, err := net.Dial("tcp", a)
			if err != nil {
				return nil, err
			}
			c.(*net.TCPConn).SetReadBuffer(4096)
			return slowConn{c}, nil
		}))
		defer cc.Close()
		res := make([]string, 8)
		var wg sync.WaitGroup
		for i := range res {
			wg.Add(1)
			go func() {
				defer wg.Done()
				res[i] = call(context.Background(), cc, unary, fmt.Sprintf("size %d", 200000+i), nil)
			}()
		}
		wg.Wait()
		return strings.Join(res, "\n")
	})
	add("grpc/unix", "grpc", []string{"transport=unix", "endpoint=" + sock("grpc")}, func(t *target) string {
		cc := dialGrpc(t, grpc.WithAuthority("u"))
		defer cc.Close()
		return t.addr[strings.LastIndex(t.addr, "/"):] + call(context.Background(), cc, unary, "see", []byte("abc"))
	})
	add("grpc/ipv6", "grpc", []string{"endpoint=[::1]:0"}, func(t *target) string {
		cc := dialGrpc(t, grpc.WithAuthority("u"))
		defer cc.Close()
		return call(context.Background(), cc, unary, "see", []byte("abc"))
	})
	add("grpc/any-host", "grpc", []string{"endpoint=:0"}, func(t *target) string {
		_, p, _ := net.SplitHostPort(t.addr)
		s := strings.TrimSuffix(t.addr, p)
		for _, h := range []string{"127.0.0.1", "::1"} {
			cc := dialGrpc(&target{addr: net.JoinHostPort(h, p)}, grpc.WithAuthority("u"))
			s += call(context.Background(), cc, unary, "", []byte("abc"))
			cc.Close()
		}
		return s
	})
	for _, e := range []string{"127.0.0.1", "127.0.0.1:http", "127.0.0.1:99999", "127.0.0.1:nosuch", "[::1", "::1:80", "no.such.host.invalid:0", "192.0.2.1:0", "localhost:0", "tcp4|[::1]:0", "tcp6|127.0.0.1:0", "tcp4|:0", "tcp6|:0", "udp|:0", "bogus|:0", "unix|/no/such/dir/x"} {
		o := []string{"endpoint=" + e}
		if a, b, ok := strings.Cut(e, "|"); ok {
			o = []string{"transport=" + a, "endpoint=" + b}
		}
		add("grpc/listen/"+e, "grpc", o, func(t *target) string {
			h, _, _ := net.SplitHostPort(t.addr)
			return h
		})
	}
	add("grpc/listen/in-use", "grpc", []string{"endpoint=" + busy()}, func(t *target) string { return "started" })
	add("grpc/keepalive-client", "grpc", []string{"min_time=100", "permit=true"}, func(t *target) string {
		cc := dialGrpc(t, grpc.WithKeepaliveParams(keepalive.ClientParameters{Time: 10 * time.Second, Timeout: time.Second, PermitWithoutStream: true}))
		defer cc.Close()
		return call(context.Background(), cc, unary, "sleep 300", []byte("k"))
	})
	add("grpc/max-age", "grpc", []string{"max_age=200", "max_age_grace=5000"}, func(t *target) string {
		cc := dialGrpc(t)
		defer cc.Close()
		s := call(context.Background(), cc, unary, "sleep 600", []byte("in flight across the age limit"))
		for i := 0; i < 20; i++ {
			s += call(context.Background(), cc, unary, "sleep 40", nil)
		}
		return s
	})
	add("grpc/max-age-grace", "grpc", []string{"max_age=200", "max_age_grace=200"}, func(t *target) string {
		cc := dialGrpc(t)
		defer cc.Close()
		t0 := time.Now()
		s := call(context.Background(), cc, unary, "wait 3000", nil)
		s = strings.ReplaceAll(s, t.addr, "ADDR")
		return s + fmt.Sprint(" in time ", time.Since(t0) < 2500*time.Millisecond && time.Since(t0) > 300*time.Millisecond)
	})
	add("stop/idle", "grpc", nil, func(t *target) string {
		cc := dialGrpc(t)
		defer cc.Close()
		s := call(context.Background(), cc, unary, "", []byte("k"))
		s += t.stop(3000)
		ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		defer cancel()
		return s + status.Code(cc.Invoke(ctx, unary, &[]byte{}, &[]byte{})).String()
	})
	add("stop/busy", "grpc", nil, func(t *target) string {
		cc := dialGrpc(t)
		defer cc.Close()
		ch := make(chan string)
		go func() { ch <- call(context.Background(), cc, unary, "sleep 500", []byte("k")) }()
		time.Sleep(150 * time.Millisecond)
		s := t.stop(5000)
		return s + <-ch
	})
	add("stop/deadline", "grpc", nil, func(t *target) string {
		cc := dialGrpc(t)
		defer cc.Close()
		ch := make(chan string)
		go func() { ch <- call(context.Background(), cc, unary, "wait 20000", []byte("k")) }()
		time.Sleep(150 * time.Millisecond)
		s := t.stop(200)
		return s + strings.ReplaceAll(<-ch, t.addr, "ADDR")
	})
}

type slowConn struct{ net.Conn }

func (c slowConn) Read(b []byte) (int, error) {
	time.Sleep(200 * time.Microsecond)
	return c.Conn.Read(b[:min(len(b), 3000)])
}

var sockN int

// oneDeadline settles on one text for a deadline that client and server both keep: grpc-go shows
// whichever timer ran out first, its own or, through a reset, the server's.
func oneDeadline(s string) string {
	return strings.ReplaceAll(s, `DeadlineExceeded "stream terminated by RST_STREAM with error code: CANCEL"`, `DeadlineExceeded "context deadline exceeded"`)
}

func sock(name string) string {
	sockN++
	return fmt.Sprintf("%s/%s%d.sock", certDir, name, sockN)
}

func busy() string {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	must(err)
	return l.Addr().String()
}

func pool(names ...string) *x509.CertPool {
	p := x509.NewCertPool()
	for _, n := range names {
		b, err := os.ReadFile(cf(n))
		must(err)
		p.AppendCertsFromPEM(b)
	}
	return p
}

func pair(name string) tls.Certificate {
	c, err := tls.LoadX509KeyPair(cf(name+".crt"), cf(name+".key"))
	must(err)
	return c
}

func withTLS(c *tls.Config) grpc.DialOption {
	return grpc.WithTransportCredentials(credentials.NewTLS(c))
}
