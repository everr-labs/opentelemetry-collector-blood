# wire API

Network layer for the collector: one server for OTLP/gRPC and OTLP/HTTP, a unary gRPC client and an
HTTP client. Names and defaults follow `configgrpc`, `confighttp`, `configtls`, `confignet` and
`configcompression`.

Conventions:

- Durations are `i64` nanoseconds. `0` means what `0` means in the Go setting.
- `Option` is used where Go has `configoptional.Optional`.
- `Vec<Header>` keeps order and duplicates, like `configopaque.MapList`.
- Every fallible call fails `wire.Error { kind, text }`. `text` is the Go error text.
- Deadlines are absolute values of the `std.perf.now_ns()` clock.

## Wiring

```blood
Dep { name: "wire", allow_ffi: true }
```

Everything that touches the network `needs { wire.Host }`. `wire.Host` is a bundle of extern
services plus `std.sys.Threads`. `main` provides the extern half and lists the other half:

```blood
pub fn main() -> u8 needs { std.sys.Threads } {
    provide { wire.Native } { .. }
}
```

Every service in the bundle is `shareable` and stateless, so it can be used inside
`std.sys.Thread.spawn`.

## Configuration

```blood
pub struct Header { pub name: str, pub value: str }

pub struct AddrConfig {
    pub endpoint: str = "",
    pub transport: str = "tcp",          // tcp tcp4 tcp6 unix
    pub dialer_timeout: i64 = 0,
}

pub struct TlsConfig {                    // configtls.Config
    pub ca_file: str = "", pub ca_pem: str = "",
    pub cert_file: str = "", pub cert_pem: str = "",
    pub key_file: str = "", pub key_pem: str = "",
    pub include_system_ca_certs_pool: bool = false,
    pub min_version: str = "", pub max_version: str = "",
    pub cipher_suites: Vec<str> = [],
    pub include_insecure_cipher_suites: bool = false,
    pub curve_preferences: Vec<str> = [],
    pub reload_interval: i64 = 0,
    pub tpm: bool = false,               // the key is in a TPM: always an error here
}
pub struct TlsServerConfig {
    pub common: TlsConfig = TlsConfig {},
    pub client_ca_file: str = "",
    pub client_ca_file_reload: bool = false,
}
pub struct TlsClientConfig {
    pub common: TlsConfig = TlsConfig {},
    pub insecure: bool = false,
    pub insecure_skip_verify: bool = false,
    pub server_name_override: str = "",
}

pub struct GrpcServerConfig {
    pub net: AddrConfig = AddrConfig {},
    pub tls: Option<TlsServerConfig> = .None,
    pub max_recv_msg_size_mib: i64 = 0,       // 0: 4 MiB
    pub max_concurrent_streams: u32 = 0,      // 0: unlimited
    pub read_buffer_size: i64 = 0,
    pub write_buffer_size: i64 = 0,
    pub keepalive: Option<KeepaliveServerConfig> = .Some(KeepaliveServerConfig {}),
    pub include_metadata: bool = false,
}
pub struct KeepaliveServerConfig {
    pub server_parameters: Option<KeepaliveServerParameters> = .Some(KeepaliveServerParameters {}),
    pub enforcement_policy: Option<KeepaliveEnforcementPolicy> = .Some(KeepaliveEnforcementPolicy {}),
}
pub struct KeepaliveServerParameters {
    pub max_connection_idle: i64 = 0, pub max_connection_age: i64 = 0,
    pub max_connection_age_grace: i64 = 0, pub time: i64 = 0, pub timeout: i64 = 0,
}
pub struct KeepaliveEnforcementPolicy { pub min_time: i64 = 0, pub permit_without_stream: bool = false }

pub struct HttpServerConfig {
    pub net: AddrConfig = AddrConfig {},
    pub tls: Option<TlsServerConfig> = .None,
    pub cors: Option<CorsConfig> = .None,
    pub max_request_body_size: i64 = 0,       // <= 0: 20 MiB
    pub include_metadata: bool = false,
    pub response_headers: Vec<Header> = [],
    pub compression_algorithms: Option<Vec<str>> = .None,   // .None: the collector's default list
    pub read_timeout: i64 = 0,
    pub read_header_timeout: i64 = 60_000_000_000,
    pub write_timeout: i64 = 30_000_000_000,
    pub keepalive: Option<HttpKeepaliveServerConfig> = .Some(HttpKeepaliveServerConfig {}),
    pub keep_alives_enabled: bool = true,
}
pub struct HttpKeepaliveServerConfig { pub idle_timeout: i64 = 60_000_000_000 }
pub struct CorsConfig {
    pub allowed_origins: Vec<str> = [], pub allowed_headers: Vec<str> = [],
    pub exposed_headers: Vec<str> = [], pub max_age: i64 = 0,       // seconds
}

pub struct GrpcClientConfig {
    pub endpoint: str = "",
    pub verbatim: bool = false,               // the endpoint is a gRPC target even with http:// in front
    pub authority: str = "",
    pub balancer_name: str = "round_robin",
    pub pick_first: Option<PickFirstConfig> = .None,
    pub compression: str = "",                // "" none gzip snappy zstd
    pub headers: Vec<Header> = [],
    pub keepalive: Option<KeepaliveClientConfig> = .Some(KeepaliveClientConfig {}),
    pub read_buffer_size: i64 = 0,
    pub write_buffer_size: i64 = 0,
    pub tls: TlsClientConfig = TlsClientConfig {},
    pub user_agent: str = "",
    pub wait_for_ready: bool = false,
    pub max_recv_msg_size: i64 = 4_194_304,
}
pub struct PickFirstConfig { pub shuffle_address_list: bool = false }
pub struct KeepaliveClientConfig {
    pub time: i64 = 10_000_000_000, pub timeout: i64 = 10_000_000_000,
    pub permit_without_stream: bool = false,
}

pub struct HttpClientConfig {
    pub endpoint: str = "",
    pub proxy_url: str = "",
    pub tls: TlsClientConfig = TlsClientConfig {},
    pub read_buffer_size: i64 = 0, pub write_buffer_size: i64 = 0,
    pub timeout: i64 = 0,
    pub headers: Vec<Header> = [],
    pub compression: str = "",                // "" none gzip zlib deflate snappy x-snappy-framed zstd lz4
    pub compression_level: i64 = 0,           // 0: default level
    pub max_conns_per_host: i64 = 0,
    pub response_body: Option<ResponseBodyConfig> = .None,
    pub http2_read_idle_timeout: i64 = 0, pub http2_ping_timeout: i64 = 0,
    pub cookies: bool = false,
    pub force_attempt_http2: bool = true,
    pub keepalive: Option<HttpKeepaliveClientConfig> = .Some(HttpKeepaliveClientConfig {}),
}
pub struct ResponseBodyConfig { pub max_size: i64 = 0, pub max_size_handler: str = "truncate" }  // or "error"
pub struct HttpKeepaliveClientConfig {
    pub idle_conn_timeout: i64 = 90_000_000_000, pub max_idle_conns: i64 = 100,
    pub max_idle_conns_per_host: i64 = 0,
}
```

