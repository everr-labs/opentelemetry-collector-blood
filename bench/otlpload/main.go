// Command otlpload sends OTLP traces to a collector and receives what the collector exports.
//
//	otlpload load -proto grpc|http|json -addr HOST:PORT [-c CALLS] [-conns N] [-spans N] [-rate N] [-t DURATION] [-gzip]
//	otlpload call -addr HOST:PORT
//	otlpload sink -grpc HOST:PORT -http HOST:PORT [-delay DURATION]
//	otlpload record [-grpc HOST:PORT] [-http HOST:PORT] [-answers JSON] [-cert FILE -key FILE [-ca FILE]]
//
// load prints one JSON line with its result. sink prints one JSON line with its totals when it gets
// an interrupt, and one for every line it reads from standard input. record prints every request in full
// and answers from a script. call makes one gRPC call for each
// input line {"method", "body", "gzip", "metadata"} with a base64 body and prints what came back.
package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"math/rand"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sort"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/encoding"
	_ "google.golang.org/grpc/encoding/gzip"
	"google.golang.org/grpc/mem"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

const method = "/opentelemetry.proto.collector.trace.v1.TraceService/Export"

// rawCodec passes message bytes through, so that the tools measure the collector and not protobuf.
type rawCodec struct{}

func (rawCodec) Name() string { return "proto" }

func (rawCodec) Marshal(v any) (mem.BufferSlice, error) {
	return mem.BufferSlice{mem.SliceBuffer(*v.(*[]byte))}, nil
}

func (rawCodec) Unmarshal(data mem.BufferSlice, v any) error {
	*v.(*[]byte) = data.Materialize()
	return nil
}

var _ encoding.CodecV2 = rawCodec{}

// Writing protobuf by hand keeps the payload's byte order the one that SDKs send.
type msg struct{ bytes.Buffer }

func (m *msg) varint(v uint64) {
	for v >= 0x80 {
		m.WriteByte(byte(v) | 0x80)
		v >>= 7
	}
	m.WriteByte(byte(v))
}

func (m *msg) field(num int, b []byte) {
	m.varint(uint64(num)<<3 | 2)
	m.varint(uint64(len(b)))
	m.Write(b)
}

func (m *msg) text(num int, s string) { m.field(num, []byte(s)) }

func (m *msg) number(num int, v uint64) {
	m.varint(uint64(num) << 3)
	m.varint(v)
}

func (m *msg) fixed(num int, v uint64) {
	m.varint(uint64(num)<<3 | 1)
	for i := range 8 {
		m.WriteByte(byte(v >> (8 * i)))
	}
}

func attr(key, value string) []byte {
	var v, kv msg
	v.text(1, value)
	kv.text(1, key)
	kv.field(2, v.Bytes())
	return kv.Bytes()
}

func attrInt(key string, value uint64) []byte {
	var v, kv msg
	v.number(3, value)
	kv.text(1, key)
	kv.field(2, v.Bytes())
	return kv.Bytes()
}

var words = []string{"checkout", "cart", "payment", "shipping", "inventory", "session", "search", "profile"}

