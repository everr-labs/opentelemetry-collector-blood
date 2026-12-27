"""Random collector configs drawn from the reflected schema, valid and invalid alike."""
import random

SCALARS = ["", "x", "5", 5, 0, -1, 1.5, -2.5, True, False, None, [], {}, ["a", "b"], {"a": 1}, "5s", "1h30m", "-3ms",
           "10", 300, 4294967296, "tcp", "udp", "nope", "localhost:4317", "http://localhost:4318", "unix:///tmp/s",
           "detailed", "none", "basic", "normal", "info", "debug", "items", "bytes", "requests", "gzip", "zstd", "json",
           "proto", "a,b", "${env:SET}", "${env:NUM}", "${env:UNSET}", "${env:EMPTY}", "${env:MAP}", "${env:LIST}",
           "${UNSET:-7}", "x${env:NUM}y", "$${env:NUM}", "$$", "1.2", "2020-01-02", "~", "null", "yes", "0x10", "1e3",
           "/v1/x", "v1/x", "/a%zz", "pick_first", "round_robin", "otlp", "a/b", "/x", "x/", "é", "a b", "\t", "[1, 2]"]


# Values that make sense for a setting, by its name.
GOOD = {
    "endpoint": ["localhost:1234", "0.0.0.0:4317", "[::1]:80", "${env:SET}:5", "h:${env:NUM}"],
    "traces_endpoint": ["http://h:1/x"], "metrics_endpoint": ["https://h/x"], "logs_endpoint": ["http://h:1"], "profiles_endpoint": ["http://h"],
    "traces_url_path": ["/t", "x/y"], "metrics_url_path": ["/m"], "logs_url_path": ["/v1/l"],
    "min_version": ["1.0", "1.2", ""], "max_version": ["1.3", ""], "balancer_name": ["round_robin", "pick_first"],
    "verbosity": ["basic", "normal", "detailed", None],
    "sizer": ["items", "bytes", "requests"], "encoding": ["json", "console", "proto"], "protocol": ["grpc", "http/protobuf"],
    "compression": ["gzip", "zstd", "none", ""], "archive_name": ["bundle", "a-b"], "check_interval": ["1s", "250ms"],
    "limit_mib": [100, 4000], "spike_limit_mib": [10, 0], "limit_percentage": [80], "spike_limit_percentage": [20],
    "min_size": [1, 10], "max_size": [100, 0], "send_batch_size": [10, 8192], "send_batch_max_size": [8192, 0, 100000],
    "queue_size": [1, 5000], "num_consumers": [1, 10], "transport": ["tcp"], "randomization_factor": [0, 0.5, 1], "multiplier": [1.5, 2],
    "output_paths": [["stdout"], ["stderr", "/tmp/x"]], "metadata_keys": [["a", "B"], []], "attributes_list": [None], "views": [None],
    "min_gc_interval_when_hard_limited": ["0s"], "min_gc_interval_when_soft_limited": ["10s"], "max_gc_interval_when_soft_limited": ["20s"],
    "max_gc_interval_when_hard_limited": ["10s"], "listener_middleware": [None], "ca_file": [""], "reload_interval": ["5s"],
}


class Schema:
    def __init__(self, path):
        self.types, self.components = [], []
        for line in open(path):
            line = line.rstrip("\n")
            if line.startswith("T "):
                _, _, kind, flags, elem, key, _, name = line.split(" ", 7)
                self.types.append(dict(kind=kind, flags=flags, elem=int(elem), key=int(key), name=name, fields=[]))
            elif line.startswith("F "):
                _, opts, ty, go, tag = line.split(" ", 4)
                self.types[-1]["fields"].append((opts, int(ty), go, tag))
            elif line.startswith("D "):
                _, path_, ty, *_ = line.split(" ", 3)
                if "@" not in path_ and "/" in path_ and not path_.startswith("telemetry/"):
                    self.components.append((path_, int(ty)))
            elif line.startswith("D service "):
                pass


