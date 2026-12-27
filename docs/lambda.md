# Run the collector as a sidecar in AWS Lambda

`tools/lambda.sh` builds a Lambda layer for arm64 and one for x86_64. A layer holds the collector as an
external extension: a second process next to your function. Your function sends OTLP to `localhost`, gets
its answer at once, and the collector sends the telemetry on.

The layers have not run in AWS yet. [How this was checked](#how-this-was-checked) says what they did run in.

## Build the layers

You need Blood 0.0.25, `python3` and `openssl`, on macOS or Linux.

```sh
tools/lambda.sh
```

The script leaves `.work/lambda/otelcol-layer-arm64.zip` and `.work/lambda/otelcol-layer-x86_64.zip`,
about 4 MB each. The program in them is static, so one layer fits every runtime, Amazon Linux 2 and 2023.
After 200 invocations under AWS's emulator on arm64 it used 7 MB of memory with the default configuration, and
11 MB with an exporter that uses TLS.

OpenSSL and musl come from Alpine's current packages. The script checks their signature. To get a security
fix in OpenSSL, run the script again and publish the new layer.

## Add a layer to a function

1. Publish the layer for the architecture of your function.

   ```sh
   aws lambda publish-layer-version --layer-name otelcol \
     --zip-file fileb://.work/lambda/otelcol-layer-arm64.zip --compatible-architectures arm64
   ```

2. Put your configuration into the function's package, for example as `collector.yaml`.

3. Attach the layer and name the configuration. Both options replace what the function has, so list its
   other layers and variables too.

   ```sh
   aws lambda update-function-configuration --function-name FUNCTION \
     --layers LAYER_VERSION_ARN \
     --environment 'Variables={OPENTELEMETRY_COLLECTOR_CONFIG_URI=/var/task/collector.yaml,OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:4318}'
   ```

4. Have the function flush its OpenTelemetry SDK before the handler returns. The collector cannot send
   what it has not been given.

If your function is a container image, unpack the zip into `/opt` of the image instead.

`OPENTELEMETRY_COLLECTOR_CONFIG_URI` takes one path or one `file:`, `env:`, `yaml:`, `http:` or `https:`
URI. Without it the collector uses `/opt/collector-config/config.yaml` from the layer, which writes all
telemetry to the function's log. If the configuration is wrong, the function does not start, and its log
says why.

## A configuration for Lambda

```yaml
receivers:
  otlp:
    protocols:
      grpc: {endpoint: localhost:4317}
      http: {endpoint: localhost:4318}
exporters:
  otlp_http:
    endpoint: https://otlp.example.com
    headers: {authorization: "Bearer ${env:OTLP_TOKEN}"}
    timeout: 2s
service:
  telemetry:
    logs: {level: warn}
    metrics: {level: none}
  pipelines:
    traces: {receivers: [otlp], exporters: [otlp_http]}
    metrics: {receivers: [otlp], exporters: [otlp_http]}
    logs: {receivers: [otlp], exporters: [otlp_http]}
```

- **Set `timeout`.** When the backend does not answer, this is how long an invocation is held up and billed.
  The default is 30 seconds for `otlp_http` and 5 seconds for `otlp_grpc`.
- **Leave `sending_queue` on.** It is on by default, and it is what lets your function go on at once.
- **Add `batch` only for functions that run often.** Without it, each invocation sends its own telemetry
  before it ends. With it, telemetry waits for the batch's `timeout`, also while Lambda has frozen the
  environment. It then leaves in the next invocation, or when Lambda shuts the environment down, which can be
  minutes later. You pay for fewer exports, and you see the telemetry later. The `queue_batch` processor and
  `sending_queue::batch` do the same.

## What happens when Lambda freezes the environment

Lambda freezes all processes once the function and every extension have asked for the next event. A transfer
that is under way at that moment breaks. The collector therefore asks for the next event only when these are
true:

1. Lambda has said that the function has ended. This comes from the Telemetry API. The collector asks for
   delivery within 25 ms, the shortest time Lambda allows.
2. Nothing is on its way: no request in a queue, no export without an answer.

From then until the next event, no retry and no `batch` timeout starts a new transfer. The caller of the
function has its response before the collector waits. The wait counts as billed duration.

| What happens | What the collector does |
|---|---|
| An export fails and will be retried | It does not wait for the retry. The telemetry stays in memory, and the retry comes in a later invocation. |
| The backend does not answer | It waits for the exporter's `timeout`, and at most until 100 ms before the function's deadline. |
| Lambda shuts the environment down | It sends what it still has. Lambda allows 2 seconds for that. What is left then is lost, and the log says so. |
| Lambda Managed Instances | It runs all the time, because these environments are not frozen. |
| There is no Telemetry API, as in AWS's emulator | It asks for the next event at once and writes a warning. |

## Differences from the OpenTelemetry Lambda layer

The variable and the path of the default configuration are those of
[opentelemetry-lambda](https://github.com/open-telemetry/opentelemetry-lambda/tree/main/collector). These
things differ:

- Only the components of the core distribution exist. Remove `resourcedetection`, `telemetryapi`, `coldstart`,
  `sigv4auth` and other components of that layer from your file.
- There is no `decouple` processor, and you do not need one. Remove it from your file.
- That layer turns every sending queue off. This one leaves your setting as it is.

## How this was checked

`conformance/lambda/run.py` plays Lambda's Extensions API and Telemetry API, the function, and a backend. It
stops the collector with SIGSTOP whenever Lambda would freeze it, and it fails when a transfer is cut or
telemetry is missing or doubled. The Go extension of opentelemetry-lambda ran against it first, to check the
test itself. `conformance/lambda/run.sh` runs the same cases with the program of the layers on Linux, for both
architectures, and starts the layers in AWS's own images under AWS's emulator.

Not checked:

- Lambda itself.
- Telemetry that a function with provisioned concurrency sends while it initializes. The freeze that follows can
  cut that transfer. The collector then sends it again in the first invocation.
- SnapStart. Environments restored from one snapshot may start with the same state of OpenSSL's random number
  generator, so do not use the layer with SnapStart.
- A build on a Linux machine.
