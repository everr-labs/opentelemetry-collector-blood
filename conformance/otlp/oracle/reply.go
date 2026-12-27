package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"math"
	"math/rand"
	"net/http/httptest"
	"strings"

	"google.golang.org/genproto/googleapis/rpc/errdetails"
	spb "google.golang.org/genproto/googleapis/rpc/status"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/anypb"
	"google.golang.org/protobuf/types/known/durationpb"

	"go.opentelemetry.io/collector/pdata/plog/plogotlp"
	"go.opentelemetry.io/collector/pdata/pmetric/pmetricotlp"
	"go.opentelemetry.io/collector/pdata/pprofile/pprofileotlp"
	"go.opentelemetry.io/collector/pdata/ptrace/ptraceotlp"
	bridge "go.opentelemetry.io/collector/receiver/otlpreceiver/zbridge"
)

type response interface {
	UnmarshalProto([]byte) error
	MarshalProto() ([]byte, error)
	UnmarshalJSON([]byte) error
	MarshalJSON() ([]byte, error)
}

func newResponse(sig int) response {
	switch sig {
	case 0:
		return ptraceotlp.NewExportResponse()
	case 1:
		return pmetricotlp.NewExportResponse()
	case 2:
		return plogotlp.NewExportResponse()
	}
	return pprofileotlp.NewExportResponse()
}

// reply is what a client sees of an HTTP response.
func reply(json bool, w *httptest.ResponseRecorder) []byte {
	b := binary.LittleEndian.AppendUint32(nil, uint32(w.Code))
	b = append(append(b, w.Header().Get("Content-Type")...), 0)
	b = append(append(b, w.Header().Get("Retry-After")...), 0)
	if w.Code == 500 && bytes.HasPrefix(w.Body.Bytes(), []byte(`{"code": 13, `)) {
		return append(b, w.Body.Bytes()...)
	}
	if json {
		return append(b, spaced(w.Body.Bytes(), ',')...)
	}
	return append(b, w.Body.Bytes()...)
}

// spaced puts exactly one space after each byte sep that is not in a string. protobuf-go puts one
// after JSON commas and between text fields, or not, by a coin that it tosses once per build. The
// Blood package always does.
func spaced(b []byte, sep byte) (out []byte) {
	quoted := false
	for i := 0; i < len(b); i++ {
		out = append(out, b[i])
		switch {
		case quoted && b[i] == '\\':
			i++
			out = append(out, b[i])
		case b[i] == '"':
			quoted = !quoted
		case !quoted && b[i] == sep:
			out = append(out, ' ')
			if i+1 < len(b) && b[i+1] == ' ' {
				i++
			}
		}
	}
	return out
}

// rejected stands for the errors of protobuf-go, whose texts differ from build to build and which the
// collector drops.
var rejected = errors.New("rejected")

func expectReply(c testCase) []result {
	switch c.kind {
	case kindResponse, kindResponseJSON:
		r := newResponse(c.sig)
		read := r.UnmarshalProto
		if c.kind == kindResponseJSON {
			read = r.UnmarshalJSON
		}
		if err := read(c.data); err != nil {
			return []result{outcome(opResponse, nil, err)}
		}
		return []result{outcome(opResponse, must(r.MarshalProto()), nil), outcome(opResponseJSON, must(r.MarshalJSON()), nil)}
	case kindStatusMsg:
		var out []result
		for i, op := range []byte{opStatusFromMsg, opStatusFromMsgJSON} {
			w := httptest.NewRecorder()
			bridge.ReplyMessage(w, i == 1, int(c.param), string(c.data))
			out = append(out, outcome(op, reply(i == 1, w), nil))
		}
		return out
	}
	s := &spb.Status{}
	if proto.Unmarshal(c.data, s) != nil {
		return []result{outcome(opStatus, nil, rejected)}
	}
	out := []result{outcome(opStatus, must(proto.Marshal(s)), nil)}
	js, err := bridge.JSON(s)
	if err != nil {
		err = rejected
	}
	out = append(out, outcome(opStatusJSON, spaced(js, ','), err))
	delay, ok := bridge.RetryDelay(s)
	b := []byte{0}
	if ok {
		b[0] = 1
	}
	out = append(out, outcome(opStatusRetry, append(b, u64(int(delay))...), nil))
	details := bridge.Details(s)
	for i, d := range details {
		details[i] = string(spaced([]byte(d), ' '))
	}
	out = append(out, outcome(opStatusDetails, []byte("["+strings.Join(details, " ")+"]"), nil))
	if s.Code != 0 {
		for i, op := range []byte{opStatusHTTP, opStatusHTTPJSON} {
			w := httptest.NewRecorder()
			bridge.ReplyStatus(w, i == 1, status.ErrorProto(s))
			out = append(out, outcome(op, reply(i == 1, w), nil))
		}
	}
	return out
}

