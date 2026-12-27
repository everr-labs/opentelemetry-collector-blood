package main

import (
	"bufio"
	"context"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"go.opentelemetry.io/collector/component/componenttest"
	"go.opentelemetry.io/collector/config/configgrpc"
	"go.opentelemetry.io/collector/config/confighttp"
	"go.opentelemetry.io/collector/config/confignet"
	"go.opentelemetry.io/collector/config/configopaque"
	"go.opentelemetry.io/collector/config/configoptional"
	"go.opentelemetry.io/collector/config/configtls"
	spb "google.golang.org/genproto/googleapis/rpc/status"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/anypb"
)

// opts are the peer's key=value arguments; the reference server reads the same ones.
type opts []string

func (o opts) get(k string) string {
	v := ""
	for _, x := range o {
		if a, b, ok := strings.Cut(x, "="); ok && a == k {
			v = b
		}
	}
	return v
}

func (o opts) all(k string) (out []string) {
	for _, x := range o {
		if a, b, ok := strings.Cut(x, "="); ok && a == k {
			out = append(out, b)
		}
	}
	return
}

func (o opts) num(k string, unset int64) int64 {
	if v := o.get(k); v != "" {
		n, _ := strconv.ParseInt(v, 10, 64)
		return n
	}
	return unset
}

func (o opts) ms(k string, unset time.Duration) time.Duration {
	if v := o.get(k); v != "" {
		return time.Duration(o.num(k, 0)) * time.Millisecond
	}
	return unset
}

// target is a running server under test.
type target struct {
	name string
	addr string
	kind string
	stop func(ms int) string
}

func startBlood(kind string, o opts) (*target, error) {
	cmd := exec.Command(peerBin, append([]string{"serve-" + kind}, o...)...)
	in, _ := cmd.StdinPipe()
	out, _ := cmd.StdoutPipe()
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	r := bufio.NewReader(out)
	line, err := r.ReadString('\n')
	line = strings.TrimSpace(line)
	if err != nil || !strings.HasPrefix(line, "ADDR ") {
		cmd.Process.Kill()
		cmd.Wait()
		return nil, fmt.Errorf("%s", strings.TrimPrefix(line, "ERROR "))
	}
	return &target{name: "blood", addr: line[5:], kind: kind, stop: func(ms int) string {
		fmt.Fprintf(in, "stop %d\n", ms)
		rest, _ := io.ReadAll(r)
		if err := cmd.Wait(); err != nil {
			return "peer died: " + err.Error() + " " + string(rest)
		}
		return strings.TrimSpace(string(rest))
	}}, nil
}

func tlsConfig(o opts) configtls.Config {
	return configtls.Config{
		CAFile: o.get("ca_file"), CertFile: o.get("cert_file"), KeyFile: o.get("key_file"),
		MinVersion: o.get("min_version"), MaxVersion: o.get("max_version"),
		CipherSuites: o.all("cipher"), CurvePreferences: o.all("curve"), ReloadInterval: o.ms("reload_interval", 0),
	}
}

func serverTLS(o opts) configoptional.Optional[configtls.ServerConfig] {
	if o.get("cert_file") == "" {
		return configoptional.None[configtls.ServerConfig]()
	}
	return configoptional.Some(configtls.ServerConfig{
		Config: tlsConfig(o), ClientCAFile: o.get("client_ca_file"), ReloadClientCAFile: o.get("client_ca_reload") == "true",
	})
}

func netAddr(o opts) confignet.AddrConfig {
	t := o.get("transport")
	if t == "" {
		t = "tcp"
	}
	return confignet.AddrConfig{Endpoint: o.get("endpoint"), Transport: confignet.TransportType(t)}
}

type raw struct{}

func (raw) Name() string { return "proto" }
func (raw) Marshal(v any) ([]byte, error) {
	return *(v.(*[]byte)), nil
}
func (raw) Unmarshal(b []byte, v any) error {
	*(v.(*[]byte)) = append([]byte{}, b...)
	return nil
}

func seeLine(method, path, query, host, tls string, n int, deadline bool, h map[string][]string) []byte {
	var lines []string
	for k, vs := range h {
		for _, v := range vs {
			lines = append(lines, strings.ToLower(k)+"="+hex.EncodeToString([]byte(v)))
		}
	}
	sort.Strings(lines)
	// Blood strings are UTF-8: any other byte of these three reaches a handler as U+FFFD.
	text := func(s string) string { return string([]rune(s)) }
	s := fmt.Sprintf("%s %s q=%s host=%s %s n=%d deadline=%v\n", method, text(path), text(query), text(host), tls, n, deadline)
	for _, l := range lines {
		s += l + "\n"
	}
	return []byte(s)
}