Validation returns the text of Go's `Validate()` error, or `.None`. Extension-backed settings (auth,
middlewares) are not part of these structs.

```blood
pub fn TlsConfig.validate(c: TlsConfig) -> Option<str>
pub fn TlsServerConfig.validate(c: TlsServerConfig) -> Option<str>
pub fn GrpcServerConfig.validate(c: GrpcServerConfig) -> Option<str>
pub fn GrpcClientConfig.validate(c: GrpcClientConfig) -> Option<str>
pub fn HttpClientConfig.validate(c: HttpClientConfig) -> Option<str>
```

`HttpClientConfig.validate` is Go's `ClientConfig.Validate`: it refuses a level its algorithm does not
take. A compression name nobody knows passes it, as in Go, and makes `HttpClient.open` fail.

`TlsServerConfig.check(c)` loads all a gRPC server would load and fails like `Server.open_grpc`.

## Server

`open_grpc` loads certificates and then listens; `open_http` listens first, as the collector does.

```blood
pub struct ServerOptions {
    /// Full gRPC method names, "/pkg.Service/Method". Others get Go's Unimplemented status.
    pub methods: Vec<str> = [],
    pub reactors: u64 = 0,                    // event-loop threads; 0 picks from the CPU count
    pub workers: u64 = 0,                     // threads for calls that answered `.Block`; 0 picks
    /// Also call the handler with `req.phase == .Head` before the body is read.
    pub head_phase: bool = false,
    /// HTTP: give decoder and body-read failures to the handler (`req.fault`) instead of
    /// answering `text/plain` 400 the way confighttp does by default.
    pub faults_to_handler: bool = false,
    /// Call the handler with `req.phase == .Sent` once its answers have been written.
    pub sent_phase: bool = false,
}

pub fn Server.open_grpc(cfg: GrpcServerConfig, opts: ServerOptions) -> Server needs { Host } fails { Error }
pub fn Server.open_http(cfg: HttpServerConfig, opts: ServerOptions) -> Server needs { Host } fails { Error }
pub fn Server.addr(s: Server) -> str                         // net.Listener.Addr().String()
pub fn Server.broken(s: Server) -> Option<str>               // why it takes no connections: `unixgram`
pub fn Server.next_loop(mut s: Server) -> Option<Loop>       // reactors first, then workers
pub fn Server.stopper(s: Server) -> Stopper                  // shareable: stop from any thread
pub fn Server.stop(move s: Server, timeout_ns: i64) -> bool needs { Host }
pub fn Stopper.stop(s: Stopper, timeout_ns: i64) -> bool needs { Host }      // as Server.stop
pub fn Stopper.release(move s: Stopper) needs { Host }
pub fn Loop.abandon(move l: Loop) needs { Host }             // gives back a loop that got no thread
```