// payload is one export request with the attributes of an ordinary HTTP server span.
func payload(spans int, seed int64) []byte {
	r := rand.New(rand.NewSource(seed))
	var res, scope, ss, rs, req msg
	for _, a := range [][2]string{
		{"service.name", "shop-" + words[seed%8]}, {"service.version", "1.24.3"}, {"service.instance.id", fmt.Sprintf("%016x", r.Uint64())},
		{"host.name", fmt.Sprintf("ip-10-0-%d-%d", r.Intn(255), r.Intn(255))}, {"telemetry.sdk.language", "go"},
		{"telemetry.sdk.name", "opentelemetry"}, {"telemetry.sdk.version", "1.40.0"}, {"deployment.environment.name", "production"},
	} {
		res.field(1, attr(a[0], a[1]))
	}
	scope.text(1, "go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp")
	scope.text(2, "0.66.0")
	ss.field(1, scope.Bytes())
	now := uint64(1_800_000_000_000_000_000)
	for i := range spans {
		id := make([]byte, 24)
		r.Read(id)
		word := words[r.Intn(8)]
		var s, st msg
		s.field(1, id[:16])
		s.field(2, id[16:])
		if i%4 != 0 {
			r.Read(id[16:])
			s.field(4, id[16:])
		}
		s.text(5, "GET /api/v1/"+word+"/{id}")
		s.number(6, 2)
		start := now + uint64(i)*1_000_000
		s.fixed(7, start)
		s.fixed(8, start+uint64(r.Intn(90_000_000)))
		s.field(9, attr("http.request.method", "GET"))
		s.field(9, attr("url.path", fmt.Sprintf("/api/v1/%s/%d", word, r.Intn(1_000_000))))
		s.field(9, attr("http.route", "/api/v1/"+word+"/{id}"))
		s.field(9, attrInt("http.response.status_code", 200))
		s.field(9, attr("server.address", word+".internal"))
		s.field(9, attrInt("server.port", 8443))
		s.field(9, attr("client.address", fmt.Sprintf("10.%d.%d.%d", r.Intn(255), r.Intn(255), r.Intn(255))))
		s.field(9, attr("user_agent.original", "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36"))
		st.number(3, 1)
		s.field(15, st.Bytes())
		ss.field(2, s.Bytes())
	}
	rs.field(1, res.Bytes())
	rs.field(2, ss.Bytes())
	req.field(1, rs.Bytes())
	return req.Bytes()
}

// next reads a field: its number, its bytes when it has a length, and what follows it.
func next(b []byte) (num int, body, rest []byte, ok bool) {
	varint := func() (v uint64) {
		for i := 0; i < len(b) && i < 10; i++ {
			v |= uint64(b[i]&0x7f) << (7 * i)
			if b[i] < 0x80 {
				b = b[i+1:]
				return v
			}
		}
		b = nil
		return 0
	}
	if len(b) == 0 {
		return 0, nil, nil, false
	}
	tag := varint()
	switch tag & 7 {
	case 0:
		varint()
	case 1:
		b = b[8:]
	case 2:
		n := varint()
		body, b = b[:n], b[n:]
	case 5:
		b = b[4:]
	}
	return int(tag >> 3), body, b, true
}

// count gives the number of messages at a path of field numbers.
func count(b []byte, path ...int) int {
	n := 0
	for {
		num, body, rest, ok := next(b)
		if !ok {
			return n
		}
		if num == path[0] {
			if len(path) == 1 {
				n++
			} else {
				n += count(body, path[1:]...)
			}
		}
		b = rest
	}
}

type totals struct {
	Requests atomic.Int64
	Spans    atomic.Int64
	Bytes    atomic.Int64
}

func (t *totals) add(b []byte) {
	t.Requests.Add(1)
	t.Spans.Add(int64(count(b, 1, 2, 2)))
	t.Bytes.Add(int64(len(b)))
}

func (t *totals) print() {
	fmt.Printf("{\"requests\":%d,\"spans\":%d,\"bytes\":%d}\n", t.Requests.Load(), t.Spans.Load(), t.Bytes.Load())
}

