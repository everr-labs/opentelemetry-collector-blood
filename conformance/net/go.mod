module wireharness

go 1.26.0

replace go.opentelemetry.io/collector/scraper => ../../.work/wire/upstream/scraper

replace go.opentelemetry.io/collector/scraper/xscraper => ../../.work/wire/upstream/scraper/xscraper

replace go.opentelemetry.io/collector/scraper/scrapertest => ../../.work/wire/upstream/scraper/scrapertest

replace go.opentelemetry.io/collector/scraper/scraperhelper => ../../.work/wire/upstream/scraper/scraperhelper

replace go.opentelemetry.io/collector/scraper/scraperhelper/xscraperhelper => ../../.work/wire/upstream/scraper/scraperhelper/xscraperhelper

replace go.opentelemetry.io/collector/cmd/otelcorecol => ../../.work/wire/upstream/cmd/otelcorecol

replace go.opentelemetry.io/collector/cmd/mdatagen => ../../.work/wire/upstream/cmd/mdatagen

replace go.opentelemetry.io/collector/cmd/builder => ../../.work/wire/upstream/cmd/builder

replace go.opentelemetry.io/collector/cmd/schemagen => ../../.work/wire/upstream/cmd/schemagen

replace go.opentelemetry.io/collector/pipeline/xpipeline => ../../.work/wire/upstream/pipeline/xpipeline

replace go.opentelemetry.io/collector/pipeline => ../../.work/wire/upstream/pipeline

replace go.opentelemetry.io/collector => ../../.work/wire/upstream

replace go.opentelemetry.io/collector/strmatch => ../../.work/wire/upstream/strmatch

replace go.opentelemetry.io/collector/extension/zpagesextension => ../../.work/wire/upstream/extension/zpagesextension

replace go.opentelemetry.io/collector/extension => ../../.work/wire/upstream/extension

replace go.opentelemetry.io/collector/extension/extensioncapabilities => ../../.work/wire/upstream/extension/extensioncapabilities

replace go.opentelemetry.io/collector/extension/extensionmiddleware => ../../.work/wire/upstream/extension/extensionmiddleware

replace go.opentelemetry.io/collector/extension/extensionmiddleware/extensionmiddlewaretest => ../../.work/wire/upstream/extension/extensionmiddleware/extensionmiddlewaretest

replace go.opentelemetry.io/collector/extension/extensiontest => ../../.work/wire/upstream/extension/extensiontest

replace go.opentelemetry.io/collector/extension/memorylimiterextension => ../../.work/wire/upstream/extension/memorylimiterextension

replace go.opentelemetry.io/collector/extension/extensionauth => ../../.work/wire/upstream/extension/extensionauth

replace go.opentelemetry.io/collector/extension/extensionauth/extensionauthtest => ../../.work/wire/upstream/extension/extensionauth/extensionauthtest

replace go.opentelemetry.io/collector/extension/xextension => ../../.work/wire/upstream/extension/xextension

replace go.opentelemetry.io/collector/config/configgrpc => ../../.work/wire/upstream/config/configgrpc

replace go.opentelemetry.io/collector/config/configmiddleware => ../../.work/wire/upstream/config/configmiddleware

replace go.opentelemetry.io/collector/config/configauth => ../../.work/wire/upstream/config/configauth

replace go.opentelemetry.io/collector/config/confignet => ../../.work/wire/upstream/config/confignet

replace go.opentelemetry.io/collector/config/configcompression => ../../.work/wire/upstream/config/configcompression

replace go.opentelemetry.io/collector/config/confighttp => ../../.work/wire/upstream/config/confighttp

replace go.opentelemetry.io/collector/config/confighttp/xconfighttp => ../../.work/wire/upstream/config/confighttp/xconfighttp

replace go.opentelemetry.io/collector/config/configretry => ../../.work/wire/upstream/config/configretry

replace go.opentelemetry.io/collector/config/configopaque => ../../.work/wire/upstream/config/configopaque

replace go.opentelemetry.io/collector/config/configstorage => ../../.work/wire/upstream/config/configstorage

replace go.opentelemetry.io/collector/config/configtelemetry => ../../.work/wire/upstream/config/configtelemetry

replace go.opentelemetry.io/collector/config/configtls => ../../.work/wire/upstream/config/configtls

replace go.opentelemetry.io/collector/config/configoptional => ../../.work/wire/upstream/config/configoptional

