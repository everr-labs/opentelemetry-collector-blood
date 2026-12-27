package main

import (
	"bytes"
	"encoding/binary"

	dbg "go.opentelemetry.io/collector/exporter/debugexporter/zbridge"
	queue "go.opentelemetry.io/collector/exporter/exporterhelper/zbridge"
	"go.opentelemetry.io/collector/pdata/plog"
	"go.opentelemetry.io/collector/pdata/plog/plogotlp"
	"go.opentelemetry.io/collector/pdata/pmetric"
	"go.opentelemetry.io/collector/pdata/pmetric/pmetricotlp"
	"go.opentelemetry.io/collector/pdata/pprofile"
	"go.opentelemetry.io/collector/pdata/pprofile/pprofileotlp"
	"go.opentelemetry.io/collector/pdata/ptrace"
	"go.opentelemetry.io/collector/pdata/ptrace/ptraceotlp"
)

const (
	opScan              = 1
	opCanon             = 2
	opSize              = 3
	opSplitItems        = 4
	opQueueItems        = 5
	opQueueBytes        = 6
	opToJSON            = 7
	opNormal            = 8
	opDetailed          = 9
	opInvalidUTF8       = 10
	opSanitize          = 11
	opReject            = 12
	opFromJSON          = 20
	opResponse          = 30
	opResponseJSON      = 31
	opStatus            = 40
	opStatusJSON        = 41
	opStatusHTTP        = 42
	opStatusRetry       = 43
	opStatusFromMsg     = 44
	opStatusFromMsgJSON = 45
	opStatusHTTPJSON    = 46
	opStatusDetails     = 47
	opMerge             = 50
)

var opNames = map[byte]string{
	opScan: "scan", opCanon: "canonicalize", opSize: "bytes_size", opSplitItems: "split_items",
	opQueueItems: "split_queue items", opQueueBytes: "split_queue bytes", opToJSON: "to_json",
	opNormal: "debug_normal", opDetailed: "debug_detailed", opInvalidUTF8: "invalid_utf8",
	opSanitize: "sanitize_utf8", opReject: "reject_utf8", opFromJSON: "from_json", opResponse: "response proto",
	opResponseJSON: "response json", opStatus: "status proto", opStatusJSON: "status json",
	opStatusHTTP: "reply_status proto", opStatusHTTPJSON: "reply_status json", opStatusRetry: "retry_delay",
	opStatusFromMsg: "reply_message proto", opStatusFromMsgJSON: "reply_message json",
	opStatusDetails: "details_text", opMerge: "merge",
}

// request is what the four Export*ServiceRequest wrappers have in common.
type request interface {
	UnmarshalProto([]byte) error
	MarshalProto() ([]byte, error)
	UnmarshalJSON([]byte) error
	MarshalJSON() ([]byte, error)
	ValidateUTF8() bool
	SanitizeUTF8()
	RejectInvalidUTF8() int
}

func newRequest(sig int) request {
	switch sig {
	case 0:
		return ptraceotlp.NewExportRequest()
	case 1:
		return pmetricotlp.NewExportRequest()
	case 2:
		return plogotlp.NewExportRequest()
	}
	return pprofileotlp.NewExportRequest()
}

func parse(sig int, data []byte) request {
	r := newRequest(sig)
	if err := r.UnmarshalProto(data); err != nil {
		panic(err)
	}
	return r
}

func u64(v ...int) (b []byte) {
	for _, x := range v {
		b = binary.LittleEndian.AppendUint64(b, uint64(x))
	}
	return b
}

func block(b, p []byte) []byte {
	return append(binary.LittleEndian.AppendUint32(b, uint32(len(p))), p...)
}

func outcome(op byte, data []byte, err error) result {
	if err != nil {
		return result{op, 1, []byte(err.Error())}
	}
	return result{op, 0, data}
}