The caller owns the threads, because a Blood closure cannot cross into a thread it did not start
in. Give every `Loop` its own thread and call `wire.serve` there with your handler:

```blood
let srv = wire.Server.open_grpc(cfg, wire.ServerOptions { methods: [..] })?
let threads = Vec.new_linear<std.sys.Thread<()>>()
while srv.next_loop() is .Some(l) {
    let t = std.sys.Thread.spawn((l, state.share())) { move a =>
        let (l, state) = move a
        wire.serve(move l) { (req: wire.Request, mut reply: wire.Reply) -> wire.Verdict =>
            .. ; .Done
        }
        std.sync.Shared.release(move state)
    }
    ..push `t`..
}
..
let drained = wire.Server.stop(move srv, 30_000_000_000)     // then join the threads
```

`stop` closes the listener, sends GOAWAY (gRPC and HTTP/2) or `Connection: close` (HTTP/1.1), and
waits for calls in flight. After `timeout_ns` it closes the remaining connections and returns
`false`. Every `serve` call returns once its connections are gone.

```blood
pub fn serve(move l: Loop, handle: (Request, mut Reply) -> Verdict) needs { Host }

@derive(Copy) pub enum Verdict {
    Done,       // `reply` is the answer
    Block,      // run this call again on a worker thread, where it may block
    Continue,   // only in phase `.Head`: go on and read the body
}
```

A handler that answers `.Block` must not have side effects before it does so: it is called again,
with `req.may_block == true` and an empty `reply`, on a worker. Other streams and connections go on
meanwhile. On a worker `.Block` is not allowed and answers an internal error.