replace go.opentelemetry.io/collector/processor => ../../.work/wire/upstream/processor

replace go.opentelemetry.io/collector/processor/queuebatchprocessor => ../../.work/wire/upstream/processor/queuebatchprocessor

replace go.opentelemetry.io/collector/processor/xprocessor => ../../.work/wire/upstream/processor/xprocessor

replace go.opentelemetry.io/collector/processor/memorylimiterprocessor => ../../.work/wire/upstream/processor/memorylimiterprocessor

replace go.opentelemetry.io/collector/processor/processorhelper => ../../.work/wire/upstream/processor/processorhelper

replace go.opentelemetry.io/collector/processor/processorhelper/xprocessorhelper => ../../.work/wire/upstream/processor/processorhelper/xprocessorhelper

replace go.opentelemetry.io/collector/processor/batchprocessor => ../../.work/wire/upstream/processor/batchprocessor

replace go.opentelemetry.io/collector/processor/processortest => ../../.work/wire/upstream/processor/processortest

replace go.opentelemetry.io/collector/internal/cmd/pdatagen => ../../.work/wire/upstream/internal/cmd/pdatagen

replace go.opentelemetry.io/collector/internal/fanoutconsumer => ../../.work/wire/upstream/internal/fanoutconsumer

replace go.opentelemetry.io/collector/internal/sharedcomponent => ../../.work/wire/upstream/internal/sharedcomponent

replace go.opentelemetry.io/collector/internal/componentalias => ../../.work/wire/upstream/internal/componentalias

replace go.opentelemetry.io/collector/internal/telemetry => ../../.work/wire/upstream/internal/telemetry

replace go.opentelemetry.io/collector/internal/memorylimiter => ../../.work/wire/upstream/internal/memorylimiter

replace go.opentelemetry.io/collector/internal/e2e => ../../.work/wire/upstream/internal/e2e

replace go.opentelemetry.io/collector/internal/schemagen => ../../.work/wire/upstream/internal/schemagen

replace go.opentelemetry.io/collector/internal/testutil => ../../.work/wire/upstream/internal/testutil

replace go.opentelemetry.io/collector/internal/statusutil => ../../.work/wire/upstream/internal/statusutil

replace go.opentelemetry.io/collector/component => ../../.work/wire/upstream/component

replace go.opentelemetry.io/collector/component/componentstatus => ../../.work/wire/upstream/component/componentstatus

replace go.opentelemetry.io/collector/component/componenttest => ../../.work/wire/upstream/component/componenttest

replace go.opentelemetry.io/collector/otelcol => ../../.work/wire/upstream/otelcol

replace go.opentelemetry.io/collector/otelcol/otelcoltest => ../../.work/wire/upstream/otelcol/otelcoltest

replace go.opentelemetry.io/collector/pdata => ../../.work/wire/upstream/pdata

replace go.opentelemetry.io/collector/pdata/xpdata => ../../.work/wire/upstream/pdata/xpdata

replace go.opentelemetry.io/collector/pdata/pprofile => ../../.work/wire/upstream/pdata/pprofile

replace go.opentelemetry.io/collector/confmap => ../../.work/wire/upstream/confmap

replace go.opentelemetry.io/collector/confmap/internal/e2e => ../../.work/wire/upstream/confmap/internal/e2e

replace go.opentelemetry.io/collector/confmap/provider/httpsprovider => ../../.work/wire/upstream/confmap/provider/httpsprovider

replace go.opentelemetry.io/collector/confmap/provider/fileprovider => ../../.work/wire/upstream/confmap/provider/fileprovider

replace go.opentelemetry.io/collector/confmap/provider/yamlprovider => ../../.work/wire/upstream/confmap/provider/yamlprovider

replace go.opentelemetry.io/collector/confmap/provider/envprovider => ../../.work/wire/upstream/confmap/provider/envprovider

replace go.opentelemetry.io/collector/confmap/provider/httpprovider => ../../.work/wire/upstream/confmap/provider/httpprovider

replace go.opentelemetry.io/collector/confmap/xconfmap => ../../.work/wire/upstream/confmap/xconfmap

replace go.opentelemetry.io/collector/receiver/otlpreceiver => ../../.work/wire/upstream/receiver/otlpreceiver

replace go.opentelemetry.io/collector/receiver => ../../.work/wire/upstream/receiver

