# wire

The network layer of the collector: one server for OTLP/gRPC and OTLP/HTTP, a unary gRPC client and
a pooled HTTP client. It follows `configgrpc`, `confighttp`, `configtls`, `confignet` and
`configcompression` of the OpenTelemetry Collector v0.167.0, down to defaults and error texts.

The public API is in [API.md](API.md).

## What is inside

- Its own event loop on kqueue (epoll on Linux), HTTP/1.1, HTTP/2 and HPACK, one implementation for
  both roles.
- TLS by OpenSSL 3 or later over FFI (`libssl`, `libcrypto`).
- gzip, zlib/deflate and zstd from `std.compress`; the higher zstd levels from `pkgs/zstdlevel`, the
  Huffman-only level -2 of gzip and zlib from `huffonly`; snappy and lz4 from their packages.
- Input from the network goes through checked reads only. A broken peer costs its connection, never
  the process.

| Files | |
|---|---|
| `server`, `h2server`, `grpc`, `web`, `http1`, `cors` | the server: loops, HTTP/2 streams, gRPC, HTTP |
| `link`, `grpcclient`, `grpccall` | HTTP/2 connections of both clients, channels and calls |
| `httpclient`, `httpconn`, `response`, `cookies`, `url` | the HTTP client |
| `frame`, `hpack`, `codec`, `flate`, `huffonly`, `text` | wire formats |
| `sys`, `net`, `ossl`, `tls`, `x509` | sockets, event queue, dialing, OpenSSL |

## Checks

```sh
blood --db ../../.work/wire/db check
blood --db ../../.work/wire/db test
```

The differential harness is a Go module in `conformance/net`. Its peers are grpc-go, `net/http` and
the collector's own config packages, at the versions the release pins (grpc-go v1.85.0, x/net
v0.64.0, klauspost/compress v1.20.5, pierrec/lz4 v4.1.35, Go 1.26.2). Every case runs twice, once
with this package and once with Go in its place, and the two transcripts have to be equal.

```sh
cd ../../conformance/net
./setup.sh /path/to/opentelemetry-collector     # once: links the checkout under .work, writes go.mod
./run.sh                                        # everything, about a minute
./run.sh -v -run '^client/grpc/tls'             # some cases, with transcripts
./run.sh -seed 7 -run mutated                   # other damaged input
./run.sh -bench grpc                            # also http, client-grpc, client-http
```

A full run opens some 15,000 connections. Leave half a minute between runs, or the system runs out
of local ports and cases fail with "can't assign requested address".

### Results

`blood check` is clean and `blood test` passes. The harness: 1,949 cases, 1,946 identical, 3 known
differences, 0 failures.

| Cases | |
|---|---|
| 862 | server: gRPC 115, raw HTTP/2 frames 188, HTTP/1.1 399, HTTP and HTTPS 69, TLS 83, stop 8 |
| 836 | clients: gRPC 194, scripted HTTP/2 servers 143, HTTP 499 |
| 240 | damaged input, 6,600 requests and answers: bytes flipped, cut, repeated or inserted |
| 11 | peers that hang up at once, over TCP and Unix sockets |

Of eighteen more seeds of the damaged input (4,320 cases, 118,800 requests and answers) one case differs, in
a way listed below: `http1/mutated/35` of seed 15. Another, `client/http/mutated-h2/33` of seed 31, failed two
runs and passed ten; Go's own outcome varies in it.

The last line of a run counts two kinds of repeats. `raced`: a damaged case where Go's own outcome
varies; it passes only if this side answers the same every time and Go comes to agree. `again`: a case
that differed and was run once more by itself, because real timers slip on a busy machine; its first
difference is printed as `AGAIN`. A process that died is a failure at once.

### Throughput

Apple M5 Max, macOS 26, loopback, 2 s a line, other work on the machine. CPU is the measured side's.

| Server, body | calls/s here | Go | CPU µs/call here | Go |
|---|---|---|---|---|
| gRPC 100 B | 369,306 | 194,101 | 5.6 | 32.2 |
| gRPC 4 KiB | 255,192 | 168,216 | 8.5 | 41.9 |
| gRPC 64 KiB | 52,556 | 43,010 | 59 | 157 |
| gRPC 1 MiB | 2,562 | 2,356 | 741 | 1,609 |
| HTTP 100 B | 111,374 | 70,354 | 22.6 | 87.7 |
| HTTP 4 KiB | 88,947 | 44,448 | 27.1 | 133.9 |
| HTTP 64 KiB | 37,340 | 18,177 | 57 | 301 |
| HTTP 1 MiB | 3,640 | 3,822 | 546 | 1,257 |