// valid is a random string that is UTF-8.
func (g *gen) valid() string {
	for {
		s := g.text()
		if g.Intn(4) == 0 {
			s += string(rune(g.Intn(0x300)))
		}
		if v := []rune(s); string(v) == s {
			return s
		}
	}
}

func (g *gen) texts() (out map[string]string) {
	out = map[string]string{}
	for range g.Intn(4) {
		out[g.valid()] = g.valid()
	}
	return out
}

// packed is anypb.New with a fixed order for map entries, so that a seed always gives the same corpus.
func packed(m proto.Message) *anypb.Any {
	a := &anypb.Any{}
	if err := anypb.MarshalFrom(a, m, proto.MarshalOptions{Deterministic: true}); err != nil {
		panic(err)
	}
	return a
}

func (g *gen) detail(depth int) *anypb.Any {
	var m proto.Message
	switch g.Intn(16) {
	case 0, 1, 2:
		d := &durationpb.Duration{Seconds: int64(g.Intn(100)), Nanos: int32(g.Intn(1e9))}
		switch g.Intn(6) {
		case 0:
			d.Seconds, d.Nanos = g.Int63()-g.Int63(), g.Int31()-g.Int31()
		case 1:
			d.Seconds, d.Nanos = -d.Seconds, -d.Nanos
		case 2:
			d.Nanos = int32(g.Intn(1000)) * 1000000
		case 3:
			d.Nanos = 0
		case 4:
			d.Seconds, d.Nanos = 9223372036+int64(g.Intn(2)), int32(g.Intn(math.MaxInt32))
		}
		m = &errdetails.RetryInfo{RetryDelay: d}
		if g.Intn(8) == 0 {
			m = &errdetails.RetryInfo{}
		}
	case 3:
		m = &errdetails.ErrorInfo{Reason: g.valid(), Domain: g.valid(), Metadata: g.texts()}
	case 4:
		m = &errdetails.DebugInfo{StackEntries: []string{g.valid(), "", g.valid()}[:g.Intn(4)], Detail: g.valid()}
	case 5:
		v := &errdetails.QuotaFailure_Violation{Subject: g.valid(), Description: g.valid(), ApiService: g.valid(), QuotaMetric: g.valid(), QuotaId: g.valid(), QuotaDimensions: g.texts(), QuotaValue: g.Int63() - g.Int63()}
		if g.Intn(2) == 0 {
			v.FutureQuotaValue = proto.Int64(int64(g.Intn(3)))
		}
		m = &errdetails.QuotaFailure{Violations: []*errdetails.QuotaFailure_Violation{v, {}}[:g.Intn(3)]}
	case 6:
		m = &errdetails.PreconditionFailure{Violations: []*errdetails.PreconditionFailure_Violation{{Type: g.valid(), Subject: g.valid(), Description: g.valid()}, {}}}
	case 7:
		m = &errdetails.BadRequest{FieldViolations: []*errdetails.BadRequest_FieldViolation{
			{Field: g.valid(), Description: g.valid(), Reason: g.valid(), LocalizedMessage: &errdetails.LocalizedMessage{Locale: g.valid()}},
			{LocalizedMessage: &errdetails.LocalizedMessage{}},
		}}
	case 8:
		m = &errdetails.RequestInfo{RequestId: g.valid(), ServingData: g.valid()}
	case 9:
		m = &errdetails.ResourceInfo{ResourceType: g.valid(), ResourceName: g.valid(), Owner: g.valid(), Description: g.valid()}
	case 10:
		m = &errdetails.Help{Links: []*errdetails.Help_Link{{Description: g.valid(), Url: g.valid()}}}
	case 11:
		m = &errdetails.LocalizedMessage{Locale: g.valid(), Message: g.valid()}
	case 12, 13:
		if depth < 12 {
			m = g.status(depth + 1 + g.Intn(3))
			break
		}
		fallthrough
	case 14:
		// Types that are not linked in, missing types and values of the wrong type.
		urls := []string{"", "type.googleapis.com/unknown.Type", "nope", "google.rpc.RetryInfo", "x/google.rpc.ErrorInfo", "/google.rpc.Help", "type.googleapis.com/google.rpc.Status", g.valid()}
		v := make([]byte, g.Intn(6))
		g.Read(v)
		return &anypb.Any{TypeUrl: urls[g.Intn(len(urls))], Value: v}
	default:
		if g.Intn(30) > 0 {
			return &anypb.Any{}
		}
		m = &errdetails.DebugInfo{Detail: string(make([]byte, 65520+g.Intn(30)))}
	}
	return packed(m)
}