func sink(args []string) {
	fs := flag.NewFlagSet("sink", flag.ExitOnError)
	grpcAddr := fs.String("grpc", "127.0.0.1:24317", "gRPC address")
	httpAddr := fs.String("http", "127.0.0.1:24318", "HTTP address")
	delay := fs.Duration("delay", 0, "time to answer")
	_ = fs.Parse(args)
	var t totals
	ok := []byte{0x0a, 0x00}
	l, err := net.Listen("tcp", *grpcAddr)
	check(err)
	srv := grpc.NewServer(grpc.ForceServerCodecV2(rawCodec{}), grpc.MaxRecvMsgSize(1<<28),
		grpc.InitialWindowSize(1<<24), grpc.InitialConnWindowSize(1<<26),
		grpc.UnknownServiceHandler(func(_ any, s grpc.ServerStream) error {
			var in []byte
			if err := s.RecvMsg(&in); err != nil {
				return err
			}
			t.add(in)
			time.Sleep(*delay)
			return s.SendMsg(&ok)
		}))
	go func() { check(srv.Serve(l)) }()
	h, err := net.Listen("tcp", *httpAddr)
	check(err)
	go func() {
		check(http.Serve(h, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var body io.Reader = r.Body
			if r.Header.Get("Content-Encoding") == "gzip" {
				z, err := gzip.NewReader(body)
				if err != nil {
					http.Error(w, err.Error(), 400)
					return
				}
				body = z
			}
			b, err := io.ReadAll(body)
			if err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			t.add(b)
			time.Sleep(*delay)
			w.Header().Set("Content-Type", "application/x-protobuf")
			_, _ = w.Write(ok)
		})))
	}()
	fmt.Println("ready")
	go func() {
		in := bufio.NewScanner(os.Stdin)
		for in.Scan() {
			t.print()
		}
	}()
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop
	t.print()
}

func check(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "otlpload:", err)
		os.Exit(1)
	}
}

type result struct {
	Seconds   float64 `json:"seconds"`
	Requests  int64   `json:"requests"`
	Errors    int64   `json:"errors"`
	Spans     int64   `json:"spans"`
	Bytes     int64   `json:"bytes"`
	P50       float64 `json:"p50_ms"`
	P90       float64 `json:"p90_ms"`
	P99       float64 `json:"p99_ms"`
	Max       float64 `json:"max_ms"`
	LastError string  `json:"last_error,omitempty"`
}

