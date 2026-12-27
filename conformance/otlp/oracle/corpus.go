package main

import (
	"encoding/binary"
	"math/rand"

	"go.opentelemetry.io/collector/pdata/plog/plogotlp"
	"go.opentelemetry.io/collector/pdata/pmetric/pmetricotlp"
	"go.opentelemetry.io/collector/pdata/pprofile/pprofileotlp"
	"go.opentelemetry.io/collector/pdata/ptrace/ptraceotlp"
	"go.opentelemetry.io/collector/pdata/testdata"
	bridge "go.opentelemetry.io/collector/pdata/zbridge"
)

// upstream returns pdata's own test payloads for a signal.
func upstream(sig int) (out [][]byte) {
	add := func(r request) { out = append(out, must(r.MarshalProto())) }
	switch sig {
	case 0:
		for _, n := range []int{0, 1, 2, 7} {
			add(ptraceotlp.NewExportRequestFromTraces(testdata.GenerateTraces(n)))
		}
	case 1:
		for _, n := range []int{0, 1, 2, 7, 14} {
			add(pmetricotlp.NewExportRequestFromMetrics(testdata.GenerateMetrics(n)))
		}
		add(pmetricotlp.NewExportRequestFromMetrics(testdata.GenerateMetricsAllTypes()))
		add(pmetricotlp.NewExportRequestFromMetrics(testdata.GenerateMetricsAllTypesEmpty()))
		add(pmetricotlp.NewExportRequestFromMetrics(testdata.GenerateMetricsMetricTypeInvalid()))
	case 2:
		for _, n := range []int{0, 1, 2, 7} {
			add(plogotlp.NewExportRequestFromLogs(testdata.GenerateLogs(n)))
		}
	case 3:
		for _, n := range []int{0, 1, 2, 7} {
			add(pprofileotlp.NewExportRequestFromProfiles(testdata.GenerateProfiles(n)))
		}
	}
	return append(out, bridge.Full(sig), nil)
}

// corpus emits count random cases. With edge set it first emits the fixed cases: pdata's test
// payloads, every truncation of them, and nesting around the recursion limit.
func corpus(r *rand.Rand, count int, edge bool, emit func(testCase)) {
	if edge {
		for sig := 0; sig < 4; sig++ {
			for _, p := range upstream(sig) {
				for _, max := range []uint32{0, 1, 2, 3, 5, 100} {
					emit(testCase{kindProto, sig, max, p})
				}
			}
			full := bridge.Full(sig)
			for i := range full {
				emit(testCase{kindProto, sig, 0, full[:i]})
			}
			for d := 1; d < 210; d++ {
				emit(testCase{kindProto, sig, 1, nested(sig, d, false)})
				emit(testCase{kindProto, sig, 1, nested(sig, d, true)})
			}
			for _, p := range jsonEdges(sig) {
				emit(testCase{kindJSON, sig, 0, p})
			}
			for _, p := range upstream(sig) {
				if r := newRequest(sig); r.UnmarshalProto(p) == nil {
					js := must(r.MarshalJSON())
					for i := range js {
						emit(testCase{kindJSON, sig, 0, js[:i]})
					}
					emit(testCase{kindJSON, sig, 0, js})
				}
			}
			for _, p := range wireEdges() {
				emit(testCase{kindProto, sig, 1, p})
				emit(testCase{kindProto, sig, 1, wrap(p, 1)})
			}
		}
	}
	replyCases(r, count/4, emit)
	prev := make([][]byte, 4)
	for i := range prev {
		prev[i] = bridge.Full(i)
	}
	for i := 0; i < count; i++ {
		sig := r.Intn(4)
		p := newGen(r).request(sig)
		param := uint32(1 + r.Intn(12))
		switch r.Intn(8) {
		case 5, 6, 7:
			js := (&jsonGen{gen: newGen(r)}).request(sig)
			if q := newRequest(sig); r.Intn(3) == 0 && q.UnmarshalProto(p) == nil {
				js = must(q.MarshalJSON())
			}
			if r.Intn(3) == 0 {
				js = mutateJSON(r, js)
			}
			emit(testCase{kindJSON, sig, 0, js})
			continue
		case 0, 1:
			emit(testCase{kindProto, sig, param, p})
		case 2, 3:
			base := p
			if r.Intn(4) == 0 {
				base = upstream(sig)[r.Intn(5)]
			}
			emit(testCase{kindProto, sig, param, mutate(r, base, prev[sig])})
		case 4:
			b := binary.LittleEndian.AppendUint32(nil, uint32(len(prev[sig])))
			emit(testCase{kindMerge, sig, 0, append(append(b, prev[sig]...), p...)})
		}
		prev[sig] = p
	}
}