func (g *gen) status(depth int) *spb.Status {
	s := &spb.Status{Code: int32(g.Intn(18))}
	if g.Intn(10) == 0 {
		s.Code = int32(g.Uint32())
	}
	if g.Intn(4) > 0 {
		s.Message = g.valid()
	}
	n := g.Intn(4)
	if depth == 0 && g.Intn(20) == 0 {
		n = 40
	}
	for range n {
		s.Details = append(s.Details, g.detail(depth))
	}
	return s
}

// padded adds unknown fields and repeated ones around an encoded message.
func (g *gen) padded(p []byte) []byte {
	extra := []string{
		"\xa0\x06\x01", "\xa2\x06\x03abc", "\xa3\x06\xa4\x06", "\xa3\x06\x08\x01\xa3\x06\xa4\x06\xa4\x06", "\xa3\x06\x08\x01\xab\x06\xa4\x06\xac\x06",
		"\x08\x05", "\x12\x03new", "\x12\x00", "\x0a\x00", "\x10\x01", "\xa0\x86\x00\x07", "\x0b\x0c", "\xf8\xff\xff\xff\x0f\x01", "\xf8\xff\xff\xff\x1f\x01",
		"\x1a\x00", "\xa0\x06\xff\xff\xff\xff\xff\xff\xff\xff\xff\x01", "\xa0\x06\xff\xff\xff\xff\xff\xff\xff\xff\xff\x02", "\x08\xff\xff\xff\xff\xff\x01",
	}
	for range 1 + g.Intn(3) {
		e := extra[g.Intn(len(extra))]
		if g.Intn(3) == 0 {
			p = append([]byte(e), p...)
		} else {
			p = append(p, e...)
		}
	}
	return p
}

func (g *gen) responseCase(sig int) testCase {
	rejects := []int64{0, 1, 5, -1, math.MaxInt64, math.MinInt64}[g.Intn(6)]
	msg := g.text()
	if g.Intn(3) == 0 {
		msg = ""
	}
	r := newResponse(sig)
	switch r := r.(type) {
	case ptraceotlp.ExportResponse:
		r.PartialSuccess().SetRejectedSpans(rejects)
		r.PartialSuccess().SetErrorMessage(msg)
	case pmetricotlp.ExportResponse:
		r.PartialSuccess().SetRejectedDataPoints(rejects)
		r.PartialSuccess().SetErrorMessage(msg)
	case plogotlp.ExportResponse:
		r.PartialSuccess().SetRejectedLogRecords(rejects)
		r.PartialSuccess().SetErrorMessage(msg)
	case pprofileotlp.ExportResponse:
		r.PartialSuccess().SetRejectedProfiles(rejects)
		r.PartialSuccess().SetErrorMessage(msg)
	}
	if g.Intn(2) == 0 {
		js := must(r.MarshalJSON())
		if g.Intn(2) == 0 {
			js = mutateJSON(g.Rand, js)
		}
		return testCase{kindResponseJSON, sig, 0, js}
	}
	p := must(r.MarshalProto())
	switch g.Intn(4) {
	case 0:
		p = mutate(g.Rand, p, p)
	case 1:
		p = g.padded(p)
	case 2:
		p = wrap(g.padded(p[2:]), 1)
	}
	return testCase{kindResponse, sig, 0, p}
}

// replyCases emits responses, statuses and error texts.
func replyCases(r *rand.Rand, count int, emit func(testCase)) {
	for i := range count {
		g := newGen(r)
		switch i % 4 {
		case 0:
			emit(g.responseCase(r.Intn(4)))
		case 1, 2:
			p := must(proto.MarshalOptions{Deterministic: true}.Marshal(g.status(0)))
			switch r.Intn(5) {
			case 0:
				p = mutate(r, p, p)
			case 1:
				p = g.padded(p)
			case 2:
				d := g.detail(0)
				d.Value = g.padded(d.Value)
				p = append(p, wrap(g.padded(must(proto.Marshal(d))), 3)...)
			}
			emit(testCase{kindStatus, 0, 0, p})
		case 3:
			http := []uint32{400, 401, 403, 404, 405, 408, 413, 415, 429, 500, 502, 503, 504, 200}
			emit(testCase{kindStatusMsg, 0, http[r.Intn(len(http))], []byte(g.text())})
		}
	}
	for d := 1; d < 14; d++ {
		s := &spb.Status{Code: int32(codes.InvalidArgument), Message: "innermost"}
		for range d {
			s = &spb.Status{Code: int32(codes.InvalidArgument), Details: []*anypb.Any{packed(s)}}
		}
		emit(testCase{kindStatus, 0, 0, must(proto.Marshal(s))})
	}
}