```blood
pub struct Request {                 // valid only during the call
    pub phase: Phase,                // .Call, .Head with `head_phase`, .Shake with `faults_to_handler`, .Sent with `sent_phase`
    pub proto: Proto,                // .Grpc .Http1 .Http2
    pub method: view str,
    pub path: view str,              // gRPC: the full method name. HTTP: the decoded URL path
    pub query: view str,             // raw query, without `?`
    pub host: view str,
    pub headers: view HeaderList,
    pub body: [u8],                  // decompressed
    pub peer: view Peer,
    pub raw_size: u64,               // HTTP: bytes of the body as it came
    pub deadline_ns: Option<u64>,
    pub fault: Option<view Fault>,   // only with `faults_to_handler`
    pub may_block: bool,
}
pub fn Request.header(r: Request, name: str) -> Option<view str>     // first value, any case
pub fn Request.is_cancelled(r: Request) -> bool                      // the peer went away or timed out
/// client.Metadata as the collector builds it, when `include_metadata` is set; else empty.
pub fn Request.client_metadata(r: Request, mut out: HeaderList)

// Bytes of `path`, `query` and `host` that are not UTF-8 arrive as U+FFFD, one for each byte.

pub struct Fault { pub status: u32, pub text: str, pub stage: FaultStage }   // .Decoder or .Body

// .Shake: a TLS handshake with an HTTP server failed. `fault` says why in Go's words, `peer` who it was;
// there is no request, and nobody reads the reply.

pub struct Peer {
    pub network: str,                // "tcp" or "unix"
    pub addr: str,                   // "127.0.0.1:51000", "[::1]:51000", "@"
    pub ip: str,                     // "" for unix
    pub port: u16,
    pub local_addr: str,
    pub tls: Option<TlsInfo>,
}
pub struct TlsInfo {
    pub version: str, pub cipher: str, pub server_name: str, pub alpn: str,
    pub subject: str, pub common_name: str, pub dns_names: Vec<str>,   // the verified client leaf
    pub leaf_der: Vec<u8>,
}

pub struct Reply {
    pub status: u32,                 // HTTP status, starts at 200
    pub headers: HeaderList,         // HTTP headers, or gRPC header metadata
    pub trailers: HeaderList,        // gRPC trailer metadata
    pub body: std.bytes.Bytes,       // starts empty; the buffer is reused between calls
    pub code: u32,                   // gRPC status code, starts at 0
    pub message: str,
    pub details: Vec<u8>,            // serialized google.rpc.Status; empty for none
}
pub fn Reply.fail_with(mut r: Reply, code: u32, message: str)
pub fn Reply.http_error(mut r: Reply, status: u32, text: str)       // net/http.Error
```

`HeaderList` is an ordered multimap in one buffer. gRPC names are lower case and `-bin` values are
decoded; HTTP names have Go's canonical case.

```blood
pub fn HeaderList.new() -> HeaderList
pub fn HeaderList.len(h: HeaderList) -> u64
pub fn HeaderList.name(h: HeaderList, i: u64) -> view str
pub fn HeaderList.value(h: HeaderList, i: u64) -> [u8]
pub fn HeaderList.text(h: HeaderList, i: u64) -> Option<view str>    // .None when not UTF-8
pub fn HeaderList.get(h: HeaderList, name: str) -> Option<view str>
pub fn HeaderList.add(mut h: HeaderList, name: str, value: [u8])
pub fn HeaderList.set(mut h: HeaderList, name: str, value: [u8])
pub fn HeaderList.clear(mut h: HeaderList)
pub fn HeaderList.bytes(h: HeaderList, name: str) -> Option<[u8]>    // first value, UTF-8 or not
pub fn HeaderList.text_or_empty(h: HeaderList, i: u64) -> view str
pub fn HeaderList.has(h: HeaderList, name: str) -> bool
pub fn HeaderList.count(h: HeaderList, name: str) -> u64
pub fn HeaderList.find(h: HeaderList, name: str, from: u64) -> Option<u64>
pub fn HeaderList.remove(mut h: HeaderList, name: str)
pub fn HeaderList.copy_from(mut h: HeaderList, from: HeaderList)
/// The name arrives as bytes; false, with nothing added, when it is not UTF-8.
pub fn HeaderList.add_bytes(mut h: HeaderList, name: [u8], value: [u8]) -> bool
pub fn HeaderList.add_canonical(mut h: HeaderList, name: [u8], value: [u8]) -> bool   // Go's spelling
```