func wait(ctx context.Context, cancelled *atomic.Int64, verb string, parts []string) {
	ms := 30000
	if len(parts) > 1 {
		ms, _ = strconv.Atoi(parts[1])
	}
	if verb == "wait" {
		select {
		case <-ctx.Done():
			cancelled.Add(1)
		case <-time.After(time.Duration(ms) * time.Millisecond):
		}
		return
	}
	time.Sleep(time.Duration(ms) * time.Millisecond)
}

func echo(srv any, ctx context.Context, dec func(any) error, _ grpc.UnaryServerInterceptor) (any, error) {
	var in []byte
	if err := dec(&in); err != nil {
		return nil, err
	}
	cancelled := srv.(*atomic.Int64)
	md, _ := metadata.FromIncomingContext(ctx)
	what := ""
	if v := md["x-do"]; len(v) > 0 {
		what = v[0]
	}
	parts := strings.Split(what, " ")
	out := in
	switch parts[0] {
	case "fail":
		c, _ := strconv.Atoi(parts[1])
		return nil, status.Error(codes.Code(c), what[7:])
	case "details":
		return nil, status.ErrorProto(&spb.Status{Code: 9, Message: "with details", Details: []*anypb.Any{{TypeUrl: "t/x", Value: []byte("v")}}})
	case "mdfail":
		grpc.SetHeader(ctx, metadata.Pairs("x-h", "1"))
		grpc.SetTrailer(ctx, metadata.Pairs("x-t", "3"))
		return nil, status.Error(codes.NotFound, "with metadata")
	case "size":
		n, _ := strconv.Atoi(parts[1])
		out = []byte(strings.Repeat("z", n))
	case "md":
		grpc.SetHeader(ctx, metadata.Pairs("x-h", "1", "x-h", "2", "x-raw-bin", "\x00\x01\xfe\xff"))
		grpc.SetTrailer(ctx, metadata.Pairs("x-t", "3", "y-bin", "\x09\x08\x07"))
	case "see":
		p, _ := peer.FromContext(ctx)
		t := "plain"
		if ti, ok := p.AuthInfo.(credentials.TLSInfo); ok {
			t = tlsText(ti.State.Version, ti.State.PeerCertificates, ti.State.ServerName)
		}
		m, _ := grpc.Method(ctx)
		_, dl := ctx.Deadline()
		out = seeLine("POST", m, "", md[":authority"][0], t, len(in), dl, md)
	case "cancelled":
		out = []byte(strconv.FormatInt(cancelled.Load(), 10))
	case "sleep", "wait":
		wait(ctx, cancelled, parts[0], parts)
	}
	return &out, nil
}

var echoDesc = grpc.ServiceDesc{
	ServiceName: "test.Echo", HandlerType: (*any)(nil),
	Methods: []grpc.MethodDesc{{MethodName: "Unary", Handler: echo}, {MethodName: "Other", Handler: echo}},
}

func webEcho(faults bool) http.HandlerFunc {
	cancelled := new(atomic.Int64)
	return func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			if faults {
				http.Error(w, "fault: "+err.Error(), 400)
			} else {
				http.Error(w, err.Error(), 400)
			}
			return
		}
		what := r.Header.Get("x-do")
		parts := strings.Split(what, " ")
		if t := r.Header.Get("Content-Type"); t != "" {
			w.Header().Set("Content-Type", t)
		} else {
			w.Header().Set("Content-Type", "application/octet-stream")
		}
		out := body
		switch parts[0] {
		case "fail":
			c, _ := strconv.Atoi(parts[1])
			http.Error(w, what[9:], c)
			return
		case "size":
			n, _ := strconv.Atoi(parts[1])
			out = []byte(strings.Repeat("z", n))
		case "see":
			t := "plain"
			if r.TLS != nil {
				t = tlsText(r.TLS.Version, r.TLS.PeerCertificates, r.TLS.ServerName)
			}
			out = seeLine(r.Method, r.URL.Path, r.URL.RawQuery, r.Host, t, len(body), false, r.Header)
		case "cancelled":
			out = []byte(strconv.FormatInt(cancelled.Load(), 10))
		case "sleep", "wait":
			wait(r.Context(), cancelled, parts[0], parts)
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(out)))
		w.Write(out)
	}
}

