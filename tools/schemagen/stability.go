package main

import (
	"strings"

	"go.opentelemetry.io/collector/config/configopaque"
	"go.opentelemetry.io/collector/connector"
	"go.opentelemetry.io/collector/exporter"
	"go.opentelemetry.io/collector/extension"
	"go.opentelemetry.io/collector/processor"
	"go.opentelemetry.io/collector/receiver"
)

type opaqueMap map[string]configopaque.String

func join(s ...interface{ String() string }) string {
	out := make([]string, len(s))
	for i, v := range s {
		out[i] = v.String()
	}
	return strings.Join(out, ",")
}

func receiverStability(f receiver.Factory) string {
	return join(f.LogsStability(), f.MetricsStability(), f.TracesStability())
}

func processorStability(f processor.Factory) string {
	return join(f.LogsStability(), f.MetricsStability(), f.TracesStability())
}

func exporterStability(f exporter.Factory) string {
	return join(f.LogsStability(), f.MetricsStability(), f.TracesStability())
}

func extensionStability(f extension.Factory) string { return join(f.Stability()) }

func connectorStability(f connector.Factory) string {
	return join(
		f.LogsToLogsStability(), f.LogsToMetricsStability(), f.LogsToTracesStability(),
		f.MetricsToLogsStability(), f.MetricsToMetricsStability(), f.MetricsToTracesStability(),
		f.TracesToLogsStability(), f.TracesToMetricsStability(), f.TracesToTracesStability())
}
