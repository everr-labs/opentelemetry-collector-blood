// Package bridge re-exports the OTLP receiver's error responses and the exporter's reading of them to
// the harness. The files zz_*.go are copies that setup.sh makes of functions the collector does not
// export.
package bridge

import (
	"net/http"

	spb "google.golang.org/genproto/googleapis/rpc/status"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"

	"go.opentelemetry.io/collector/internal/statusutil"
)

func encoderFor(json bool) encoder {
	if json {
		return jsEncoder
	}
	return pbEncoder
}

// ReplyMessage writes the response for an error without a gRPC status.
func ReplyMessage(w http.ResponseWriter, json bool, code int, msg string) {
	writeStatusResponse(w, encoderFor(json), code, statusutil.NewStatusFromMsgAndHTTPCode(msg, code))
}

// ReplyStatus writes the response for an error with a gRPC status.
func ReplyStatus(w http.ResponseWriter, json bool, err error) {
	writeError(w, encoderFor(json), err, http.StatusInternalServerError)
}

// RetryDelay returns the delay of the first RetryInfo of a status.
func RetryDelay(s *spb.Status) (int64, bool) {
	r := statusutil.GetRetryInfo(status.FromProto(s))
	if r == nil {
		return 0, false
	}
	return int64(r.GetRetryDelay().AsDuration()), true
}

// JSON encodes a status after bounding its details.
func JSON(s *spb.Status) ([]byte, error) {
	return protojson.Marshal(statusutil.BoundDetails(status.FromProto(s)).Proto())
}

// Details are the texts of the details in the OTLP/HTTP exporter's errors.
func Details(s *spb.Status) []string { return formatStatusDetails(s.GetDetails()) }