## gRPC client

```blood
pub fn GrpcClient.open(cfg: GrpcClientConfig, roots: Option<view Roots> = .None) -> GrpcClient needs { Host } fails { Error }
pub fn GrpcClient.share(c: GrpcClient) -> GrpcClient
pub fn GrpcClient.close(move c: GrpcClient) needs { Host }     // the last handle closes the channel
/// Ends every call with Canceled "grpc: the client connection is closing" and refuses new ones.
pub fn GrpcClient.shutdown(c: GrpcClient) needs { Host }
/// One unary call. Blocks the calling thread; any number of threads may call at once.
pub fn GrpcClient.call(c: GrpcClient, method: str, request: [u8], opts: CallOptions, mut out: CallResult) needs { Host }

pub struct CallOptions {
    pub timeout_ns: i64 = 0,                 // 0: no deadline
    pub headers: Vec<Header> = [],           // win over the configured ones with the same name
    pub wait_for_ready: Option<bool> = .None,
    pub compression: Option<str> = .None,
}
pub struct CallResult {                       // reusable; cleared by `call`
    pub code: u32,                           // 0 is OK
    pub message: str,
    pub details: Vec<u8>,                    // raw grpc-status-details-bin
    pub headers: HeaderList, pub trailers: HeaderList,
    pub body: std.bytes.Bytes,
    pub peer: str,                           // "10.0.0.1:4317", empty when the call went nowhere
}
pub fn CallResult.new() -> CallResult
```

`open` starts connecting in the background, like `ClientConfig.ToClientConn`. It fails only for a
bad configuration.

## HTTP client

```blood
pub fn HttpClient.open(cfg: HttpClientConfig, roots: Option<view Roots> = .None) -> HttpClient needs { Host } fails { Error }
pub fn HttpClient.share(c: HttpClient) -> HttpClient
pub fn HttpClient.close(move c: HttpClient) needs { Host }
pub fn HttpClient.send(c: HttpClient, req: HttpRequest, mut out: HttpResponse) needs { Host } fails { Error }

pub struct HttpRequest {
    pub method: str = "POST",
    pub url: str,
    pub headers: Vec<Header> = [],
    pub body: [u8],                          // uncompressed; `compression` is applied here
    pub timeout_ns: i64 = 0,                 // on top of the configured timeout
}
pub struct HttpResponse {                     // reusable; cleared by `send`
    pub status: u32, pub proto: str,         // "HTTP/1.1" "HTTP/2.0"
    pub headers: HeaderList,
    pub body: std.bytes.Bytes,
    pub body_error: str,                     // set when the head arrived but the body failed
}
pub fn HttpResponse.new() -> HttpResponse
pub fn HttpResponse.retry_after(r: HttpResponse) -> Option<str>
```

A failed `send` carries Go's `*url.Error` text, such as
`Post "http://127.0.0.1:1/v1/traces": dial tcp 127.0.0.1:1: connect: connection refused`.

## Texts

```blood
pub fn redacted(url: str) -> str         // `URL.Redacted`: `xxxxx` for a password
pub fn reason(status: u32) -> str        // `http.StatusText`
```

## Errors

```blood
pub struct Error { pub kind: ErrorKind, pub text: str }
@derive(Copy) pub enum ErrorKind { Config, Listen, Resolve, Dial, Tls, Timeout, Canceled, Protocol, Io }
```
