#!/usr/bin/env python3
"""Compares the resource that both collectors detect, with a stand-in for the clouds' metadata services.

usage: python3 -I detectors.py --go OTELCORECOL --blood OTELCOL"""
import argparse
import difflib
import http.server
import json
import os
import re
import signal
import subprocess
import tempfile
import threading
import time

ANSWERS = {}


class Metadata(http.server.BaseHTTPRequestHandler):
    def do_GET(self):
        path = self.path.replace("/computeMetadata/v1/", "")
        body = ANSWERS.get(path)
        if self.path.startswith("/computeMetadata") and self.headers.get("Metadata-Flavor") != "Google":
            body = None
        if self.path.startswith("/latest/") and self.command == "GET" and self.headers.get("X-Aws-Ec2-Metadata-Token") != ANSWERS.get("/latest/api/token"):
            body = None
        self.send_response(200 if body is not None else 404)
        data = (body or "nope").encode()
        self.send_header("Content-Length", str(len(data)))
        self.send_header("Metadata-Flavor", "Google")
        if self.command == "PUT":
            self.send_header("X-Aws-Ec2-Metadata-Token-Ttl-Seconds", "300")
        self.end_headers()
        self.wfile.write(data)

    do_PUT = do_GET

    def log_message(self, *_):
        pass


SERVER = http.server.ThreadingHTTPServer(("127.0.0.1", 0), Metadata)
AT = f"127.0.0.1:{SERVER.server_port}"
GCP = {"GCE_METADATA_HOST": AT}
EC2 = {"AWS_EC2_METADATA_SERVICE_ENDPOINT": f"http://{AT}"}
ECS = {"ECS_CONTAINER_METADATA_URI_V4": f"http://{AT}/v4"}
RUN = {"project/project-id": "p", "instance/region": "projects/1/regions/r1", "instance/id": "7"}
GKE = {"project/project-id": "p", "instance/id": "7", "instance/attributes/cluster-name": "cl"}
GCE = {"project/project-id": "my-proj", "instance/id": "123", "instance/zone": "projects/9/zones/us-central1-c", "instance/machine-type": "projects/9/machineTypes/n1", "instance/name": "vm1",
       "instance/hostname": "vm1.x.internal"}
DOCUMENT = json.dumps({"region": "eu-1", "availabilityZone": "eu-1a", "accountId": "12", "instanceId": "i-1", "imageId": "ami", "instanceType": "m5"})
CONTAINER = {"DockerId": "d1", "ContainerARN": "arn:aws:ecs:eu-1:12:container/c/x", "LogDriver": "awslogs", "LogOptions": {"awslogs-group": "g", "awslogs-stream": "s", "awslogs-region": "eu-2"}}
TASK = {"Cluster": "main", "TaskARN": "arn:aws:ecs:eu-1:12:task/main/abc", "Family": "f", "Revision": "3", "AvailabilityZone": "eu-1b", "LaunchType": "FARGATE"}


def ecs(container={}, task={}):
    return {"/v4": json.dumps({**CONTAINER, **container}), "/v4/task": json.dumps({**TASK, **task})}