replace go.opentelemetry.io/collector/receiver/receivertest => ../../.work/wire/upstream/receiver/receivertest

replace go.opentelemetry.io/collector/receiver/receiverhelper => ../../.work/wire/upstream/receiver/receiverhelper

replace go.opentelemetry.io/collector/receiver/receiverhelper/xreceiverhelper => ../../.work/wire/upstream/receiver/receiverhelper/xreceiverhelper

replace go.opentelemetry.io/collector/receiver/xreceiver => ../../.work/wire/upstream/receiver/xreceiver

replace go.opentelemetry.io/collector/receiver/nopreceiver => ../../.work/wire/upstream/receiver/nopreceiver

replace go.opentelemetry.io/collector/connector/connectortest => ../../.work/wire/upstream/connector/connectortest

replace go.opentelemetry.io/collector/connector => ../../.work/wire/upstream/connector

replace go.opentelemetry.io/collector/connector/xconnector => ../../.work/wire/upstream/connector/xconnector

replace go.opentelemetry.io/collector/connector/forwardconnector => ../../.work/wire/upstream/connector/forwardconnector

replace go.opentelemetry.io/collector/exporter => ../../.work/wire/upstream/exporter

replace go.opentelemetry.io/collector/exporter/exporterhelper => ../../.work/wire/upstream/exporter/exporterhelper

replace go.opentelemetry.io/collector/exporter/exporterhelper/xexporterhelper => ../../.work/wire/upstream/exporter/exporterhelper/xexporterhelper

replace go.opentelemetry.io/collector/exporter/otlphttpexporter => ../../.work/wire/upstream/exporter/otlphttpexporter

replace go.opentelemetry.io/collector/exporter/otlpexporter => ../../.work/wire/upstream/exporter/otlpexporter

replace go.opentelemetry.io/collector/exporter/debugexporter => ../../.work/wire/upstream/exporter/debugexporter

replace go.opentelemetry.io/collector/exporter/nopexporter => ../../.work/wire/upstream/exporter/nopexporter

replace go.opentelemetry.io/collector/exporter/xexporter => ../../.work/wire/upstream/exporter/xexporter

replace go.opentelemetry.io/collector/exporter/exportertest => ../../.work/wire/upstream/exporter/exportertest

replace go.opentelemetry.io/collector/consumer => ../../.work/wire/upstream/consumer

replace go.opentelemetry.io/collector/consumer/consumertest => ../../.work/wire/upstream/consumer/consumertest

replace go.opentelemetry.io/collector/consumer/consumererror => ../../.work/wire/upstream/consumer/consumererror

replace go.opentelemetry.io/collector/consumer/consumererror/xconsumererror => ../../.work/wire/upstream/consumer/consumererror/xconsumererror

replace go.opentelemetry.io/collector/consumer/xconsumer => ../../.work/wire/upstream/consumer/xconsumer

replace go.opentelemetry.io/collector/filter => ../../.work/wire/upstream/filter

replace go.opentelemetry.io/collector/service => ../../.work/wire/upstream/service

replace go.opentelemetry.io/collector/service/telemetry/telemetrytest => ../../.work/wire/upstream/service/telemetry/telemetrytest

replace go.opentelemetry.io/collector/service/hostcapabilities => ../../.work/wire/upstream/service/hostcapabilities

replace go.opentelemetry.io/collector/featuregate => ../../.work/wire/upstream/featuregate

replace go.opentelemetry.io/collector/client => ../../.work/wire/upstream/client

require (
	github.com/golang/snappy v1.0.0
	github.com/klauspost/compress v1.21.0
	github.com/pierrec/lz4/v4 v4.2.0
	go.opentelemetry.io/collector/component/componenttest v0.167.0
	go.opentelemetry.io/collector/config/configcompression v1.73.0
	go.opentelemetry.io/collector/config/configgrpc v0.0.0-00010101000000-000000000000
	go.opentelemetry.io/collector/config/confighttp v0.0.0-00010101000000-000000000000
	go.opentelemetry.io/collector/config/confignet v1.73.0
	go.opentelemetry.io/collector/config/configopaque v1.73.0
	go.opentelemetry.io/collector/config/configoptional v1.73.0
	go.opentelemetry.io/collector/config/configtls v1.73.0
	golang.org/x/net v0.65.0
	google.golang.org/genproto/googleapis/rpc v0.0.0-20261221170044-6871568f69e5
	google.golang.org/grpc v1.86.0
	google.golang.org/protobuf v1.36.12
)

