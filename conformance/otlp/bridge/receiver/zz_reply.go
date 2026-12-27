// Copied by setup.sh, because the package does not export it.

package bridge

import (
	"net/http"
	"strconv"
	"time"

	"google.golang.org/genproto/googleapis/rpc/status"
	grpcstatus "google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/prototext"
	"google.golang.org/protobuf/types/known/anypb"

	"go.opentelemetry.io/collector/internal/statusutil"
	"go.opentelemetry.io/collector/receiver/otlpreceiver/internal/errors"
)

func writeError(w http.ResponseWriter, encoder encoder, err error, statusCode int) {
	s, ok := grpcstatus.FromError(err)
	if ok {
		statusCode = errors.GetHTTPStatusCodeFromStatus(s)
		// The details of a status returned by the pipeline can originate from the backend of an
		// exporter, so they are not trusted: protojson expands nested google.protobuf.Any details
		// recursively, so encoding a crafted status for a JSON client can exhaust the memory of
		// the collector. Details beyond the limits are reduced to their type.
		s = statusutil.BoundDetails(s)
	} else {
		s = statusutil.NewStatusFromMsgAndHTTPCode(err.Error(), statusCode)
	}
	writeStatusResponse(w, encoder, statusCode, s)
}
func writeStatusResponse(w http.ResponseWriter, enc encoder, statusCode int, st *grpcstatus.Status) {
	// https://github.com/open-telemetry/opentelemetry-proto/blob/main/docs/specification.md#otlphttp-throttling
	if statusCode == http.StatusTooManyRequests || statusCode == http.StatusServiceUnavailable {
		retryInfo := statusutil.GetRetryInfo(st)
		// Check if server returned throttling information.
		if retryInfo != nil {
			// We are throttled. Wait before retrying as requested by the server.
			// The value of Retry-After field can be either an HTTP-date or a number of
			// seconds to delay after the response is received. See https://datatracker.ietf.org/doc/html/rfc7231#section-7.1.3
			//
			// Retry-After = HTTP-date / delay-seconds
			//
			// Use delay-seconds since is easier to format as well as does not require clock synchronization.
			w.Header().Set("Retry-After", strconv.FormatInt(int64(retryInfo.GetRetryDelay().AsDuration()/time.Second), 10))
		}
	}
	msg, err := enc.marshalStatus(st.Proto())
	if err != nil {
		writeResponse(w, fallbackContentType, http.StatusInternalServerError, fallbackMsg)
		return
	}

	writeResponse(w, enc.contentType(), statusCode, msg)
}
func writeResponse(w http.ResponseWriter, contentType string, statusCode int, msg []byte) {
	w.Header().Set("Content-Type", contentType)
	w.WriteHeader(statusCode)
	// Nothing we can do with the error if we cannot write to the response.
	_, _ = w.Write(msg) // #nosec G705 -- msg is an OTLP payload written with an explicit, non-HTML Content-Type set above
}
func formatStatusDetails(details []*anypb.Any) []string {
	bounded := statusutil.BoundDetails(grpcstatus.FromProto(&status.Status{Details: details}))
	opts := prototext.MarshalOptions{AllowPartial: true}
	formatted := make([]string, 0, len(details))
	for _, detail := range bounded.Proto().GetDetails() {
		text, err := opts.Marshal(detail)
		if err != nil {
			text = []byte(detail.GetTypeUrl())
		}
		formatted = append(formatted, string(text))
	}
	return formatted
}