| Client, body | calls/s here | Go | CPU µs/call here | Go |
|---|---|---|---|---|
| gRPC 100 B | 166,294 | 144,249 | 33.7 | 34.3 |
| gRPC 4 KiB | 153,504 | 75,801 | 32.7 | 62.1 |
| gRPC 64 KiB | 40,865 | 26,293 | 44 | 175 |
| gRPC 1 MiB | 2,608 | 2,430 | 897 | 1,225 |
| HTTP 100 B | 143,805 | 65,198 | 20.8 | 115.1 |
| HTTP 4 KiB | 136,068 | 38,180 | 23.9 | 185.5 |
| HTTP 64 KiB | 53,849 | 19,146 | 42 | 353 |
| HTTP 1 MiB | 4,433 | 3,462 | 435 | 1,646 |

The load generator for the server is written in Go. At 1 MiB over HTTP the server uses two cores of
eighteen, so the generator is probably the limit there.

## Known differences

Shown by the harness as `KNOWN`:

- An untrusted server certificate is judged by OpenSSL, not by the macOS keychain, and is described in
  the words Go uses on Linux. `client/grpc/tls/no-ca`, `client/grpc/tls/https-scheme`
- HTTP/2 requests that arrive while the first connection is being made wait for it. Go dials one
  connection for each and closes the surplus. `client/http/h2/idle-many`

Both sides:

- Bytes that are not UTF-8 show as U+FFFD, one for each byte, in error texts and in a request's path,
  query and host: `GET /%ff` reaches a handler as `/\u{fffd}`. The harness compares such texts in this
  form. Header values and bodies keep their bytes.
- `strconv.Quote` escapes characters Go regards as unprintable; `quote` here does so for ASCII only.
- System roots are read where Go reads them on Linux, and on macOS from OpenSSL's default paths and
  `/etc/ssl/cert.pem`. They are read once, when the first TLS session needs them. With only TLS 1.3 suites
  named the minimum version becomes 1.3. A server without a certificate for a handshake sends the alert
  `internal_error`. In rare failures OpenSSL picks another alert than Go. The hint "possibly because
  of ..." is left out of certificate errors.
- `read_buffer_size` and `write_buffer_size` cap each read and write of a socket, as in Go. A server reads
  at least 16 KiB at a time, and nothing goes above 8 MiB. The HTTP client keeps to the write size for
  bodies too, where Go always uses pieces of 32 KiB.
- Compressed bytes differ from Go's; what they decode to does not. The zstd levels are Go's four: below 3,
  3 to 5, 6 to 9, and from 10.
- For zstd and lz4 the text for corrupt input can name another cause than Go's decoder does.
- `getaddrinfo` cannot be interrupted: a slow resolver can outlast a dial timeout and delay `close`.

Server:

- Answers always carry `Content-Length`. Go switches to chunks above 2 KiB when a handler sets none.
- The order of response headers.
- HTTP/2 frames are limited to 16 KiB, as advertised. `net/http` advertises 1 MiB. The damaged-input
  cases skip frames in between.
- Calls that block run on a fixed pool (`ServerOptions.workers`). One cancelled before a thread took it
  never reaches the handler.
- A gRPC or HTTP/2 stream past its deadline is reset 10 ms late, so that the client's own timer wins.
- A corrupt framed-snappy body that came with `Expect: 100-continue` leaves the connection open where Go
  closes it, if there was more of the body than the reader took.
- When a decompressed body is over the limit with more than 256 KiB of compressed input unread, the
  connection is kept where Go closes it.

gRPC client:

- No 30-minute idle timeout for a channel. The authority of a `dns://` target is ignored.
- The text form of status details in a mismatch message is approximate; Go's own varies by build.
- A reply that cannot be decompressed is reported when the stream ends or its deadline passes, not
  before.

HTTP client:

- Host names are not converted to punycode, and the list of public suffixes for cookies is short.
- A request that is dialing does not take over a connection that becomes free meanwhile.

## Not verified

- Linux. The epoll code and the bindings are there, but were neither compiled nor run. There, opening a
  server or client makes the process ignore SIGPIPE, because OpenSSL writes to sockets itself.