func load(args []string) {
	fs := flag.NewFlagSet("load", flag.ExitOnError)
	proto := fs.String("proto", "grpc", "grpc, http or json")
	addr := fs.String("addr", "127.0.0.1:14317", "address of the collector")
	calls := fs.Int("c", 32, "calls in flight")
	conns := fs.Int("conns", 8, "gRPC connections")
	spans := fs.Int("spans", 100, "spans per request")
	rate := fs.Float64("rate", 0, "requests per second; 0 sends as fast as answers come")
	span := fs.Duration("t", 5*time.Second, "how long to send")
	zip := fs.Bool("gzip", false, "compress requests")
	jsonFile := fs.String("body", "", "file with the request to send with -proto json")
	_ = fs.Parse(args)

	bodies := make([][]byte, 16)
	for i := range bodies {
		bodies[i] = payload(*spans, int64(i))
	}
	kind := "application/x-protobuf"
	if *proto == "json" {
		b, err := os.ReadFile(*jsonFile)
		check(err)
		bodies = [][]byte{b}
		kind = "application/json"
	}
	size := int64(len(bodies[0]))
	if *zip && *proto != "grpc" {
		for i, b := range bodies {
			var out bytes.Buffer
			z := gzip.NewWriter(&out)
			_, _ = z.Write(b)
			_ = z.Close()
			bodies[i] = out.Bytes()
		}
	}
	var send func(worker int, body []byte) error
	if *proto == "grpc" {
		clients := make([]*grpc.ClientConn, *conns)
		opts := []grpc.CallOption{grpc.ForceCodecV2(rawCodec{})}
		if *zip {
			opts = append(opts, grpc.UseCompressor("gzip"))
		}
		for i := range clients {
			c, err := grpc.NewClient(*addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
			check(err)
			clients[i] = c
		}
		send = func(worker int, body []byte) error {
			var out []byte
			return clients[worker%len(clients)].Invoke(context.Background(), method, &body, &out, opts...)
		}
	} else {
		client := &http.Client{Transport: &http.Transport{MaxIdleConnsPerHost: *calls, MaxConnsPerHost: *calls, DisableCompression: true}}
		url := "http://" + *addr + "/v1/traces"
		send = func(_ int, body []byte) error {
			req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
			if err != nil {
				return err
			}
			req.Header.Set("Content-Type", kind)
			if *zip {
				req.Header.Set("Content-Encoding", "gzip")
			}
			resp, err := client.Do(req)
			if err != nil {
				return err
			}
			b, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode != 200 {
				return fmt.Errorf("HTTP %d: %s", resp.StatusCode, b)
			}
			return nil
		}
	}

	var r result
	var mu sync.Mutex
	var all []time.Duration
	var wg sync.WaitGroup
	begin := time.Now()
	end := begin.Add(*span)
	var ticket atomic.Int64
	for i := range *calls {
		wg.Go(func() {
			var took []time.Duration
			var errs int64
			var last string
			for {
				n := ticket.Add(1) - 1
				start := time.Now()
				if *rate > 0 {
					// With a rate, latency counts from when the request was due.
					due := begin.Add(time.Duration(float64(n) / *rate * 1e9))
					if due.After(end) {
						break
					}
					time.Sleep(time.Until(due))
					start = due
				} else if start.After(end) {
					break
				}
				if err := send(i, bodies[n%int64(len(bodies))]); err != nil {
					errs++
					last = err.Error()
					continue
				}
				took = append(took, time.Since(start))
			}
			mu.Lock()
			all = append(all, took...)
			r.Errors += errs
			if last != "" {
				r.LastError = last
			}
			mu.Unlock()
		})
	}
	wg.Wait()
	r.Seconds = time.Since(begin).Seconds()
	r.Requests = int64(len(all))
	r.Spans = r.Requests * int64(*spans)
	r.Bytes = r.Requests * size
	sort.Slice(all, func(i, j int) bool { return all[i] < all[j] })
	at := func(q float64) float64 {
		if len(all) == 0 {
			return 0
		}
		return float64(all[min(int(q*float64(len(all))), len(all)-1)].Microseconds()) / 1000
	}
	r.P50, r.P90, r.P99, r.Max = at(0.5), at(0.9), at(0.99), at(1)
	check(json.NewEncoder(os.Stdout).Encode(r))
}

// call relays single gRPC calls for the conformance tests.
func call(args []string) {
	fs := flag.NewFlagSet("call", flag.ExitOnError)
	addr := fs.String("addr", "127.0.0.1:14317", "address of the collector")
	_ = fs.Parse(args)
	conn, err := grpc.NewClient(*addr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	check(err)
	in := bufio.NewScanner(os.Stdin)
	in.Buffer(nil, 1<<28)
	out := json.NewEncoder(os.Stdout)
	for in.Scan() {
		var c struct {
			Method   string
			Body     []byte
			Gzip     bool
			Metadata map[string]string
		}
		check(json.Unmarshal(in.Bytes(), &c))
		opts := []grpc.CallOption{grpc.ForceCodecV2(rawCodec{})}
		if c.Gzip {
			opts = append(opts, grpc.UseCompressor("gzip"))
		}
		var header, trailer metadata.MD
		opts = append(opts, grpc.Header(&header), grpc.Trailer(&trailer))
		ctx, cancel := context.WithTimeout(metadata.NewOutgoingContext(context.Background(), metadata.New(c.Metadata)), 5*time.Second)
		var body []byte
		err := conn.Invoke(ctx, c.Method, &c.Body, &body, opts...)
		cancel()
		st := status.Convert(err)
		check(out.Encode(map[string]any{
			"code": st.Code(), "message": st.Message(), "body": body, "header": header, "trailer": trailer,
		}))
	}
}

func main() {
	if len(os.Args) < 2 {
		check(fmt.Errorf("say load, sink, record, call or payload"))
	}
	switch os.Args[1] {
	case "load":
		load(os.Args[2:])
	case "call":
		call(os.Args[2:])
	case "sink":
		sink(os.Args[2:])
	case "record":
		record(os.Args[2:])
	case "payload":
		// The protobuf request with 100 spans, for making the JSON one.
		_, _ = os.Stdout.Write(payload(100, 1))
	default:
		check(fmt.Errorf("unknown command %q", os.Args[1]))
	}
}
