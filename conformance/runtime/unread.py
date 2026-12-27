"""Large request bodies that are refused or end early: the answer, and whether the connection stays open.

Go drops a connection when more than 256 KiB of a body are unread as the answer goes out. How much a decoder
has read by then depends on the coding and on where the body is damaged.
"""

import argparse
import compression.zstd as zstd
import gzip
import os
import random
import re
import signal
import socket
import subprocess
import tempfile
import threading
import time
import zlib

RANDOM = random.Random(5)
LIMITS = (0, 200_000)
CONFIG = """receivers: {otlp: {protocols: {http: {endpoint: '127.0.0.1:%d', max_request_body_size: %d}}}}
exporters: {nop: }
service: {telemetry: {metrics: {level: none}}, pipelines: {traces: {receivers: [otlp], exporters: [nop]}}}
"""


def varint(n):
    out = b""
    while n > 127:
        out += bytes([n & 127 | 128])
        n >>= 7
    return out + bytes([n])


def field(number, data):
    return varint(number << 3 | 2) + varint(len(data)) + data


def pieces(data, size):
    return [data[i:i + size] for i in range(0, len(data), size)]


def snappy_block(data):
    return varint(len(data)) + b"".join(bytes([(len(c) - 1) << 2]) + c for c in pieces(data, 60))


def crc32c_table():
    table = []
    for n in range(256):
        for _ in range(8):
            n = (n >> 1) ^ (0x82F63B78 if n & 1 else 0)
        table.append(n)
    return table


TABLE = crc32c_table()


def crc32c_masked(data):
    c = 0xFFFFFFFF
    for x in data:
        c = TABLE[(c ^ x) & 255] ^ (c >> 8)
    c ^= 0xFFFFFFFF
    return ((c >> 15 | c << 17) + 0xA282EAD8) & 0xFFFFFFFF


def snappy_framed(data):
    out = b"\xff\x06\x00\x00sNaPpY"
    for c in pieces(data, 65536):
        out += b"\x01" + (len(c) + 4).to_bytes(3, "little") + crc32c_masked(c).to_bytes(4, "little") + c
    return out


def lz4_framed(data):
    # One frame of stored blocks. 0x82 is the checksum of this header.
    out = b"\x04\x22\x4d\x18\x60\x40\x82"
    for c in pieces(data, 65536):
        out += (len(c) | 0x80000000).to_bytes(4, "little") + c
    return out + b"\0\0\0\0"


CODINGS = {
    "": bytes, "identity": bytes, "br": bytes, "gzip": lambda b: gzip.compress(b, mtime=0), "zlib": zlib.compress, "deflate": zlib.compress,
    "zstd": zstd.compress, "snappy": snappy_block, "x-snappy-framed": snappy_framed, "lz4": lz4_framed,
}


def bodies():
    noise = RANDOM.randbytes
    zeros = b"\0" * 30_000_000
    for size in (100_000, 300_000, 1_200_000):
        for coding, pack in CODINGS.items():
            good = pack(field(77, noise(size)))
            yield coding, f"{size} spaces", b" " * size
            yield coding, f"{size} bytes", good
            yield coding, f"{size} bytes that are no message", pack(noise(size))
            yield coding, f"{size} bytes, cut", good[:-20]
            yield coding, f"a message and {size} bytes", pack(field(77, b"abc")) + noise(size)
            for at in (2, 12, 40, 5000, len(good) // 4, len(good) // 2, len(good) * 3 // 4, len(good) - 300_000, len(good) - 200_000, len(good) - 6):
                if 0 < at < len(good):
                    yield coding, f"{len(good)} bytes, damaged at {at}", good[:at] + bytes([good[at] ^ 0x55]) + good[at + 1:]
        for head in (b"\xff\xff\xff\xff\x0f", b"\xff" * 10, b"\x80\x80\x80\x0a" + b"\0" * 8):
            yield "snappy", f"{size} bytes that announce {head[:5].hex()}", head + noise(size)
        for coding in ("gzip", "zlib", "zstd"):
            pack = CODINGS[coding]
            yield coding, f"too much, then {size} bytes", pack(zeros) + noise(size)
            yield coding, f"too much after {size} bytes", pack(noise(size) + zeros)
            yield coding, f"too much before {size} bytes", pack(zeros + noise(size))


def start(binary, port, limit, folder):
    path = os.path.join(folder, f"{port}.yaml")
    with open(path, "w") as f:
        f.write(CONFIG % (port, limit))
    p = subprocess.Popen([binary, "--config", path], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    for _ in range(200):
        try:
            socket.create_connection(("127.0.0.1", port)).close()
            return p
        except OSError:
            time.sleep(0.05)
    raise SystemExit(f"{binary} does not start")


def receive(s, got, done):
    while not done(got):
        more = s.recv(65536)
        if not more:
            break
        got += more
    return got


def ask(port, coding, body, chunked):
    """Status line, whether the connection ends, body."""
    head = "POST /v1/traces HTTP/1.1\r\nHost: x\r\nContent-Type: application/x-protobuf\r\n" + (f"Content-Encoding: {coding}\r\n" if coding else "")
    if chunked:
        message = head.encode() + b"Transfer-Encoding: chunked\r\n\r\n" + b"".join(b"%x\r\n" % len(c) + c + b"\r\n" for c in pieces(body, 50_000)) + b"0\r\n\r\n"
    else:
        message = head.encode() + b"Content-Length: %d\r\n\r\n" % len(body) + body

    def send():
        try:
            s.sendall(message)
        except OSError:
            pass

    with socket.create_connection(("127.0.0.1", port)) as s:
        s.settimeout(10)
        sender = threading.Thread(target=send)
        sender.start()
        try:
            got = receive(s, b"", lambda b: b"\r\n\r\n" in b)
            top, _, rest = got.partition(b"\r\n\r\n")
            length = re.search(rb"(?i)content-length: (\d+)", top)
            rest = receive(s, rest, lambda b: length is None or len(b) >= int(length[1]))
        except OSError as e:
            return repr(e)
        finally:
            try:
                s.shutdown(socket.SHUT_RDWR)  # wakes the sender when nobody takes the rest
            except OSError:
                pass
            sender.join()
    return top.split(b"\r\n")[0], b"connection: close" in top.lower(), rest


def main():
    p = argparse.ArgumentParser()
    p.add_argument("--go", required=True)
    p.add_argument("--blood", required=True)
    a = p.parse_args()
    n = bad = 0
    with tempfile.TemporaryDirectory() as folder:
        running = [start(binary, 34331 + i, limit, folder) for i, (limit, binary) in enumerate((x, b) for x in LIMITS for b in (a.go, a.blood))]
        try:
            for coding, name, body in bodies():
                for chunked, place in ((c, i) for c in (False, True) for i in range(len(LIMITS))):
                    n += 1
                    go, blood = (ask(34331 + 2 * place + side, coding, body, chunked) for side in (0, 1))
                    if go != blood:
                        bad += 1
                        print(f"differs: {coding or 'no coding'}, {name}, {'chunked' if chunked else 'with a length'}, limit {LIMITS[place] or 'as usual'}\n    go    {go}\n    blood {blood}")
        finally:
            for p in running:
                p.send_signal(signal.SIGTERM)
                p.wait(20)
    print(f"{n} bodies, {bad} differ")
    raise SystemExit(bad > 0)


main()
