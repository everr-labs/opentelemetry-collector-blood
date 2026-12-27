// Package bridge re-exports pdata's generated test messages, which set every field of every type.
package bridge

import "go.opentelemetry.io/collector/pdata/internal"

func Full(sig int) []byte {
	var m interface {
		SizeProto() int
		MarshalProto([]byte) int
	}
	switch sig {
	case 0:
		m = internal.GenTestExportTraceServiceRequest()
	case 1:
		m = internal.GenTestExportMetricsServiceRequest()
	case 2:
		m = internal.GenTestExportLogsServiceRequest()
	default:
		m = internal.GenTestExportProfilesServiceRequest()
	}
	buf := make([]byte, m.SizeProto())
	m.MarshalProto(buf)
	return buf
}
