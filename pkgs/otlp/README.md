# otlp

The telemetry data layer of the collector. A request stays in memory as the protobuf bytes of an OTLP
`Export*ServiceRequest`; each function gives the result Go's collector v0.167.0 gets by unmarshaling
into pdata, doing the operation and marshaling.

`package.blood` asks for no capabilities. Input from the network never traps: nesting is limited to
100 attribute values, as in pdata, and the deepest allowed input fits in a 128 KiB stack in a release
build and in 512 KiB in a `--dev` build.

## API

```
enum Signal { Traces, Metrics, Logs, Profiles }
struct Info { items: u64, metrics: u64, resources: u64, canonical: bool }
struct Error { msg: str, raw: Vec<u8> }

scan(sig, data) -> Info fails { Error }              accepts what pdata accepts; counts
canonicalize(sig, data) -> Vec<u8> fails { Error }   the bytes Go would marshal
merge(sig, a, b) -> Vec<u8> fails { Error }
bytes_size(sig, data) -> u64
split_items(sig, data, max_items) -> Split           batch processor
split_queue(sig, data, sizer, max) -> Vec<Part>      exporter queue, SizerKind.Items or .Bytes
split_queue_report(sig, data, sizer, max) -> QueueSplit   the same with Go's error for dropped items
from_json(sig, data) -> Vec<u8> fails { Error }
to_json(sig, data) -> Vec<u8> fails { Error }
debug_normal(sig, data) -> str
debug_detailed(sig, data) -> str
debug_text(sig, data, detailed) -> Vec<u8>           the same as exact bytes
invalid_utf8(sig, data) -> bool
sanitize_utf8(sig, data) -> Vec<u8>
reject_utf8(sig, data) -> Rejected

struct Response { rejected: i64, message: Vec<u8> }  Response.accepted()
encode_response(r), decode_response(sig, data), response_to_json(sig, r), response_from_json(sig, data)

struct Status { code: i32, message: str, details: Vec<Detail>, extra: Vec<u8> }  Status.new(code, message)
encode_status(s), decode_status(data), status_to_json(s)
retry_info(delay_ns) -> Detail, retry_delay(s) -> Option<i64>
http_code(code) -> u32, code_of_http(http) -> i32
details_text(s) -> str                               `Details=` in the OTLP/HTTP exporter's errors
struct Reply { http: u32, content_type: str, retry_after: Option<i64>, body: Vec<u8> }
reply_message(json, http, message: [u8]) -> Reply    an error without a gRPC status
reply_status(json, s) -> Reply                       an error with one
```

- The functions without `fails` expect input that `scan` accepts. For other input they return an empty
  result.
- `Info.metrics` counts metrics, or profiles for the profiles signal. The debug exporter's basic
  verbosity prints the counts in `Info`.
- `Error.raw` holds the message when it quotes input that is not UTF-8, and is empty otherwise. Pass
  `raw`, or else `msg`, to `reply_message`: Go answers such an error with a fallback body.
- **`canonical` is true only for bytes in pdata's own field order**, which is descending. SDKs and other
  collectors that write ascending order send valid requests with `canonical == false`. Forwarding those
  bytes unchanged is equivalent for the receiver of the data; use `canonicalize` when the bytes must
  equal Go's.
- **Merging is concatenation** for traces, metrics and logs: `merge(a, b)` equals
  `canonicalize(a) ++ canonicalize(b)`, and `a ++ b` is an equivalent request. It is not for profiles,
  whose items index a dictionary; use `merge`.
- The splits reorder items where Go does.

## Conformance

`conformance/otlp` has a Go oracle that links the real pdata, batch processor, exporter queue, debug
exporter and OTLP receiver code, a Blood binary, and a runner that compares their results byte for byte.

```
UPSTREAM=/path/to/opentelemetry-collector conformance/otlp/run.sh [COUNT [SEED...]]
```

The default is 40,000 random inputs for each of the seeds 0 to 7 and takes about 10 seconds. The
inputs cover every field of the schema, all metric types, nested values, unknown and deprecated fields,
wrong wire types, every truncation of pdata's test payloads, and random damage.

| Run | Inputs | Mutated | Comparisons | Failed |
| --- | ---: | ---: | ---: | ---: |
| `run.sh` | 446,952 | 135,204 | 1,415,909 | 0 |
| `run.sh 60000 101 ... 108` | 600,104 | 203,097 | 2,035,709 | 0 |
| `run.sh 60000 201 ... 208` | 600,104 | 202,119 | 2,036,583 | 0 |

`blood test` runs 17 unit tests, among them every truncation and many corruptions of a request through
all operations.

## Speed

512 spans, 208,887 bytes, Apple M5 Max, microseconds per call. Go's times include the unmarshaling that
each operation needs. Run `oracle bench DIR`, then `peerbin bench DIR`, in `$WORK`.

| Blood | pdata order | SDK order | Go | pdata order | SDK order |
| --- | ---: | ---: | --- | ---: | ---: |
| `scan` | 27 | 33 | unmarshal + marshal | 382 | 382 |
| `canonicalize` | 30 | 170 | unmarshal + marshal | 382 | 382 |
| `bytes_size` | 30 | 170 | unmarshal + size | 327 | 328 |
| `split_items` at 100 | 36 | 177 | unmarshal + split | 411 | 409 |
| `to_json` | 408 | 551 | unmarshal + marshal JSON | 1170 | 1174 |
| `from_json` | 779 | 799 | unmarshal JSON + marshal | 851 | 855 |
| `debug_text`, detailed | 367 | 515 | unmarshal + text | 1672 | 1649 |

Splitting 100,000 spans into single ones takes 0.3 s for all operations together, where Go's quadratic
split needs 17 s.

## Known differences

- **JSON nesting.** `from_json` rejects more than 100 nested attribute values with
  `proto: exceeded max recursion depth`. Go's JSON reader accepts them and produces protobuf that pdata
  itself then refuses. Reproducer: an attribute value of 50 nested `{"arrayValue":{"values":[...]}}`
  around an int.
- **Status details of other types.** Details of the `google.rpc` error types and nested statuses are
  expanded in JSON and text. A `google.protobuf.*` detail counts as an unknown type here, although Go
  knows some: `reply_status(true, s)` gives the fallback body with 500 for a detail of type
  `type.googleapis.com/google.protobuf.Duration`, where Go writes `"value":"5s"`.
- **Spaces in protobuf-go's output.** Each Go build either adds a space after the commas of status JSON
  and doubles the spaces of status text, or does not. This package always does, like the reference
  build. The oracle normalizes only that.
- **Error texts of protobuf-go.** `decode_status` rejects the same inputs, with a text of its own. The
  collector drops Go's.
- **Histogram bounds.** `debug_*` compute exponential bucket bounds like Go on arm64. Go on amd64 uses
  another algorithm and may print a different last digit; that was not tested.
- **Deprecated scope fields in JSON.** `from_json` keeps `deprecatedScopeSpans` and its siblings in field
  1000, as Go does, but every later call on those bytes moves them to the current field, as Go does
  when it reads protobuf.
- `split_items` also splits profiles, which Go's batch processor does not support, so that is untested.
- There is no JSON decoder for `Status`. The collector never decodes one: its OTLP/HTTP exporter reads
  error bodies as protobuf whatever their content type.
