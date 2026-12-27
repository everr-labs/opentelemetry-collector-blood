// Package bridge re-exports the debug exporter's marshalers to the harness.
package bridge

import (
	"go.opentelemetry.io/collector/exporter/debugexporter/internal/normal"
	"go.opentelemetry.io/collector/exporter/debugexporter/internal/otlptext"
	"go.opentelemetry.io/collector/pdata/plog"
	"go.opentelemetry.io/collector/pdata/pmetric"
	"go.opentelemetry.io/collector/pdata/pprofile"
	"go.opentelemetry.io/collector/pdata/ptrace"
)

func Traces(detailed bool) ptrace.Marshaler {
	if detailed {
		return otlptext.NewTextTracesMarshaler()
	}
	return normal.NewNormalTracesMarshaler()
}

func Metrics(detailed bool) pmetric.Marshaler {
	if detailed {
		return otlptext.NewTextMetricsMarshaler()
	}
	return normal.NewNormalMetricsMarshaler()
}

func Logs(detailed bool) plog.Marshaler {
	if detailed {
		return otlptext.NewTextLogsMarshaler()
	}
	return normal.NewNormalLogsMarshaler()
}

func Profiles(detailed bool) pprofile.Marshaler {
	if detailed {
		return otlptext.NewTextProfilesMarshaler()
	}
	return normal.NewNormalProfilesMarshaler()
}