func wrap(p []byte, num int) []byte {
	return append(binary.AppendUvarint([]byte{byte(num<<3 | 2)}, uint64(len(p))), p...)
}

// nested writes a resource attribute whose value nests d arrays or key-value lists.
func nested(sig, d int, maps bool) []byte {
	v := []byte{0x18, 7}
	for i := 0; i < d; i++ {
		if maps {
			v = wrap(wrap(append([]byte{0x0a, 1, 'k'}, wrap(v, 2)...), 1), 6)
		} else {
			v = wrap(wrap(v, 1), 5)
		}
	}
	kv := append([]byte{0x0a, 1, 'k'}, wrap(v, 2)...)
	p := wrap(wrap(wrap(kv, 1), 1), 1)
	if sig == 3 {
		full := upstream(3)[0]
		p = append(p, full...)
	}
	return p
}

// wireEdges lists small hand-written encodings around the limits of the wire format.
func wireEdges() (out [][]byte) {
	for _, s := range []string{
		"\x00", "\x01", "\x07", "\x08", "\x09", "\x0a", "\x0b", "\x0c", "\x0d", "\x0e", "\x0f",
		"\x0a\x00", "\x0a\x80", "\x0a\x80\x00", "\x0a\xff\xff\xff\xff\xff\xff\xff\xff\xff\x01",
		"\x0a\xff\xff\xff\xff\xff\xff\xff\xff\x7f", "\x0a\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff\x01",
		"\x8a\x00\x00", "\x8a\x80\x80\x80\x80\x80\x80\x80\x80\x00\x00", "\x8a\x80\x80\x80\x80\x80\x80\x80\x80\x7e\x00",
		"\x8a\x80\x80\x80\x80\x80\x80\x80\x80\x80\x00\x00", "\x8a\x80\x80\x80\x10\x00", "\x8a\x80\x80\x80\x80\x01\x00",
		"\xfa\xff\xff\xff\x0f\x00", "\xfa\xff\xff\xff\x7f\x00", "\x82\x80\x80\x80\x40\x00",
		"\xa0\x06\x01", "\xa1\x06\x01\x02\x03\x04\x05\x06\x07\x08", "\xa1\x06\x01", "\xa2\x06\x03abc", "\xa2\x06\x04abc",
		"\xa3\x06\xa4\x06", "\xa3\x06\x08\x01\xa4\x06", "\xa3\x06\xa3\x06\xa4\x06\xa4\x06", "\xa3\x06\xa3\x06\xa4\x06",
		"\xa3\x06", "\xa3\x06\x0c", "\xa4\x06", "\xa4\x06\x00", "\xa3\x06\x00\xa4\x06", "\xa3\x06\x0f\xa4\x06", "\xa5\x06\x01\x02\x03\x04", "\xa5\x06\x01",
		"\xa6\x06", "\xa6\x06\x00", "\xa7\x06\x00", "\xa0\x06", "\xa0\x06\x80", "\xa0\x06\xff\xff\xff\xff\xff\xff\xff\xff\xff\xff",
		"\xc2\x3e\x00", "\xc2\x3e\x02\x12\x00", "\x12\x00\xc2\x3e\x02\x12\x00", "\xc2\x3e\x02\x12\x00\xc2\x3e\x00", "\xc0\x3e\x00", "\xc2\xbe\x00\x02\x12\x00",
	} {
		out = append(out, []byte(s))
	}
	return out
}