func startGo(kind string, o opts) (*target, error) {
	ctx := context.Background()
	tel := componenttest.NewNopTelemetrySettings()
	if kind == "grpc" {
		sc := configgrpc.NewDefaultServerConfig()
		sc.NetAddr = netAddr(o)
		sc.TLS = serverTLS(o)
		sc.MaxRecvMsgSizeMiB = int(o.num("max_recv_mib", 0))
		sc.MaxConcurrentStreams = uint32(o.num("max_streams", 0))
		sc.IncludeMetadata = true
		sc.Keepalive = configoptional.Some(configgrpc.KeepaliveServerConfig{
			ServerParameters: configoptional.Some(configgrpc.KeepaliveServerParameters{
				MaxConnectionIdle: o.ms("max_idle", 0), MaxConnectionAge: o.ms("max_age", 0), MaxConnectionAgeGrace: o.ms("max_age_grace", 0),
				Time: o.ms("ka_time", 0), Timeout: o.ms("ka_timeout", 0),
			}),
			EnforcementPolicy: configoptional.Some(configgrpc.KeepaliveEnforcementPolicy{
				MinTime: o.ms("min_time", 0), PermitWithoutStream: o.get("permit") == "true",
			}),
		})
		s, err := sc.ToServer(ctx, nil, tel, configgrpc.WithGrpcServerOption(grpc.ForceServerCodec(raw{})))
		if err != nil {
			return nil, err
		}
		s.RegisterService(&echoDesc, new(atomic.Int64))
		l, err := sc.NetAddr.Listen(ctx)
		if err != nil {
			return nil, err
		}
		go s.Serve(l)
		return &target{name: "go", addr: l.Addr().String(), kind: kind, stop: func(ms int) string {
			done := make(chan struct{})
			go func() { s.GracefulStop(); close(done) }()
			select {
			case <-done:
				return "STOPPED true"
			case <-time.After(time.Duration(ms) * time.Millisecond):
				s.Stop()
				<-done
				return "STOPPED false"
			}
		}}, nil
	}
	sc := confighttp.NewDefaultServerConfig()
	sc.NetAddr = netAddr(o)
	sc.TLS = serverTLS(o)
	sc.MaxRequestBodySize = o.num("max_body", 0)
	sc.IncludeMetadata = true
	if c := o.all("coding"); len(c) > 0 {
		sc.CompressionAlgorithms = c
	}
	for _, h := range o.all("response_header") {
		k, v, _ := strings.Cut(h, ":")
		sc.ResponseHeaders.Set(k, configopaque.String(v))
	}
	if g := o.all("origin"); len(g) > 0 {
		sc.CORS = configoptional.Some(confighttp.CORSConfig{
			AllowedOrigins: g, AllowedHeaders: o.all("allow_header"), ExposedHeaders: o.all("expose_header"), MaxAge: int(o.num("cors_max_age", 0)),
		})
	}
	sc.ReadTimeout = o.ms("read_timeout", 0)
	sc.ReadHeaderTimeout = o.ms("read_header_timeout", time.Minute)
	sc.WriteTimeout = o.ms("write_timeout", 30*time.Second)
	sc.Keepalive = configoptional.Some(confighttp.KeepaliveServerConfig{IdleTimeout: o.ms("idle_timeout", time.Minute)})
	var to []confighttp.ToServerOption
	if o.get("faults") == "true" {
		to = append(to, confighttp.WithErrorHandler(func(w http.ResponseWriter, _ *http.Request, msg string, code int) {
			http.Error(w, "fault: "+msg, code)
		}))
	}
	s, err := sc.ToServer(ctx, nil, tel, webEcho(o.get("faults") == "true"), to...)
	if err != nil {
		return nil, err
	}
	l, err := sc.ToListener(ctx)
	if err != nil {
		return nil, err
	}
	go s.Serve(l)
	return &target{name: "go", addr: l.Addr().String(), kind: kind, stop: func(ms int) string {
		c, cancel := context.WithTimeout(ctx, time.Duration(ms)*time.Millisecond)
		defer cancel()
		if s.Shutdown(c) != nil {
			s.Close()
			return "STOPPED false"
		}
		return "STOPPED true"
	}}, nil
}
