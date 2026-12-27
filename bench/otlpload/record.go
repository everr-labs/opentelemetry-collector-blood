package main

import (
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"flag"
	"io"
	"net"
	"net/http"
	"os"
	"sync"
	"time"

	spb "google.golang.org/genproto/googleapis/rpc/status"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/peer"
	"google.golang.org/grpc/stats"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/anypb"
)

// answer is what the recorder says to one request; the last one is used for all that follow.
type answer struct {
	// gRPC: status code, message and a serialized google.rpc.RetryInfo.
	Code    int32
	Message string
	Details []byte
	// HTTP status, by default 200, and headers.
	Status  int
	Headers map[string]string
	Body    []byte
	Delay   string
	// Hang up without an answer.
	Drop bool
}

type rpcTag struct{}

// compressionTap finds the compression of a call, which grpc-go keeps out of the metadata.
type compressionTap struct{}

func (compressionTap) TagRPC(ctx context.Context, _ *stats.RPCTagInfo) context.Context {
	return context.WithValue(ctx, rpcTag{}, new(string))
}
func (compressionTap) HandleRPC(ctx context.Context, s stats.RPCStats) {
	if in, ok := s.(*stats.InHeader); ok {
		*ctx.Value(rpcTag{}).(*string) = in.Compression
	}
}
func (compressionTap) TagConn(ctx context.Context, _ *stats.ConnTagInfo) context.Context { return ctx }
func (compressionTap) HandleConn(context.Context, stats.ConnStats)                       {}

func inflate(encoding string, b []byte) []byte {
	var r io.Reader
	var err error
	switch encoding {
	case "gzip":
		r, err = gzip.NewReader(bytes.NewReader(b))
	case "zlib", "deflate":
		r, err = zlib.NewReader(bytes.NewReader(b))
	default:
		return b
	}
	if err != nil {
		return []byte("bad " + encoding + ": " + err.Error())
	}
	out, err := io.ReadAll(r)
	if err != nil {
		return []byte("bad " + encoding + ": " + err.Error())
	}
	return out
}

// record writes one JSON line for every request it gets and answers from a script.
func record(args []string) {
	fs := flag.NewFlagSet("record", flag.ExitOnError)
	grpcAddr := fs.String("grpc", "", "gRPC address")
	httpAddr := fs.String("http", "", "HTTP address")
	script := fs.String("answers", "[{}]", "JSON list of answers")
	cert := fs.String("cert", "", "certificate for TLS")
	key := fs.String("key", "", "its key")
	ca := fs.String("ca", "", "CA that clients need a certificate from")
	_ = fs.Parse(args)
	var answers []answer
	check(json.Unmarshal([]byte(*script), &answers))
	var mu sync.Mutex
	n := 0
	out := json.NewEncoder(os.Stdout)
	next := func(line map[string]any) answer {
		mu.Lock()
		defer mu.Unlock()
		check(out.Encode(line))
		a := answers[min(n, len(answers)-1)]
		n++
		return a
	}
	wait := func(a answer) {
		if d, err := time.ParseDuration(a.Delay); err == nil {
			time.Sleep(d)
		}
	}
	var conf *tls.Config
	if *cert != "" {
		pair, err := tls.LoadX509KeyPair(*cert, *key)
		check(err)
		conf = &tls.Config{Certificates: []tls.Certificate{pair}}
		if *ca != "" {
			pem, err := os.ReadFile(*ca)
			check(err)
			conf.ClientCAs = x509.NewCertPool()
			conf.ClientCAs.AppendCertsFromPEM(pem)
			conf.ClientAuth = tls.RequireAndVerifyClientCert
		}
	}
	about := func(s *tls.ConnectionState) any {
		if s == nil {
			return nil
		}
		who := ""
		if len(s.PeerCertificates) > 0 {
			who = s.PeerCertificates[0].Subject.String()
		}
		return []string{tls.VersionName(s.Version), s.ServerName, s.NegotiatedProtocol, who}
	}
	if *grpcAddr != "" {
		l, err := net.Listen("tcp", *grpcAddr)
		check(err)
		opts := []grpc.ServerOption{grpc.ForceServerCodecV2(rawCodec{}), grpc.MaxRecvMsgSize(1 << 28), grpc.StatsHandler(compressionTap{}),
			grpc.UnknownServiceHandler(func(_ any, s grpc.ServerStream) error {
				var in []byte
				if err := s.RecvMsg(&in); err != nil {
					return err
				}
				md, _ := metadata.FromIncomingContext(s.Context())
				method, _ := grpc.MethodFromServerStream(s)
				_, timed := s.Context().Deadline()
				line := map[string]any{"grpc": method, "headers": md, "compression": *s.Context().Value(rpcTag{}).(*string), "timed": timed, "body": in}
				if p, ok := peer.FromContext(s.Context()); ok {
					if t, ok := p.AuthInfo.(credentials.TLSInfo); ok {
						line["tls"] = about(&t.State)
					}
				}
				a := next(line)
				wait(a)
				if a.Code != 0 {
					return makeStatus(a)
				}
				return s.SendMsg(&a.Body)
			})}
		if conf != nil {
			opts = append(opts, grpc.Creds(credentials.NewTLS(conf)))
		}
		go func() { check(grpc.NewServer(opts...).Serve(l)) }()
	}
	if *httpAddr != "" {
		l, err := net.Listen("tcp", *httpAddr)
		check(err)
		srv := &http.Server{TLSConfig: conf, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			b, err := io.ReadAll(r.Body)
			line := map[string]any{"http": r.Method + " " + r.RequestURI, "host": r.Host, "proto": r.Proto, "headers": r.Header, "chunked": r.ContentLength < 0,
				"body": inflate(r.Header.Get("Content-Encoding"), b), "tls": about(r.TLS)}
			if err != nil {
				line["error"] = err.Error()
			}
			a := next(line)
			wait(a)
			if a.Drop {
				c, _, err := http.NewResponseController(w).Hijack()
				check(err)
				_ = c.Close()
				return
			}
			for k, v := range a.Headers {
				w.Header().Set(k, v)
			}
			if a.Status != 0 {
				w.WriteHeader(a.Status)
			}
			_, _ = w.Write(a.Body)
		})}
		go func() {
			if conf != nil {
				check(srv.ServeTLS(l, "", ""))
			} else {
				check(srv.Serve(l))
			}
		}()
	}
	os.Stderr.WriteString("ready\n")
	select {}
}

func makeStatus(a answer) error {
	s := &spb.Status{Code: a.Code, Message: a.Message}
	if len(a.Details) > 0 {
		s.Details = []*anypb.Any{{TypeUrl: "type.googleapis.com/google.rpc.RetryInfo", Value: a.Details}}
	}
	return status.ErrorProto(s)
}