# name: detectors, what the metadata service knows, environment
CASES = {
    "gce": ("gcp: {}", {**GCE, "instance/attributes/created-by": "projects/9/zones/us-central1-c/instanceGroupManagers/grp"}, GCP),
    "gce regional group": ("gcp: {}", {**GCE, "instance/attributes/created-by": "projects/9/regions/us-central1/instanceGroupManagers/grp"}, GCP),
    "gce other creator": ("gcp: {}", {**GCE, "instance/attributes/created-by": "someone"}, GCP),
    "gce that knows little": ("gcp: {}", {"project/project-id": "my-proj", "instance/machine-type": "n1"}, GCP),
    "gce with an odd zone": ("gcp: {}", {**GCE, "instance/zone": "projects/9/zones/here"}, GCP),
    "gcp that knows nothing": ("gcp: {}", {}, GCP),
    "gke in a zone": ("gcp: {}", {**GKE, "instance/attributes/cluster-location": "us-east1-b"}, {**GCP, "KUBERNETES_SERVICE_HOST": "h"}),
    "gke in a region": ("gcp: {}", {**GKE, "instance/attributes/cluster-location": "us-east1"}, {**GCP, "KUBERNETES_SERVICE_HOST": "h"}),
    "gke somewhere": ("gcp: {}", {**GKE, "instance/attributes/cluster-location": "useast"}, {**GCP, "KUBERNETES_SERVICE_HOST": "h"}),
    "cloud run": ("gcp: {}", RUN, {**GCP, "FUNCTION_TARGET": "f", "K_SERVICE": "s", "K_REVISION": "r", "K_CONFIGURATION": "c"}),
    "cloud function": ("gcp: {}", RUN, {**GCP, "FUNCTION_TARGET": "f", "K_SERVICE": "s", "K_REVISION": "r"}),
    "cloud run job": ("gcp: {}", RUN, {**GCP, "CLOUD_RUN_JOB": "j", "CLOUD_RUN_EXECUTION": "e", "CLOUD_RUN_TASK_INDEX": "3"}),
    "cloud run job with an odd index": ("gcp: {}", RUN, {**GCP, "CLOUD_RUN_JOB": "j", "CLOUD_RUN_TASK_INDEX": "x"}),
    "cloud run worker pool": ("gcp: {}", RUN, {**GCP, "CLOUD_RUN_WORKER_POOL": "w", "CLOUD_RUN_REVISION": "r"}),
    "cloud run instance": ("gcp: {}", RUN, {**GCP, "CLOUD_RUN_INSTANCE": "i"}),
    "app engine flex": ("gcp: {}", {**RUN, "instance/zone": "projects/9/zones/a-b-c"}, {**GCP, "GAE_SERVICE": "s", "GAE_VERSION": "v", "GAE_INSTANCE": "i"}),
    "app engine standard": ("gcp: {}", {**RUN, "instance/zone": "projects/9/zones/a-b-c"}, {**GCP, "GAE_ENV": "standard", "GAE_SERVICE": "s", "GAE_VERSION": "v", "GAE_INSTANCE": "i"}),
    "bare metal": ("gcp: {}", {}, {**GCP, "BMS_PROJECT_ID": "1", "BMS_LOCATION": "l", "BMS_REGION": "r", "BMS_INSTANCE_ID": "3"}),
    "no kubernetes": ("aws.eks: {}", {}, {}),
    "kubernetes without secrets": ("aws.eks: {}", {}, {"KUBERNETES_SERVICE_HOST": "127.0.0.1", "KUBERNETES_SERVICE_PORT": "1"}),
    "ec2": ("aws.ec2: {}", {"/latest/api/token": "tok", "/latest/dynamic/instance-identity/document": DOCUMENT, "/latest/meta-data/hostname": "ip-1"}, EC2),
    "ec2 without a host name": ("aws.ec2: {}", {"/latest/api/token": "tok", "/latest/dynamic/instance-identity/document": DOCUMENT}, EC2),
    "ec2 without a document": ("aws.ec2: {}", {"/latest/api/token": "tok"}, EC2),
    "ec2 turned off": ("aws.ec2: {}", {"/latest/api/token": "tok", "/latest/dynamic/instance-identity/document": DOCUMENT}, {**EC2, "AWS_EC2_METADATA_DISABLED": "true"}),
    "ecs": ("aws.ecs: {}", ecs(), ECS),
    "ecs with short names": ("aws.ecs: {}", ecs({"ContainerARN": "c/x"}, {"AvailabilityZone": ""}), ECS),
    "ecs without logs": ("aws.ecs: {}", ecs({"LogDriver": "json-file"}), ECS),
    "ecs without a log group": ("aws.ecs: {}", ecs({"LogOptions": {}}), ECS),
    "ecs without a log stream": ("aws.ecs: {}", ecs({"LogOptions": {"awslogs-group": "g"}}), ECS),
    "ecs with an odd task": ("aws.ecs: {}", ecs({"ContainerARN": "x"}, {"TaskARN": "y"}), ECS),
    "old ecs": ("aws.ecs: {}", {}, {"ECS_CONTAINER_METADATA_URI": f"http://{AT}/v3"}),
    "lambda": ("aws.lambda: {}", {}, {"AWS_LAMBDA_FUNCTION_NAME": "f", "AWS_REGION": "eu", "AWS_LAMBDA_FUNCTION_VERSION": "1", "AWS_LAMBDA_LOG_STREAM_NAME": "s", "AWS_LAMBDA_LOG_GROUP_NAME": "g", "AWS_LAMBDA_FUNCTION_MEMORY_SIZE": "128"}),
    "no lambda": ("aws.lambda: {}", {}, {}),
    "two that fail": ("gcp: {}}, {aws.ecs: {}", ecs({"LogOptions": {}}), {**GCP, **ECS}),
    "host": ("host: {}", {}, {}),
    "service": ("service: {}", {}, {"OTEL_SERVICE_NAME": "envname", "OTEL_RESOURCE_ATTRIBUTES": "a=b%20c, d = e"}),
    "environment with a mistake": ("service: {}", {}, {"OTEL_RESOURCE_ATTRIBUTES": "a=b,z"}),
    "container": ("container: {}", {}, {}),
    "included and excluded": ("host: {}}, {aws.lambda: {}", {}, {"AWS_LAMBDA_FUNCTION_NAME": "f"}, "attributes: {included: [host.name, cloud.provider, faas.name], excluded: [faas.name]}"),
    "included twice": ("host: {}", {}, {}, "attributes: {included: [host.name], excluded: [host.name]}"),
}
CONFIG = """receivers: {nop: }
exporters: {nop: }
service:
  telemetry: {metrics: {level: none}, resource: {detection/development: {detectors: [{%s}]%s}}, logs: {encoding: json}}
  pipelines: {traces: {receivers: [nop], exporters: [nop]}}
"""