require (
	github.com/Microsoft/go-winio v0.6.4 // indirect
	github.com/cespare/xxhash/v2 v2.3.0 // indirect
	github.com/felixge/httpsnoop v1.1.0 // indirect
	github.com/foxboron/go-tpm-keyfiles v0.0.0-20260902202739-8c9c2d1005f4 // indirect
	github.com/go-logr/logr v1.4.4 // indirect
	github.com/go-logr/stdr v1.2.2 // indirect
	github.com/go-viper/mapstructure/v2 v2.5.0 // indirect
	github.com/gobwas/glob v1.1.0 // indirect
	github.com/google/go-tpm v0.9.9-0.20260124013517-8f8f42cba0de // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/hashicorp/go-version v1.9.0 // indirect
	github.com/json-iterator/go v1.1.12 // indirect
	github.com/knadh/koanf/maps v0.1.3 // indirect
	github.com/knadh/koanf/providers/confmap v1.0.1 // indirect
	github.com/knadh/koanf/v2 v2.4.1 // indirect
	github.com/mdlayher/socket v0.8.0 // indirect
	github.com/mdlayher/vsock v1.4.0 // indirect
	github.com/mitchellh/copystructure v1.2.0 // indirect
	github.com/mitchellh/reflectwalk v1.0.2 // indirect
	github.com/modern-go/concurrent v0.0.0-20180306012644-bacd9c7ef1dd // indirect
	github.com/modern-go/reflect2 v1.0.3-0.20250322232337-35a7c28c31ee // indirect
	github.com/rs/cors v1.11.1 // indirect
	go.opentelemetry.io/auto/sdk v1.2.2 // indirect
	go.opentelemetry.io/collector/client v1.73.0 // indirect
	go.opentelemetry.io/collector/component v1.73.0 // indirect
	go.opentelemetry.io/collector/config/configauth v1.73.0 // indirect
	go.opentelemetry.io/collector/config/configmiddleware v1.73.0 // indirect
	go.opentelemetry.io/collector/confmap v1.73.0 // indirect
	go.opentelemetry.io/collector/extension/extensionauth v1.73.0 // indirect
	go.opentelemetry.io/collector/extension/extensionmiddleware v0.167.0 // indirect
	go.opentelemetry.io/collector/featuregate v1.73.0 // indirect
	go.opentelemetry.io/collector/pdata v1.73.0 // indirect
	go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc v0.72.0 // indirect
	go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp v0.72.0 // indirect
	go.opentelemetry.io/otel v1.48.0 // indirect
	go.opentelemetry.io/otel/log v1.48.0 // indirect
	go.opentelemetry.io/otel/metric v1.48.0 // indirect
	go.opentelemetry.io/otel/sdk v1.48.0 // indirect
	go.opentelemetry.io/otel/sdk/metric v1.48.0 // indirect
	go.opentelemetry.io/otel/trace v1.48.0 // indirect
	go.uber.org/multierr v1.11.0 // indirect
	go.uber.org/zap v1.28.0 // indirect
	go.yaml.in/yaml/v4 v4.0.0 // indirect
	golang.org/x/crypto v0.61.0 // indirect
	golang.org/x/sync v0.25.0 // indirect
	golang.org/x/sys v0.51.0 // indirect
	golang.org/x/text v0.45.0 // indirect
)

replace cloud.google.com/go/compute/metadata => cloud.google.com/go/compute/metadata v0.10.0

replace github.com/Microsoft/go-winio => github.com/Microsoft/go-winio v0.6.4

replace github.com/cespare/xxhash/v2 => github.com/cespare/xxhash/v2 v2.3.0

replace github.com/davecgh/go-spew => github.com/davecgh/go-spew v1.1.2-0.20180830191138-d8f796af33cc

replace github.com/felixge/httpsnoop => github.com/felixge/httpsnoop v1.1.0

replace github.com/foxboron/go-tpm-keyfiles => github.com/foxboron/go-tpm-keyfiles v0.0.0-20260902202739-8c9c2d1005f4

replace github.com/go-logr/logr => github.com/go-logr/logr v1.4.4

replace github.com/go-logr/stdr => github.com/go-logr/stdr v1.2.2

replace github.com/go-viper/mapstructure/v2 => github.com/go-viper/mapstructure/v2 v2.5.0