func counts(r request) (items, metrics, resources int) {
	switch r := r.(type) {
	case ptraceotlp.ExportRequest:
		return r.Traces().SpanCount(), 0, r.Traces().ResourceSpans().Len()
	case pmetricotlp.ExportRequest:
		return r.Metrics().DataPointCount(), r.Metrics().MetricCount(), r.Metrics().ResourceMetrics().Len()
	case plogotlp.ExportRequest:
		return r.Logs().LogRecordCount(), 0, r.Logs().ResourceLogs().Len()
	case pprofileotlp.ExportRequest:
		return r.Profiles().SampleCount(), r.Profiles().ProfileCount(), r.Profiles().ResourceProfiles().Len()
	}
	panic("type")
}

func expect(c testCase) []result {
	switch c.kind {
	case kindProto:
		return expectProto(c)
	case kindJSON:
		r := newRequest(c.sig)
		if err := r.UnmarshalJSON(c.data); err != nil {
			return []result{outcome(opFromJSON, nil, err)}
		}
		b, err := r.MarshalProto()
		return []result{outcome(opFromJSON, b, err)}
	case kindMerge:
		return expectMerge(c)
	}
	return expectReply(c)
}

func expectProto(c testCase) []result {
	r := newRequest(c.sig)
	if err := r.UnmarshalProto(c.data); err != nil {
		return []result{outcome(opScan, nil, err), outcome(opCanon, nil, err)}
	}
	items, metrics, resources := counts(r)
	size := protoSize(r)
	normal, detailed := debugText(r, false), debugText(r, true)
	// Marshaling comes last because it turns the strings of profiles into references in place.
	js, jsErr := r.MarshalJSON()
	canon, err := r.MarshalProto()
	if err != nil {
		panic(err)
	}
	same := byte(0)
	if bytes.Equal(canon, c.data) {
		same = 1
	}
	out := []result{
		{opScan, 0, append(u64(items, metrics, resources), same)},
		{opCanon, 0, canon},
		{opSize, 0, u64(size)},
		outcome(opToJSON, js, jsErr),
		{opNormal, 0, normal},
		{opDetailed, 0, detailed},
	}
	if c.param > 0 {
		if c.sig != 3 {
			out = append(out, result{opSplitItems, 0, splitItems(c.sig, c.data, int(c.param))})
		}
		out = append(out, result{opQueueItems, 0, splitQueue(c.sig, c.data, false, int(c.param))},
			result{opQueueBytes, 0, splitQueue(c.sig, c.data, true, bytesMax(c))})
	}
	r = parse(c.sig, c.data)
	valid := byte(1)
	if r.ValidateUTF8() {
		valid = 0
	}
	r.SanitizeUTF8()
	out = append(out, result{opInvalidUTF8, 0, []byte{valid}}, result{opSanitize, 0, must(r.MarshalProto())})
	r = parse(c.sig, c.data)
	n := r.RejectInvalidUTF8()
	return append(out, result{opReject, 0, append(u64(n), must(r.MarshalProto())...)})
}

// bytesMax derives the byte limit of a case from its parameter, spread over the payload's size.
func bytesMax(c testCase) int { return 20 + int(c.param)*131%(len(c.data)+50) }

func protoSize(r request) int {
	switch r := r.(type) {
	case ptraceotlp.ExportRequest:
		return (&ptrace.ProtoMarshaler{}).TracesSize(r.Traces())
	case pmetricotlp.ExportRequest:
		return (&pmetric.ProtoMarshaler{}).MetricsSize(r.Metrics())
	case plogotlp.ExportRequest:
		return (&plog.ProtoMarshaler{}).LogsSize(r.Logs())
	case pprofileotlp.ExportRequest:
		return (&pprofile.ProtoMarshaler{}).ProfilesSize(r.Profiles())
	}
	panic("type")
}