def run(binary, path, env):
    out = path + ".log"
    with open(out, "wb") as f:
        p = subprocess.Popen([binary, "--config", path], stdout=f, stderr=f, env={"PATH": os.environ["PATH"], "HOME": os.environ["HOME"], **env})
    end = time.time() + 20
    text = ""
    while time.time() < end and p.poll() is None and "Everything is ready" not in text:
        time.sleep(0.02)
        text = open(out).read()
    if p.poll() is None:
        p.send_signal(signal.SIGTERM)
    p.wait(20)
    lines = []
    for line in open(out).read().splitlines():
        if line.startswith("{"):
            entry = json.loads(line)
            if entry["msg"].startswith("Starting otelcorecol"):
                # The port names itself, not Go, as the language and SDK.
                lines += [f"{k} = {v}" for k, v in sorted(entry["resource"].items()) if k not in ("telemetry.sdk.language", "telemetry.sdk.version")]
        elif not re.match(r"\t|(go\.opentelemetry\.io|main|runtime|github\.com)\S*\(", line):
            lines.append(re.sub(r"^\d{4}/\d\d/\d\d \d\d:\d\d:\d\d", "TIME", line))
    text = "\n".join(lines).replace("unknown_service:" + os.path.basename(binary), "unknown_service:BINARY")
    return re.sub(r"[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}", "UUID", text).splitlines() + [f"exit code {p.returncode}"]


def main():
    p = argparse.ArgumentParser()
    p.add_argument("--go", required=True)
    p.add_argument("--blood", required=True)
    p.add_argument("--only", default="")
    a = p.parse_args()
    threading.Thread(target=SERVER.serve_forever, daemon=True).start()
    bad = n = 0
    with tempfile.TemporaryDirectory() as folder:
        path = os.path.join(folder, "config.yaml")
        for name, (detectors, answers, env, *more) in CASES.items():
            if a.only not in name:
                continue
            n += 1
            ANSWERS.clear()
            ANSWERS.update(answers)
            with open(path, "w") as f:
                f.write(CONFIG % (detectors, "".join(", " + x for x in more)))
            go, blood = run(a.go, path, env), run(a.blood, path, env)
            if go != blood:
                bad += 1
                print("differs: " + name)
                for d in list(difflib.unified_diff(go, blood, "go", "blood", lineterm="", n=0))[2:14]:
                    print("    " + d[:400])
    print(f"{n} cases, {bad} differ")
    raise SystemExit(bad > 0)


main()