replace github.com/gobwas/glob => github.com/gobwas/glob v1.1.0

replace github.com/golang/snappy => github.com/golang/snappy v1.0.0

replace github.com/google/go-tpm => github.com/google/go-tpm v0.9.9-0.20260124013517-8f8f42cba0de

replace github.com/google/uuid => github.com/google/uuid v1.6.0

replace github.com/hashicorp/go-version => github.com/hashicorp/go-version v1.9.0

replace github.com/json-iterator/go => github.com/json-iterator/go v1.1.12

replace github.com/klauspost/compress => github.com/klauspost/compress v1.20.5

replace github.com/knadh/koanf/maps => github.com/knadh/koanf/maps v0.1.3

replace github.com/knadh/koanf/providers/confmap => github.com/knadh/koanf/providers/confmap v1.0.1

replace github.com/knadh/koanf/v2 => github.com/knadh/koanf/v2 v2.4.1

replace github.com/mdlayher/socket => github.com/mdlayher/socket v0.8.0

replace github.com/mdlayher/vsock => github.com/mdlayher/vsock v1.4.0

replace github.com/mitchellh/copystructure => github.com/mitchellh/copystructure v1.2.0

replace github.com/mitchellh/reflectwalk => github.com/mitchellh/reflectwalk v1.0.2

replace github.com/modern-go/concurrent => github.com/modern-go/concurrent v0.0.0-20180306012644-bacd9c7ef1dd

replace github.com/modern-go/reflect2 => github.com/modern-go/reflect2 v1.0.3-0.20250322232337-35a7c28c31ee

replace github.com/pierrec/lz4/v4 => github.com/pierrec/lz4/v4 v4.1.35

replace github.com/rs/cors => github.com/rs/cors v1.11.1

replace github.com/stretchr/testify => github.com/stretchr/testify v1.12.1

replace go.opentelemetry.io/auto/sdk => go.opentelemetry.io/auto/sdk v1.2.2

replace go.opentelemetry.io/contrib/detectors/gcp => go.opentelemetry.io/contrib/detectors/gcp v1.48.0

replace go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc => go.opentelemetry.io/contrib/instrumentation/google.golang.org/grpc/otelgrpc v0.72.0

replace go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp => go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp v0.72.0

replace go.opentelemetry.io/otel => go.opentelemetry.io/otel v1.48.0

replace go.opentelemetry.io/otel/log => go.opentelemetry.io/otel/log v1.48.0

replace go.opentelemetry.io/otel/metric => go.opentelemetry.io/otel/metric v1.48.0

replace go.opentelemetry.io/otel/sdk => go.opentelemetry.io/otel/sdk v1.48.0

replace go.opentelemetry.io/otel/sdk/metric => go.opentelemetry.io/otel/sdk/metric v1.48.0

replace go.opentelemetry.io/otel/trace => go.opentelemetry.io/otel/trace v1.48.0

replace go.opentelemetry.io/proto/slim/otlp => go.opentelemetry.io/proto/slim/otlp v1.11.1

replace go.uber.org/multierr => go.uber.org/multierr v1.11.0

replace go.uber.org/zap => go.uber.org/zap v1.28.0

replace go.yaml.in/yaml/v3 => go.yaml.in/yaml/v3 v3.0.6

replace go.yaml.in/yaml/v4 => go.yaml.in/yaml/v4 v4.0.0

replace golang.org/x/crypto => golang.org/x/crypto v0.60.0

replace golang.org/x/net => golang.org/x/net v0.64.0

replace golang.org/x/oauth2 => golang.org/x/oauth2 v0.38.0

replace golang.org/x/sync => golang.org/x/sync v0.25.0

replace golang.org/x/sys => golang.org/x/sys v0.50.0

replace golang.org/x/term => golang.org/x/term v0.48.0

replace golang.org/x/text => golang.org/x/text v0.44.0

replace gonum.org/v1/gonum => gonum.org/v1/gonum v0.17.0

replace google.golang.org/genproto/googleapis/api => google.golang.org/genproto/googleapis/api v0.0.0-20261202194610-22e8acf14972

replace google.golang.org/genproto/googleapis/rpc => google.golang.org/genproto/googleapis/rpc v0.0.0-20261202194610-22e8acf14972

replace google.golang.org/grpc => google.golang.org/grpc v1.85.0

replace google.golang.org/protobuf => google.golang.org/protobuf v1.36.12