func debugText(r request, detailed bool) []byte {
	switch r := r.(type) {
	case ptraceotlp.ExportRequest:
		return must(dbg.Traces(detailed).MarshalTraces(r.Traces()))
	case pmetricotlp.ExportRequest:
		return must(dbg.Metrics(detailed).MarshalMetrics(r.Metrics()))
	case plogotlp.ExportRequest:
		return must(dbg.Logs(detailed).MarshalLogs(r.Logs()))
	case pprofileotlp.ExportRequest:
		return must(dbg.Profiles(detailed).MarshalProfiles(r.Profiles()))
	}
	panic("type")
}

func splitItems(sig int, data []byte, size int) []byte {
	var head, rest request
	switch sig {
	case 0:
		src := parse(0, data).(ptraceotlp.ExportRequest).Traces()
		h := splitTraces(size, src, src.SpanCount())
		if h == src {
			src = ptrace.NewTraces()
		}
		head, rest = ptraceotlp.NewExportRequestFromTraces(h), ptraceotlp.NewExportRequestFromTraces(src)
	case 1:
		src := parse(1, data).(pmetricotlp.ExportRequest).Metrics()
		h := splitMetrics(size, src, src.DataPointCount())
		if h == src {
			src = pmetric.NewMetrics()
		}
		head, rest = pmetricotlp.NewExportRequestFromMetrics(h), pmetricotlp.NewExportRequestFromMetrics(src)
	case 2:
		src := parse(2, data).(plogotlp.ExportRequest).Logs()
		h := splitLogs(size, src, src.LogRecordCount())
		if h == src {
			src = plog.NewLogs()
		}
		head, rest = plogotlp.NewExportRequestFromLogs(h), plogotlp.NewExportRequestFromLogs(src)
	}
	a, _, _ := counts(head)
	b, _, _ := counts(rest)
	return append(block(u64(a, b), must(head.MarshalProto())), must(rest.MarshalProto())...)
}

func splitQueue(sig int, data []byte, byBytes bool, limit int) (out []byte) {
	var parts []queue.Part
	var err error
	switch sig {
	case 0:
		parts, err = queue.Traces(parse(0, data).(ptraceotlp.ExportRequest).Traces(), byBytes, limit)
	case 1:
		parts, err = queue.Metrics(parse(1, data).(pmetricotlp.ExportRequest).Metrics(), byBytes, limit)
	case 2:
		parts, err = queue.Logs(parse(2, data).(plogotlp.ExportRequest).Logs(), byBytes, limit)
	case 3:
		parts, err = queue.Profiles(data, nil, byBytes, limit)
	}
	for _, p := range parts {
		out = block(append(out, u64(p.Items)...), p.Data)
	}
	if err != nil {
		out = append(out, err.Error()...)
	}
	return out
}

func expectMerge(c testCase) []result {
	n := binary.LittleEndian.Uint32(c.data)
	a, b := c.data[4:4+n], c.data[4+n:]
	dst, src := newRequest(c.sig), newRequest(c.sig)
	err := dst.UnmarshalProto(a)
	if err == nil {
		err = src.UnmarshalProto(b)
	}
	if err != nil {
		return []result{outcome(opMerge, nil, err)}
	}
	switch d := dst.(type) {
	case ptraceotlp.ExportRequest:
		src.(ptraceotlp.ExportRequest).Traces().ResourceSpans().MoveAndAppendTo(d.Traces().ResourceSpans())
	case pmetricotlp.ExportRequest:
		src.(pmetricotlp.ExportRequest).Metrics().ResourceMetrics().MoveAndAppendTo(d.Metrics().ResourceMetrics())
	case plogotlp.ExportRequest:
		src.(plogotlp.ExportRequest).Logs().ResourceLogs().MoveAndAppendTo(d.Logs().ResourceLogs())
	case pprofileotlp.ExportRequest:
		if err := src.(pprofileotlp.ExportRequest).Profiles().MergeTo(d.Profiles()); err != nil {
			return []result{outcome(opMerge, nil, err)}
		}
	}
	out, err := dst.MarshalProto()
	return []result{outcome(opMerge, out, err)}
}