class Gen:
    def __init__(self, schema, seed, chaos, good=False):
        self.s, self.r, self.chaos, self.good = schema, random.Random(seed), chaos, good

    def text(self, name):
        r = self.r
        pools = {
            "component.ID": ["otlp", "otlp/2", "nop", "basicauth", "zpages"],
            "configstorage.ID": ["file_storage", "file_storage/x"],
            "confignet.TransportType": ["tcp", "tcp4", "unix", "udp"],
            "otlpreceiver.SanitizedURLPath": ["/v1/x", "x", "http://h/p?q", ""],
            "request.SizerType": ["items", "bytes", "requests"],
            "configtelemetry.Level": ["none", "basic", "Normal", "DETAILED"],
            "zapcore.Level": ["debug", "info", "WARN", "error"],
            "configcompression.Type": ["gzip", "zstd", "snappy", "none", ""],
            "otlphttpexporter.EncodingType": ["json", "proto"],
        }
        return r.choice(pools.get(name, ["a", "localhost:1234", "http://h:1", "", "1.3", "x y", "${env:SET}", "5"]))

    def value(self, ty, depth=0, name=""):
        r, t = self.r, self.s.types[ty]
        if self.good and t["name"] == "configcompression.Level":
            return 6
        if self.good and name in GOOD and r.random() < 0.98:
            return r.choice(GOOD[name])
        if r.random() < self.chaos:
            return r.choice(SCALARS)
        kind = t["kind"]
        if kind in ("optional", "ptr"):
            if r.random() < 0.1:
                return None
            v = self.value(t["elem"], depth)
            if kind == "optional" and isinstance(v, dict) and r.random() < 0.15:
                v["enabled"] = r.choice([True, False] if self.good else [True, False, "true", None])
            return v
        if kind == "struct" and "T" not in t["flags"]:
            return self.struct(ty, depth)
        if "T" in t["flags"]:
            return self.text(t["name"])
        if kind == "bool":
            return r.random() < 0.5
        if t["name"] == "time.Duration":
            return r.choice(["5s", "0s", "1m", "250ms", "1h"] if self.good else ["5s", "0s", "1m", "250ms", "1h", 7, "-1s"])
        if kind.startswith("int"):
            return r.choice([0, 1, 5, 100, 8192] if self.good else [0, 1, 5, 100, 8192, -1])
        if kind.startswith("uint"):
            return r.choice([0, 1, 5, 100, 8192])
        if kind.startswith("float"):
            return r.choice([0, 0.5, 1.5, 2, -1])
        if kind == "string":
            return self.text(t["name"])
        if kind == "slice":
            return [self.value(t["elem"], depth + 1) for _ in range(r.randrange(3))]
        if kind == "map":
            key = self.s.types[t["key"]]["name"]
            keys = ["traces", "metrics", "logs", "traces/2"] if key == "pipeline.ID" else ["a", "b", "x::y", "c"]
            return {r.choice(keys): self.value(t["elem"], depth + 1) for _ in range(r.randrange(3))}
        return r.choice(SCALARS)

    def struct(self, ty, depth):
        r, out = self.r, {}
        fields, queue = [], [ty]
        while queue:
            for opts, fty, go, tag in self.s.types[queue.pop(0)]["fields"]:
                if "s" in opts:
                    queue.append(fty)
                elif "r" not in opts and tag != "-":
                    fields.append((tag, fty))
        want = 0.35 if depth < 2 else 0.25
        if depth > 9:
            want = 0
        for tag, fty in fields:
            if r.random() < want or self.good and tag in ("check_interval", "limit_mib", "endpoint"):
                out[tag] = self.value(fty, depth + 1, tag)
        if r.random() < self.chaos:
            out[r.choice(["bogus", "zzz", "enabled", "a::b"])] = r.choice(SCALARS)
        return out

    def config(self):
        r, out = self.r, {}
        ids = {}
        for path, ty in self.s.components:
            cls, name = path.split("/")
            if r.random() < 0.45:
                full = name if r.random() < 0.7 else f"{name}/{r.choice(['1', 'x', 'é', ' q'] if self.good else ['1', 'x', 'y z', ' q'])}"
                out.setdefault(cls, {})[full] = None if r.random() < 0.15 else self.value(ty)
                ids.setdefault(cls, []).append(full)
        def pick(*cls):
            if self.good and cls[0] in ("receivers", "exporters"):
                if not ids.get(cls[0]):
                    out[cls[0]] = {"nop": None}
                    ids[cls[0]] = ["nop"]
                return [r.choice(ids[cls[0]])]
            return [i for c in cls for i in ids.get(c, []) if r.random() < 0.6]

        pipes = {}
        for sig in ("traces", "metrics", "logs", "traces/2"):
            if r.random() < 0.6:
                pipes[sig] = dict(receivers=pick("receivers", "connectors"), processors=pick("processors"),
                                  exporters=pick("exporters", "connectors"))
        if self.good and not pipes:
            pipes["logs"] = dict(receivers=pick("receivers"), exporters=pick("exporters"))
        svc = {"pipelines": pipes}
        if r.random() < 0.5:
            svc["extensions"] = pick("extensions")
        if r.random() < 0.5:
            telemetry = next(i for i, t in enumerate(self.s.types) if t["name"] == "otelconftelemetry.Config")
            svc["telemetry"] = self.value(telemetry)
        out["service"] = svc
        if r.random() < self.chaos:
            out[r.choice(["bogus", "receivers", "service", "exporters"])] = r.choice(SCALARS)
        return out
