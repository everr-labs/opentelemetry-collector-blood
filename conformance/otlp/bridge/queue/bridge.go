// Package bridge re-exports the exporterhelper queue batching internals to the harness.
package bridge

import (
	"context"
	"fmt"

	"go.opentelemetry.io/collector/exporter/exporterhelper/internal/queuebatch"
	"go.opentelemetry.io/collector/exporter/exporterhelper/internal/request"
	"go.opentelemetry.io/collector/exporter/exporterhelper/xexporterhelper"
	"go.opentelemetry.io/collector/pdata/plog"
	"go.opentelemetry.io/collector/pdata/pmetric"
	"go.opentelemetry.io/collector/pdata/pprofile"
	"go.opentelemetry.io/collector/pdata/ptrace"
	pdatareq "go.opentelemetry.io/collector/pdata/xpdata/request"
)

type Part struct {
	Data  []byte
	Items int
}

func sizerType(bytes bool) request.SizerType {
	if bytes {
		return request.SizerTypeBytes
	}
	return request.SizerTypeItems
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func run(req, other request.Request, bytes bool, max int, dump func(request.Request) []byte) ([]Part, error) {
	res, err := req.MergeSplit(context.Background(), max, sizerType(bytes), other)
	parts := make([]Part, 0, len(res))
	for _, r := range res {
		items := r.ItemsCount()
		parts = append(parts, Part{Data: dump(r), Items: items})
	}
	return parts, err
}

func Traces(td ptrace.Traces, bytes bool, max int) ([]Part, error) {
	req := must(queuebatch.RequestFromTraces()(context.Background(), td))
	return run(req, nil, bytes, max, func(r request.Request) (out []byte) {
		_ = queuebatch.RequestConsumeFromTraces(func(_ context.Context, td ptrace.Traces) error {
			out = must((&ptrace.ProtoMarshaler{}).MarshalTraces(td))
			return nil
		})(context.Background(), r)
		return out
	})
}

func Metrics(md pmetric.Metrics, bytes bool, max int) ([]Part, error) {
	req := must(queuebatch.RequestFromMetrics()(context.Background(), md))
	return run(req, nil, bytes, max, func(r request.Request) (out []byte) {
		_ = queuebatch.RequestConsumeFromMetrics(func(_ context.Context, md pmetric.Metrics) error {
			out = must((&pmetric.ProtoMarshaler{}).MarshalMetrics(md))
			return nil
		})(context.Background(), r)
		return out
	})
}

func Logs(ld plog.Logs, bytes bool, max int) ([]Part, error) {
	req := must(queuebatch.RequestFromLogs()(context.Background(), ld))
	return run(req, nil, bytes, max, func(r request.Request) (out []byte) {
		_ = queuebatch.RequestConsumeFromLogs(func(_ context.Context, ld plog.Logs) error {
			out = must((&plog.ProtoMarshaler{}).MarshalLogs(ld))
			return nil
		})(context.Background(), r)
		return out
	})
}

// Profiles goes through the request encoding because the profiles converters are not exported.
// A nil other splits only; max 0 merges only.
func Profiles(data, other []byte, bytes bool, max int) ([]Part, error) {
	enc := xexporterhelper.NewProfilesQueueBatchSettings().Encoding
	_, req, err := enc.Unmarshal(data)
	if err != nil {
		panic(fmt.Sprint("unmarshal: ", err))
	}
	var req2 request.Request
	if other != nil {
		_, req2, err = enc.Unmarshal(other)
		if err != nil {
			panic(fmt.Sprint("unmarshal: ", err))
		}
	}
	return run(req, req2, bytes, max, func(r request.Request) []byte {
		framed := must(enc.Marshal(context.Background(), r))
		_, pd, err := pdatareq.UnmarshalProfiles(framed)
		if err != nil {
			panic(err)
		}
		return must((&pprofile.ProtoMarshaler{}).MarshalProfiles(pd))
	})
}
