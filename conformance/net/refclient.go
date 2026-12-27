package main

import (
	"bufio"
	"context"
	"encoding/hex"
	"fmt"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"go.opentelemetry.io/collector/component/componenttest"
	"go.opentelemetry.io/collector/config/configcompression"
	"go.opentelemetry.io/collector/config/configgrpc"
	"go.opentelemetry.io/collector/config/configopaque"
	"go.opentelemetry.io/collector/config/configoptional"
	"go.opentelemetry.io/collector/config/configtls"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

// The reference client speaks the same command language as the Blood peer's client half and is
// built from the collector's own client configuration.

func clientMain(kind string, args []string) {
	o := opts(args)
	if kind == "http" {
		httpClientMain(o)
		return
	}
	cc := configgrpc.NewDefaultClientConfig()
	cc.Endpoint = o.get("endpoint")
	cc.Authority = o.get("authority")
	if len(o.all("balancer")) > 0 {
		cc.BalancerName = o.get("balancer")
	}
	if s := o.get("shuffle"); s != "" {
		cc.PickFirst = configoptional.Some(configgrpc.PickFirstConfig{ShuffleAddressList: s == "true"})
	}
	cc.Compression = configcompression.Type(o.get("compression"))
	for _, h := range o.all("header") {
		k, v, _ := strings.Cut(h, ":")
		cc.Headers.Set(k, configopaque.String(v))
	}
	cc.Keepalive = configoptional.Some(configgrpc.KeepaliveClientConfig{
		Time: o.ms("ka_time", 10*time.Second), Timeout: o.ms("ka_timeout", 10*time.Second), PermitWithoutStream: o.get("permit") == "true",
	})
	if o.get("no_keepalive") == "true" {
		cc.Keepalive = configoptional.None[configgrpc.KeepaliveClientConfig]()
	}
	cc.TLS = clientTLS(o)
	cc.UserAgent = o.get("user_agent")
	cc.WaitForReady = o.get("wait_for_ready") == "true"
	if err := cc.Validate(); err != nil {
		fmt.Println("INVALID " + hxText(err.Error()))
		return
	}
	conn, err := cc.ToClientConn(context.Background(), nil, componenttest.NewNopTelemetrySettings(), configgrpc.WithGrpcDialOption(
		grpc.WithDefaultCallOptions(grpc.ForceCodec(unnamed{}), grpc.MaxCallRecvMsgSize(int(o.num("max_recv", 4<<20))))))
	if err != nil {
		fmt.Println("ERROR " + hxText(err.Error()))
		return
	}
	fmt.Println("READY")
	serveCommands(func(q opts) (string, string) { return refCall(conn, q) }, func(body []byte) int {
		var out []byte
		if conn.Invoke(context.Background(), unary, &body, &out) != nil {
			return -1
		}
		return len(out)
	}, func() { conn.Close() })
}

func clientTLS(o opts) configtls.ClientConfig {
	c := configtls.ClientConfig{Config: tlsConfig(o), Insecure: o.get("insecure") == "true", InsecureSkipVerify: o.get("skip_verify") == "true", ServerName: o.get("server_name")}
	c.CAPem = configopaque.String(o.get("ca_pem"))
	c.IncludeSystemCACertsPool = o.get("system_ca") == "true"
	return c
}

func hx(s string) string { return hex.EncodeToString([]byte(s)) }

// hxText is for texts that are strings in Blood, where any byte that is not UTF-8 becomes U+FFFD.
func hxText(s string) string { return hx(string([]rune(s))) }

// serveCommands runs the commands on standard input. do returns the reply line and a short form
// for counting. echo is one bare call for the throughput comparison.
func serveCommands(do func(q opts) (string, string), echo func(body []byte) int, stop func()) {
	in := bufio.NewReader(os.Stdin)
	var running []chan string
	for {
		line, err := in.ReadString('\n')
		if err != nil {
			break
		}
		verb, rest, _ := strings.Cut(strings.TrimSpace(line), " ")
		var q opts
		if rest != "" {
			for _, p := range strings.Split(rest, "&") {
				u, _ := url.QueryUnescape(p)
				q = append(q, u)
			}
		}
		switch verb {
		case "call":
			s, _ := do(q)
			fmt.Println(s)
		case "go":
			c := make(chan string, 1)
			running = append(running, c)
			go func() { s, _ := do(q); c <- s }()
		case "join":
			for _, c := range running {
				fmt.Println(<-c)
			}
			running = nil
			fmt.Println("JOINED")
		case "many":
			var mu sync.Mutex
			var wg sync.WaitGroup
			seen := map[string]int{}
			for i := int64(0); i < q.num("threads", 1); i++ {
				wg.Add(1)
				go func() {
					defer wg.Done()
					for j := int64(0); j < q.num("n", 1); j++ {
						_, s := do(q)
						mu.Lock()
						seen[s]++
						mu.Unlock()
					}
				}()
			}
			wg.Wait()
			var keys []string
			for k := range seen {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			out := "M"
			for _, k := range keys {
				out += fmt.Sprintf(" %d=%s", seen[k], hx(k))
			}
			fmt.Println(out)
		case "bench":
			var wg sync.WaitGroup
			var n atomic.Int64
			body, end := reqBody(q), time.Now().Add(q.ms("ms", 0))
			for range q.num("threads", 1) {
				wg.Add(1)
				go func() {
					defer wg.Done()
					for time.Now().Before(end) {
						if echo(body) == len(body) {
							n.Add(1)
						}
					}
				}()
			}
			wg.Wait()
			fmt.Println("B", n.Load())
		case "shutdown":
			stop()
			fmt.Println("SHUTDOWN")
		case "close":
			stop()
			for _, c := range running {
				<-c
			}
			fmt.Println("CLOSED")
			return
		}
	}
}

func reqBody(q opts) []byte {
	if n := q.num("size", -1); n >= 0 {
		b := make([]byte, n)
		for i := range b {
			b[i] = byte(i*7 + i/251)
		}
		return b
	}
	return []byte(q.get("body"))
}

func bodyText(b []byte) string {
	if len(b) < 20000 {
		return "body=" + hex.EncodeToString(b)
	}
	h := uint32(2166136261)
	for _, c := range b {
		h = (h ^ uint32(c)) * 16777619
	}
	return fmt.Sprintf("big=%d:%d", len(b), h)
}

func listHex(m map[string][]string) string {
	var l []string
	for k, vs := range m {
		for _, v := range vs {
			l = append(l, hx(k)+":"+hx(v))
		}
	}
	return strings.Join(l, ",")
}

func refCall(cc *grpc.ClientConn, q opts) (string, string) {
	ctx := context.Background()
	if t := q.ms("timeout", 0); t > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, t)
		defer cancel()
	}
	for _, h := range q.all("h") {
		k, v, _ := strings.Cut(h, ":")
		ctx = metadata.AppendToOutgoingContext(ctx, k, v)
	}
	if do := q.get("do"); do != "" {
		ctx = metadata.AppendToOutgoingContext(ctx, "x-do", do)
	}
	var co []grpc.CallOption
	if w := q.get("wfr"); w != "" {
		co = append(co, grpc.WaitForReady(w == "true"))
	}
	if c := q.get("compression"); c != "" {
		co = append(co, grpc.UseCompressor(c))
	}
	method := q.get("method")
	if method == "" {
		method = unary
	}
	in := reqBody(q)
	var out []byte
	var h, tr metadata.MD
	start := time.Now()
	err := cc.Invoke(ctx, method, &in, &out, append(co, grpc.Header(&h), grpc.Trailer(&tr))...)
	ms := time.Since(start).Milliseconds()
	s := status.Convert(err)
	details := ""
	if len(s.Proto().GetDetails()) > 0 {
		b, _ := proto.Marshal(s.Proto())
		details = hex.EncodeToString(b)
	}
	if err != nil {
		out = nil
	}
	line := fmt.Sprintf("R code=%d msg=%s details=%s h=%s t=%s ms=%d %s", s.Code(), hxText(s.Message()), details, listHex(h), listHex(tr), ms, bodyText(out))
	short := fmt.Sprintf("%d %s", s.Code(), s.Message())
	if err == nil && q.get("do") == "" && string(out) != string(in) {
		short = "0 wrong body"
	}
	return line, short
}

var _ = strconv.Itoa

// unnamed keeps the content type "application/grpc", as the collector's own calls have it: only a
// forced codec with a name adds a subtype.
type unnamed struct{ raw }

func (unnamed) Name() string { return "" }
