package main

import (
	"fmt"
	"os"
	"slices"
	"testing"
	"time"

	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/ptrace"
	"go.opentelemetry.io/collector/pdata/ptrace/ptraceotlp"
	"google.golang.org/protobuf/encoding/protowire"
)

// benchRequest is a batch of 512 HTTP server spans as an instrumented service sends them.
func benchRequest() []byte {
	td := ptrace.NewTraces()
	rs := td.ResourceSpans().AppendEmpty()
	for k, v := range map[string]string{"service.name": "checkout", "service.version": "1.42.0", "host.name": "ip-10-0-3-17", "telemetry.sdk.language": "go"} {
		rs.Resource().Attributes().PutStr(k, v)
	}
	ss := rs.ScopeSpans().AppendEmpty()
	ss.Scope().SetName("net/http")
	base := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for i := range 512 {
		s := ss.Spans().AppendEmpty()
		s.SetTraceID(pcommon.TraceID{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, byte(i >> 8), byte(i)})
		s.SetSpanID(pcommon.SpanID{1, 2, 3, 4, 5, 6, byte(i >> 8), byte(i)})
		s.SetParentSpanID(pcommon.SpanID{8, 7, 6, 5, 4, 3, 2, 1})
		s.SetName(fmt.Sprintf("GET /api/v1/orders/{id}/%d", i%16))
		s.SetKind(ptrace.SpanKindServer)
		s.SetStartTimestamp(pcommon.NewTimestampFromTime(base.Add(time.Duration(i) * time.Millisecond)))
		s.SetEndTimestamp(pcommon.NewTimestampFromTime(base.Add(time.Duration(i+20) * time.Millisecond)))
		a := s.Attributes()
		a.PutStr("http.request.method", "GET")
		a.PutStr("url.path", fmt.Sprintf("/api/v1/orders/%d", i*7919))
		a.PutStr("server.address", "checkout.example.com")
		a.PutInt("server.port", 8443)
		a.PutInt("http.response.status_code", 200)
		a.PutDouble("app.score", float64(i)*0.25)
		a.PutBool("app.cached", i%3 == 0)
		a.PutStr("user_agent.original", "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36")
		if i%4 == 0 {
			e := s.Events().AppendEmpty()
			e.SetName("exception")
			e.SetTimestamp(s.StartTimestamp())
			e.Attributes().PutStr("exception.type", "io.TimeoutError")
			e.Attributes().PutStr("exception.message", "deadline exceeded while reading the response body")
		}
		if i%10 == 0 {
			s.Status().SetCode(ptrace.StatusCodeError)
			s.Status().SetMessage("timeout")
		}
	}
	return must(ptraceotlp.NewExportRequestFromTraces(td).MarshalProto())
}

// ascending rewrites a message with its fields in number order, as most OTLP senders write them.
func ascending(msg int, p []byte) (out []byte) {
	type item struct {
		num int
		raw []byte
	}
	var items []item
	for len(p) > 0 {
		num, typ, n := protowire.ConsumeTag(p)
		m := protowire.ConsumeFieldValue(num, typ, p[n:])
		raw := p[:n+m]
		for _, f := range schema[msg] {
			if f.num == int(num) && f.kind == kMSG {
				v, _ := protowire.ConsumeBytes(p[n:])
				raw = protowire.AppendBytes(protowire.AppendTag(nil, num, typ), ascending(f.child, v))
			}
		}
		items = append(items, item{int(num), raw})
		p = p[n+m:]
	}
	slices.SortStableFunc(items, func(a, b item) int { return a.num - b.num })
	for _, i := range items {
		out = append(out, i.raw...)
	}
	return out
}

func measure(name string, size int, f func()) {
	r := testing.Benchmark(func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			f()
		}
	})
	fmt.Printf("go     %-34s %8.1f us  %7.0f MB/s  %6d allocs\n", name, float64(r.NsPerOp())/1000, float64(size)*1000/float64(r.NsPerOp()), r.AllocsPerOp())
}

// bench times pdata on the two payloads and leaves them in dir for the Blood binary.
func bench(dir string) {
	sorted := benchRequest()
	for _, c := range []struct {
		name string
		data []byte
	}{{"pdata", sorted}, {"sdk", ascending(mExportTraceServiceRequest, sorted)}} {
		if err := os.WriteFile(dir+"/bench-"+c.name, c.data, 0o644); err != nil {
			panic(err)
		}
		fmt.Printf("%s order: %d bytes\n", c.name, len(c.data))
		measure("unmarshal + marshal", len(c.data), func() { must(parse(0, c.data).MarshalProto()) })
		measure("unmarshal", len(c.data), func() { parse(0, c.data) })
		measure("unmarshal + size", len(c.data), func() { protoSize(parse(0, c.data)) })
		measure("unmarshal + marshal json", len(c.data), func() { must(parse(0, c.data).MarshalJSON()) })
		js := must(parse(0, c.data).MarshalJSON())
		measure("unmarshal json + marshal", len(c.data), func() {
			r := newRequest(0)
			if err := r.UnmarshalJSON(js); err != nil {
				panic(err)
			}
			must(r.MarshalProto())
		})
		measure("unmarshal + split at 100", len(c.data), func() { splitItems(0, c.data, 100) })
		measure("unmarshal + debug detailed", len(c.data), func() { debugText(parse(0, c.data), true) })
	}
}
