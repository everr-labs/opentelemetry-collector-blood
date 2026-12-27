// Written by gen/gen.py from the collector's pdata/internal/generated_*.go. Do not edit.

package main

const (
	kMSG = iota + 1
	kSTR
	kBYTES
	kID16
	kID8
	kIDP
	kFIX64
	kSFIX64
	kDOUBLE
	kFIX32
	kU64
	kI64
	kU32
	kI32
	kENUM
	kBOOL
	kSINT32
)

const (
	mAnyValue                             = 0
	mArrayValue                           = 1
	mKeyValueList                         = 2
	mKeyValue                             = 3
	mExportTraceServiceRequest            = 4
	mExportMetricsServiceRequest          = 5
	mExportLogsServiceRequest             = 6
	mExportProfilesServiceRequest         = 7
	mEntityRef                            = 8
	mExemplar                             = 9
	mExponentialHistogram                 = 10
	mExponentialHistogramDataPoint        = 11
	mExponentialHistogramDataPointBuckets = 12
	mExportLogsPartialSuccess             = 13
	mExportLogsServiceResponse            = 14
	mExportMetricsPartialSuccess          = 15
	mExportMetricsServiceResponse         = 16
	mExportProfilesPartialSuccess         = 17
	mExportProfilesServiceResponse        = 18
	mExportTracePartialSuccess            = 19
	mExportTraceServiceResponse           = 20
	mFunction                             = 21
	mGauge                                = 22
	mHistogram                            = 23
	mHistogramDataPoint                   = 24
	mInstrumentationScope                 = 25
	mKeyValueAndUnit                      = 26
	mLine                                 = 27
	mLink                                 = 28
	mLocation                             = 29
	mLogRecord                            = 30
	mMapping                              = 31
	mMetric                               = 32
	mNumberDataPoint                      = 33
	mProfile                              = 34
	mProfilesDictionary                   = 35
	mResource                             = 36
	mResourceLogs                         = 37
	mResourceMetrics                      = 38
	mResourceProfiles                     = 39
	mResourceSpans                        = 40
	mSample                               = 41
	mScopeLogs                            = 42
	mScopeMetrics                         = 43
	mScopeProfiles                        = 44
	mScopeSpans                           = 45
	mSpan                                 = 46
	mSpanEvent                            = 47
	mSpanLink                             = 48
	mStack                                = 49
	mStatus                               = 50
	mSum                                  = 51
	mSummary                              = 52
	mSummaryDataPoint                     = 53
	mSummaryDataPointValueAtQuantile      = 54
	mValueType                            = 55
)

var schema = [][]fld{
	{ // AnyValue
		{num: 8, wire: 0, kind: kI32, rep: false, always: false, oneof: true, child: 0, order: 1, name: "StringValueStrindex", json: "stringValueStrindex", alt: "string_value_strindex"},
		{num: 7, wire: 2, kind: kBYTES, rep: false, always: false, oneof: true, child: 0, order: 1, name: "BytesValue", json: "bytesValue", alt: "bytes_value"},
		{num: 6, wire: 2, kind: kMSG, rep: false, always: false, oneof: true, child: 2, order: 1, name: "KvlistValue", json: "kvlistValue", alt: "kvlist_value"},
		{num: 5, wire: 2, kind: kMSG, rep: false, always: false, oneof: true, child: 1, order: 1, name: "ArrayValue", json: "arrayValue", alt: "array_value"},
		{num: 4, wire: 1, kind: kDOUBLE, rep: false, always: false, oneof: true, child: 0, order: 1, name: "DoubleValue", json: "doubleValue", alt: "double_value"},
		{num: 3, wire: 0, kind: kI64, rep: false, always: false, oneof: true, child: 0, order: 1, name: "IntValue", json: "intValue", alt: "int_value"},
		{num: 2, wire: 0, kind: kBOOL, rep: false, always: false, oneof: true, child: 0, order: 1, name: "BoolValue", json: "boolValue", alt: "bool_value"},
		{num: 1, wire: 2, kind: kSTR, rep: false, always: false, oneof: true, child: 0, order: 1, name: "StringValue", json: "stringValue", alt: "string_value"},
	},
	{ // ArrayValue
		{num: 1, wire: 2, kind: kMSG, rep: true, always: false, oneof: false, child: 0, order: 1, name: "Values", json: "values", alt: "values"},
	},
	{ // KeyValueList
		{num: 1, wire: 2, kind: kMSG, rep: true, always: false, oneof: false, child: 3, order: 1, name: "Values", json: "values", alt: "values"},
	},
	{ // KeyValue
		{num: 3, wire: 0, kind: kI32, rep: false, always: false, oneof: false, child: 0, order: 1, name: "KeyStrindex", json: "keyStrindex", alt: "key_strindex"},
		{num: 2, wire: 2, kind: kMSG, rep: false, always: true, oneof: false, child: 0, order: 2, name: "Value", json: "value", alt: "value"},
		{num: 1, wire: 2, kind: kSTR, rep: false, always: false, oneof: false, child: 0, order: 3, name: "Key", json: "key", alt: "key"},
	},
	{ // ExportTraceServiceRequest
		{num: 1, wire: 2, kind: kMSG, rep: true, always: false, oneof: false, child: 40, order: 1, name: "ResourceSpans", json: "resourceSpans", alt: "resource_spans"},
	},
	{ // ExportMetricsServiceRequest
		{num: 1, wire: 2, kind: kMSG, rep: true, always: false, oneof: false, child: 38, order: 1, name: "ResourceMetrics", json: "resourceMetrics", alt: "resource_metrics"},
	},
	{ // ExportLogsServiceRequest
		{num: 1, wire: 2, kind: kMSG, rep: true, always: false, oneof: false, child: 37, order: 1, name: "ResourceLogs", json: "resourceLogs", alt: "resource_logs"},
	},
	{ // ExportProfilesServiceRequest
		{num: 2, wire: 2, kind: kMSG, rep: false, always: true, oneof: false, child: 35, order: 1, name: "Dictionary", json: "dictionary", alt: "dictionary"},
		{num: 1, wire: 2, kind: kMSG, rep: true, always: false, oneof: false, child: 39, order: 2, name: "ResourceProfiles", json: "resourceProfiles", alt: "resource_profiles"},
	},
	{ // EntityRef
		{num: 4, wire: 2, kind: kSTR, rep: true, always: false, oneof: false, child: 0, order: 1, name: "DescriptionKeys", json: "descriptionKeys", alt: "description_keys"},
		{num: 3, wire: 2, kind: kSTR, rep: true, always: false, oneof: false, child: 0, order: 2, name: "IdKeys", json: "idKeys", alt: "id_keys"},
		{num: 2, wire: 2, kind: kSTR, rep: false, always: false, oneof: false, child: 0, order: 3, name: "Type", json: "type", alt: "type"},
		{num: 1, wire: 2, kind: kSTR, rep: false, always: false, oneof: false, child: 0, order: 4, name: "SchemaUrl", json: "schemaUrl", alt: "schema_url"},
	},
	{ // Exemplar
		{num: 4, wire: 2, kind: kID8, rep: false, always: true, oneof: false, child: 0, order: 1, name: "SpanId", json: "spanId", alt: "span_id"},
		{num: 5, wire: 2, kind: kID16, rep: false, always: true, oneof: false, child: 0, order: 2, name: "TraceId", json: "traceId", alt: "trace_id"},
		{num: 6, wire: 1, kind: kSFIX64, rep: false, always: false, oneof: true, child: 0, order: 3, name: "AsInt", json: "asInt", alt: "as_int"},
		{num: 3, wire: 1, kind: kDOUBLE, rep: false, always: false, oneof: true, child: 0, order: 3, name: "AsDouble", json: "asDouble", alt: "as_double"},
		{num: 2, wire: 1, kind: kFIX64, rep: false, always: false, oneof: false, child: 0, order: 4, name: "TimeUnixNano", json: "timeUnixNano", alt: "time_unix_nano"},
		{num: 7, wire: 2, kind: kMSG, rep: true, always: false, oneof: false, child: 3, order: 5, name: "FilteredAttributes", json: "filteredAttributes", alt: "filtered_attributes"},
	},
	{ // ExponentialHistogram
		{num: 2, wire: 0, kind: kENUM, rep: false, always: false, oneof: false, child: 0, order: 1, name: "AggregationTemporality", json: "aggregationTemporality", alt: "aggregation_temporality"},
		{num: 1, wire: 2, kind: kMSG, rep: true, always: false, oneof: false, child: 11, order: 2, name: "DataPoints", json: "dataPoints", alt: "data_points"},
	},
	{ // ExponentialHistogramDataPoint
		{num: 14, wire: 1, kind: kDOUBLE, rep: false, always: false, oneof: false, child: 0, order: 1, name: "ZeroThreshold", json: "zeroThreshold", alt: "zero_threshold"},
		{num: 13, wire: 1, kind: kDOUBLE, rep: false, always: false, oneof: false, child: 0, order: 2, name: "Max", json: "max", alt: "max"},
		{num: 12, wire: 1, kind: kDOUBLE, rep: false, always: false, oneof: false, child: 0, order: 3, name: "Min", json: "min", alt: "min"},
		{num: 11, wire: 2, kind: kMSG, rep: true, always: false, oneof: false, child: 9, order: 4, name: "Exemplars", json: "exemplars", alt: "exemplars"},
		{num: 10, wire: 0, kind: kU32, rep: false, always: false, oneof: false, child: 0, order: 5, name: "Flags", json: "flags", alt: "flags"},
		{num: 9, wire: 2, kind: kMSG, rep: false, always: true, oneof: false, child: 12, order: 6, name: "Negative", json: "negative", alt: "negative"},
		{num: 8, wire: 2, kind: kMSG, rep: false, always: true, oneof: false, child: 12, order: 7, name: "Positive", json: "positive", alt: "positive"},
		{num: 7, wire: 1, kind: kFIX64, rep: false, always: false, oneof: false, child: 0, order: 8, name: "ZeroCount", json: "zeroCount", alt: "zero_count"},
		{num: 6, wire: 0, kind: kSINT32, rep: false, always: false, oneof: false, child: 0, order: 9, name: "Scale", json: "scale", alt: "scale"},
		{num: 5, wire: 1, kind: kDOUBLE, rep: false, always: false, oneof: false, child: 0, order: 10, name: "Sum", json: "sum", alt: "sum"},
		{num: 4, wire: 1, kind: kFIX64, rep: false, always: false, oneof: false, child: 0, order: 11, name: "Count", json: "count", alt: "count"},
		{num: 3, wire: 1, kind: kFIX64, rep: false, always: false, oneof: false, child: 0, order: 12, name: "TimeUnixNano", json: "timeUnixNano", alt: "time_unix_nano"},
		{num: 2, wire: 1, kind: kFIX64, rep: false, always: false, oneof: false, child: 0, order: 13, name: "StartTimeUnixNano", json: "startTimeUnixNano", alt: "start_time_unix_nano"},
		{num: 1, wire: 2, kind: kMSG, rep: true, always: false, oneof: false, child: 3, order: 14, name: "Attributes", json: "attributes", alt: "attributes"},
	},
	{ // ExponentialHistogramDataPointBuckets
		{num: 2, wire: 0, kind: kU64, rep: true, always: false, oneof: false, child: 0, order: 1, name: "BucketCounts", json: "bucketCounts", alt: "bucket_counts"},
		{num: 1, wire: 0, kind: kSINT32, rep: false, always: false, oneof: false, child: 0, order: 2, name: "Offset", json: "offset", alt: "offset"},
	},
	{ // ExportLogsPartialSuccess
		{num: 2, wire: 2, kind: kSTR, rep: false, always: false, oneof: false, child: 0, order: 1, name: "ErrorMessage", json: "errorMessage", alt: "error_message"},
		{num: 1, wire: 0, kind: kI64, rep: false, always: false, oneof: false, child: 0, order: 2, name: "RejectedLogRecords", json: "rejectedLogRecords", alt: "rejected_log_records"},
	},
	{ // ExportLogsServiceResponse
		{num: 1, wire: 2, kind: kMSG, rep: false, always: true, oneof: false, child: 13, order: 1, name: "PartialSuccess", json: "partialSuccess", alt: "partial_success"},
	},
	{ // ExportMetricsPartialSuccess
		{num: 2, wire: 2, kind: kSTR, rep: false, always: false, oneof: false, child: 0, order: 1, name: "ErrorMessage", json: "errorMessage", alt: "error_message"},
		{num: 1, wire: 0, kind: kI64, rep: false, always: false, oneof: false, child: 0, order: 2, name: "RejectedDataPoints", json: "rejectedDataPoints", alt: "rejected_data_points"},
	},
	{ // ExportMetricsServiceResponse
		{num: 1, wire: 2, kind: kMSG, rep: false, always: true, oneof: false, child: 15, order: 1, name: "PartialSuccess", json: "partialSuccess", alt: "partial_success"},
	},
	{ // ExportProfilesPartialSuccess
		{num: 2, wire: 2, kind: kSTR, rep: false, always: false, oneof: false, child: 0, order: 1, name: "ErrorMessage", json: "errorMessage", alt: "error_message"},
		{num: 1, wire: 0, kind: kI64, rep: false, always: false, oneof: false, child: 0, order: 2, name: "RejectedProfiles", json: "rejectedProfiles", alt: "rejected_profiles"},
	},
	{ // ExportProfilesServiceResponse
		{num: 1, wire: 2, kind: kMSG, rep: false, always: true, oneof: false, child: 17, order: 1, name: "PartialSuccess", json: "partialSuccess", alt: "partial_success"},
	},
	{ // ExportTracePartialSuccess
		{num: 2, wire: 2, kind: kSTR, rep: false, always: false, oneof: false, child: 0, order: 1, name: "ErrorMessage", json: "errorMessage", alt: "error_message"},
		{num: 1, wire: 0, kind: kI64, rep: false, always: false, oneof: false, child: 0, order: 2, name: "RejectedSpans", json: "rejectedSpans", alt: "rejected_spans"},
	},
	{ // ExportTraceServiceResponse
		{num: 1, wire: 2, kind: kMSG, rep: false, always: true, oneof: false, child: 19, order: 1, name: "PartialSuccess", json: "partialSuccess", alt: "partial_success"},
	},
	{ // Function
		{num: 4, wire: 0, kind: kI64, rep: false, always: false, oneof: false, child: 0, order: 1, name: "StartLine", json: "startLine", alt: "start_line"},
		{num: 3, wire: 0, kind: kI32, rep: false, always: false, oneof: false, child: 0, order: 2, name: "FilenameStrindex", json: "filenameStrindex", alt: "filename_strindex"},
		{num: 2, wire: 0, kind: kI32, rep: false, always: false, oneof: false, child: 0, order: 3, name: "SystemNameStrindex", json: "systemNameStrindex", alt: "system_name_strindex"},
		{num: 1, wire: 0, kind: kI32, rep: false, always: false, oneof: false, child: 0, order: 4, name: "NameStrindex", json: "nameStrindex", alt: "name_strindex"},
	},
	{ // Gauge
		{num: 1, wire: 2, kind: kMSG, rep: true, always: false, oneof: false, child: 33, order: 1, name: "DataPoints", json: "dataPoints", alt: "data_points"},
	},
	{ // Histogram
		{num: 2, wire: 0, kind: kENUM, rep: false, always: false, oneof: false, child: 0, order: 1, name: "AggregationTemporality", json: "aggregationTemporality", alt: "aggregation_temporality"},
		{num: 1, wire: 2, kind: kMSG, rep: true, always: false, oneof: false, child: 24, order: 2, name: "DataPoints", json: "dataPoints", alt: "data_points"},
	},
	{ // HistogramDataPoint
		{num: 12, wire: 1, kind: kDOUBLE, rep: false, always: false, oneof: false, child: 0, order: 1, name: "Max", json: "max", alt: "max"},
		{num: 11, wire: 1, kind: kDOUBLE, rep: false, always: false, oneof: false, child: 0, order: 2, name: "Min", json: "min", alt: "min"},
		{num: 10, wire: 0, kind: kU32, rep: false, always: false, oneof: false, child: 0, order: 3, name: "Flags", json: "flags", alt: "flags"},
		{num: 8, wire: 2, kind: kMSG, rep: true, always: false, oneof: false, child: 9, order: 4, name: "Exemplars", json: "exemplars", alt: "exemplars"},
		{num: 7, wire: 1, kind: kDOUBLE, rep: true, always: false, oneof: false, child: 0, order: 5, name: "ExplicitBounds", json: "explicitBounds", alt: "explicit_bounds"},
		{num: 6, wire: 1, kind: kFIX64, rep: true, always: false, oneof: false, child: 0, order: 6, name: "BucketCounts", json: "bucketCounts", alt: "bucket_counts"},
		{num: 5, wire: 1, kind: kDOUBLE, rep: false, always: false, oneof: false, child: 0, order: 7, name: "Sum", json: "sum", alt: "sum"},
		{num: 4, wire: 1, kind: kFIX64, rep: false, always: false, oneof: false, child: 0, order: 8, name: "Count", json: "count", alt: "count"},
		{num: 3, wire: 1, kind: kFIX64, rep: false, always: false, oneof: false, child: 0, order: 9, name: "TimeUnixNano", json: "timeUnixNano", alt: "time_unix_nano"},
		{num: 2, wire: 1, kind: kFIX64, rep: false, always: false, oneof: false, child: 0, order: 10, name: "StartTimeUnixNano", json: "startTimeUnixNano", alt: "start_time_unix_nano"},
		{num: 9, wire: 2, kind: kMSG, rep: true, always: false, oneof: false, child: 3, order: 11, name: "Attributes", json: "attributes", alt: "attributes"},
	},
	{ // InstrumentationScope
		{num: 4, wire: 0, kind: kU32, rep: false, always: false, oneof: false, child: 0, order: 1, name: "DroppedAttributesCount", json: "droppedAttributesCount", alt: "dropped_attributes_count"},
		{num: 3, wire: 2, kind: kMSG, rep: true, always: false, oneof: false, child: 3, order: 2, name: "Attributes", json: "attributes", alt: "attributes"},
		{num: 2, wire: 2, kind: kSTR, rep: false, always: false, oneof: false, child: 0, order: 3, name: "Version", json: "version", alt: "version"},
		{num: 1, wire: 2, kind: kSTR, rep: false, always: false, oneof: false, child: 0, order: 4, name: "Name", json: "name", alt: "name"},
	},
	{ // KeyValueAndUnit
		{num: 3, wire: 0, kind: kI32, rep: false, always: false, oneof: false, child: 0, order: 1, name: "UnitStrindex", json: "unitStrindex", alt: "unit_strindex"},
		{num: 2, wire: 2, kind: kMSG, rep: false, always: true, oneof: false, child: 0, order: 2, name: "Value", json: "value", alt: "value"},
		{num: 1, wire: 0, kind: kI32, rep: false, always: false, oneof: false, child: 0, order: 3, name: "KeyStrindex", json: "keyStrindex", alt: "key_strindex"},
	},
	{ // Line
		{num: 3, wire: 0, kind: kI64, rep: false, always: false, oneof: false, child: 0, order: 1, name: "Column", json: "column", alt: "column"},
		{num: 2, wire: 0, kind: kI64, rep: false, always: false, oneof: false, child: 0, order: 2, name: "Line", json: "line", alt: "line"},
		{num: 1, wire: 0, kind: kI32, rep: false, always: false, oneof: false, child: 0, order: 3, name: "FunctionIndex", json: "functionIndex", alt: "function_index"},
	},
	{ // Link
		{num: 2, wire: 2, kind: kID8, rep: false, always: true, oneof: false, child: 0, order: 1, name: "SpanId", json: "spanId", alt: "span_id"},
		{num: 1, wire: 2, kind: kID16, rep: false, always: true, oneof: false, child: 0, order: 2, name: "TraceId", json: "traceId", alt: "trace_id"},
	},
	{ // Location
		{num: 4, wire: 0, kind: kI32, rep: true, always: false, oneof: false, child: 0, order: 1, name: "AttributeIndices", json: "attributeIndices", alt: "attribute_indices"},
		{num: 3, wire: 2, kind: kMSG, rep: true, always: false, oneof: false, child: 27, order: 2, name: "Lines", json: "lines", alt: "lines"},
		{num: 2, wire: 0, kind: kU64, rep: false, always: false, oneof: false, child: 0, order: 3, name: "Address", json: "address", alt: "address"},
		{num: 1, wire: 0, kind: kI32, rep: false, always: false, oneof: false, child: 0, order: 4, name: "MappingIndex", json: "mappingIndex", alt: "mapping_index"},
	},
	{ // LogRecord
		{num: 12, wire: 2, kind: kSTR, rep: false, always: false, oneof: false, child: 0, order: 1, name: "EventName", json: "eventName", alt: "event_name"},
		{num: 10, wire: 2, kind: kID8, rep: false, always: true, oneof: false, child: 0, order: 2, name: "SpanId", json: "spanId", alt: "span_id"},
		{num: 9, wire: 2, kind: kID16, rep: false, always: true, oneof: false, child: 0, order: 3, name: "TraceId", json: "traceId", alt: "trace_id"},
		{num: 8, wire: 5, kind: kFIX32, rep: false, always: false, oneof: false, child: 0, order: 4, name: "Flags", json: "flags", alt: "flags"},
		{num: 7, wire: 0, kind: kU32, rep: false, always: false, oneof: false, child: 0, order: 5, name: "DroppedAttributesCount", json: "droppedAttributesCount", alt: "dropped_attributes_count"},
		{num: 6, wire: 2, kind: kMSG, rep: true, always: false, oneof: false, child: 3, order: 6, name: "Attributes", json: "attributes", alt: "attributes"},
		{num: 5, wire: 2, kind: kMSG, rep: false, always: true, oneof: false, child: 0, order: 7, name: "Body", json: "body", alt: "body"},
		{num: 3, wire: 2, kind: kSTR, rep: false, always: false, oneof: false, child: 0, order: 8, name: "SeverityText", json: "severityText", alt: "severity_text"},
		{num: 2, wire: 0, kind: kENUM, rep: false, always: false, oneof: false, child: 0, order: 9, name: "SeverityNumber", json: "severityNumber", alt: "severity_number"},
		{num: 11, wire: 1, kind: kFIX64, rep: false, always: false, oneof: false, child: 0, order: 10, name: "ObservedTimeUnixNano", json: "observedTimeUnixNano", alt: "observed_time_unix_nano"},
		{num: 1, wire: 1, kind: kFIX64, rep: false, always: false, oneof: false, child: 0, order: 11, name: "TimeUnixNano", json: "timeUnixNano", alt: "time_unix_nano"},
	},
	{ // Mapping
		{num: 5, wire: 0, kind: kI32, rep: true, always: false, oneof: false, child: 0, order: 1, name: "AttributeIndices", json: "attributeIndices", alt: "attribute_indices"},
		{num: 4, wire: 0, kind: kI32, rep: false, always: false, oneof: false, child: 0, order: 2, name: "FilenameStrindex", json: "filenameStrindex", alt: "filename_strindex"},
		{num: 3, wire: 0, kind: kU64, rep: false, always: false, oneof: false, child: 0, order: 3, name: "FileOffset", json: "fileOffset", alt: "file_offset"},
		{num: 2, wire: 0, kind: kU64, rep: false, always: false, oneof: false, child: 0, order: 4, name: "MemoryLimit", json: "memoryLimit", alt: "memory_limit"},
		{num: 1, wire: 0, kind: kU64, rep: false, always: false, oneof: false, child: 0, order: 5, name: "MemoryStart", json: "memoryStart", alt: "memory_start"},
	},
	{ // Metric
		{num: 12, wire: 2, kind: kMSG, rep: true, always: false, oneof: false, child: 3, order: 1, name: "Metadata", json: "metadata", alt: "metadata"},
		{num: 11, wire: 2, kind: kMSG, rep: false, always: false, oneof: true, child: 52, order: 2, name: "Summary", json: "summary", alt: "summary"},
		{num: 10, wire: 2, kind: kMSG, rep: false, always: false, oneof: true, child: 10, order: 2, name: "ExponentialHistogram", json: "exponentialHistogram", alt: "exponential_histogram"},
		{num: 9, wire: 2, kind: kMSG, rep: false, always: false, oneof: true, child: 23, order: 2, name: "Histogram", json: "histogram", alt: "histogram"},
		{num: 7, wire: 2, kind: kMSG, rep: false, always: false, oneof: true, child: 51, order: 2, name: "Sum", json: "sum", alt: "sum"},
		{num: 5, wire: 2, kind: kMSG, rep: false, always: false, oneof: true, child: 22, order: 2, name: "Gauge", json: "gauge", alt: "gauge"},
		{num: 3, wire: 2, kind: kSTR, rep: false, always: false, oneof: false, child: 0, order: 3, name: "Unit", json: "unit", alt: "unit"},
		{num: 2, wire: 2, kind: kSTR, rep: false, always: false, oneof: false, child: 0, order: 4, name: "Description", json: "description", alt: "description"},
		{num: 1, wire: 2, kind: kSTR, rep: false, always: false, oneof: false, child: 0, order: 5, name: "Name", json: "name", alt: "name"},
	},
	{ // NumberDataPoint
		{num: 8, wire: 0, kind: kU32, rep: false, always: false, oneof: false, child: 0, order: 1, name: "Flags", json: "flags", alt: "flags"},
		{num: 5, wire: 2, kind: kMSG, rep: true, always: false, oneof: false, child: 9, order: 2, name: "Exemplars", json: "exemplars", alt: "exemplars"},
		{num: 6, wire: 1, kind: kSFIX64, rep: false, always: false, oneof: true, child: 0, order: 3, name: "AsInt", json: "asInt", alt: "as_int"},
		{num: 4, wire: 1, kind: kDOUBLE, rep: false, always: false, oneof: true, child: 0, order: 3, name: "AsDouble", json: "asDouble", alt: "as_double"},
		{num: 3, wire: 1, kind: kFIX64, rep: false, always: false, oneof: false, child: 0, order: 4, name: "TimeUnixNano", json: "timeUnixNano", alt: "time_unix_nano"},
		{num: 2, wire: 1, kind: kFIX64, rep: false, always: false, oneof: false, child: 0, order: 5, name: "StartTimeUnixNano", json: "startTimeUnixNano", alt: "start_time_unix_nano"},
		{num: 7, wire: 2, kind: kMSG, rep: true, always: false, oneof: false, child: 3, order: 6, name: "Attributes", json: "attributes", alt: "attributes"},
	},
	{ // Profile
		{num: 11, wire: 0, kind: kI32, rep: true, always: false, oneof: false, child: 0, order: 1, name: "AttributeIndices", json: "attributeIndices", alt: "attribute_indices"},
		{num: 10, wire: 2, kind: kBYTES, rep: false, always: false, oneof: false, child: 0, order: 2, name: "OriginalPayload", json: "originalPayload", alt: "original_payload"},
		{num: 9, wire: 2, kind: kSTR, rep: false, always: false, oneof: false, child: 0, order: 3, name: "OriginalPayloadFormat", json: "originalPayloadFormat", alt: "original_payload_format"},
		{num: 8, wire: 0, kind: kU32, rep: false, always: false, oneof: false, child: 0, order: 4, name: "DroppedAttributesCount", json: "droppedAttributesCount", alt: "dropped_attributes_count"},
		{num: 7, wire: 2, kind: kIDP, rep: false, always: true, oneof: false, child: 0, order: 5, name: "ProfileId", json: "profileId", alt: "profile_id"},
		{num: 6, wire: 0, kind: kI64, rep: false, always: false, oneof: false, child: 0, order: 6, name: "Period", json: "period", alt: "period"},
		{num: 5, wire: 2, kind: kMSG, rep: false, always: true, oneof: false, child: 55, order: 7, name: "PeriodType", json: "periodType", alt: "period_type"},
		{num: 4, wire: 0, kind: kU64, rep: false, always: false, oneof: false, child: 0, order: 8, name: "DurationNano", json: "durationNano", alt: "duration_nano"},
		{num: 3, wire: 1, kind: kFIX64, rep: false, always: false, oneof: false, child: 0, order: 9, name: "TimeUnixNano", json: "timeUnixNano", alt: "time_unix_nano"},
		{num: 2, wire: 2, kind: kMSG, rep: true, always: false, oneof: false, child: 41, order: 10, name: "Samples", json: "samples", alt: "samples"},
		{num: 1, wire: 2, kind: kMSG, rep: false, always: true, oneof: false, child: 55, order: 11, name: "SampleType", json: "sampleType", alt: "sample_type"},
	},
	{ // ProfilesDictionary
		{num: 7, wire: 2, kind: kMSG, rep: true, always: false, oneof: false, child: 49, order: 1, name: "StackTable", json: "stackTable", alt: "stack_table"},
		{num: 6, wire: 2, kind: kMSG, rep: true, always: false, oneof: false, child: 26, order: 2, name: "AttributeTable", json: "attributeTable", alt: "attribute_table"},
		{num: 5, wire: 2, kind: kSTR, rep: true, always: false, oneof: false, child: 0, order: 3, name: "StringTable", json: "stringTable", alt: "string_table"},
		{num: 4, wire: 2, kind: kMSG, rep: true, always: false, oneof: false, child: 28, order: 4, name: "LinkTable", json: "linkTable", alt: "link_table"},
		{num: 3, wire: 2, kind: kMSG, rep: true, always: false, oneof: false, child: 21, order: 5, name: "FunctionTable", json: "functionTable", alt: "function_table"},
		{num: 2, wire: 2, kind: kMSG, rep: true, always: false, oneof: false, child: 29, order: 6, name: "LocationTable", json: "locationTable", alt: "location_table"},
		{num: 1, wire: 2, kind: kMSG, rep: true, always: false, oneof: false, child: 31, order: 7, name: "MappingTable", json: "mappingTable", alt: "mapping_table"},
	},
	{ // Resource
		{num: 3, wire: 2, kind: kMSG, rep: true, always: false, oneof: false, child: 8, order: 1, name: "EntityRefs", json: "entityRefs", alt: "entity_refs"},
		{num: 2, wire: 0, kind: kU32, rep: false, always: false, oneof: false, child: 0, order: 2, name: "DroppedAttributesCount", json: "droppedAttributesCount", alt: "dropped_attributes_count"},
		{num: 1, wire: 2, kind: kMSG, rep: true, always: false, oneof: false, child: 3, order: 3, name: "Attributes", json: "attributes", alt: "attributes"},
	},
	{ // ResourceLogs
		{num: 1000, wire: 2, kind: kMSG, rep: true, always: false, oneof: false, child: 42, order: 1, name: "DeprecatedScopeLogs", json: "deprecatedScopeLogs", alt: "deprecated_scope_logs"},
		{num: 3, wire: 2, kind: kSTR, rep: false, always: false, oneof: false, child: 0, order: 2, name: "SchemaUrl", json: "schemaUrl", alt: "schema_url"},
		{num: 2, wire: 2, kind: kMSG, rep: true, always: false, oneof: false, child: 42, order: 3, name: "ScopeLogs", json: "scopeLogs", alt: "scope_logs"},
		{num: 1, wire: 2, kind: kMSG, rep: false, always: true, oneof: false, child: 36, order: 4, name: "Resource", json: "resource", alt: "resource"},
	},
	{ // ResourceMetrics
		{num: 1000, wire: 2, kind: kMSG, rep: true, always: false, oneof: false, child: 43, order: 1, name: "DeprecatedScopeMetrics", json: "deprecatedScopeMetrics", alt: "deprecated_scope_metrics"},
		{num: 3, wire: 2, kind: kSTR, rep: false, always: false, oneof: false, child: 0, order: 2, name: "SchemaUrl", json: "schemaUrl", alt: "schema_url"},
		{num: 2, wire: 2, kind: kMSG, rep: true, always: false, oneof: false, child: 43, order: 3, name: "ScopeMetrics", json: "scopeMetrics", alt: "scope_metrics"},
		{num: 1, wire: 2, kind: kMSG, rep: false, always: true, oneof: false, child: 36, order: 4, name: "Resource", json: "resource", alt: "resource"},
	},
	{ // ResourceProfiles
		{num: 3, wire: 2, kind: kSTR, rep: false, always: false, oneof: false, child: 0, order: 1, name: "SchemaUrl", json: "schemaUrl", alt: "schema_url"},
		{num: 2, wire: 2, kind: kMSG, rep: true, always: false, oneof: false, child: 44, order: 2, name: "ScopeProfiles", json: "scopeProfiles", alt: "scope_profiles"},
		{num: 1, wire: 2, kind: kMSG, rep: false, always: true, oneof: false, child: 36, order: 3, name: "Resource", json: "resource", alt: "resource"},
	},
	{ // ResourceSpans
		{num: 1000, wire: 2, kind: kMSG, rep: true, always: false, oneof: false, child: 45, order: 1, name: "DeprecatedScopeSpans", json: "deprecatedScopeSpans", alt: "deprecated_scope_spans"},
		{num: 3, wire: 2, kind: kSTR, rep: false, always: false, oneof: false, child: 0, order: 2, name: "SchemaUrl", json: "schemaUrl", alt: "schema_url"},
		{num: 2, wire: 2, kind: kMSG, rep: true, always: false, oneof: false, child: 45, order: 3, name: "ScopeSpans", json: "scopeSpans", alt: "scope_spans"},
		{num: 1, wire: 2, kind: kMSG, rep: false, always: true, oneof: false, child: 36, order: 4, name: "Resource", json: "resource", alt: "resource"},
	},
	{ // Sample
		{num: 5, wire: 1, kind: kFIX64, rep: true, always: false, oneof: false, child: 0, order: 1, name: "TimestampsUnixNano", json: "timestampsUnixNano", alt: "timestamps_unix_nano"},
		{num: 4, wire: 0, kind: kI64, rep: true, always: false, oneof: false, child: 0, order: 2, name: "Values", json: "values", alt: "values"},
		{num: 3, wire: 0, kind: kI32, rep: false, always: false, oneof: false, child: 0, order: 3, name: "LinkIndex", json: "linkIndex", alt: "link_index"},
		{num: 2, wire: 0, kind: kI32, rep: true, always: false, oneof: false, child: 0, order: 4, name: "AttributeIndices", json: "attributeIndices", alt: "attribute_indices"},
		{num: 1, wire: 0, kind: kI32, rep: false, always: false, oneof: false, child: 0, order: 5, name: "StackIndex", json: "stackIndex", alt: "stack_index"},
	},
	{ // ScopeLogs
		{num: 3, wire: 2, kind: kSTR, rep: false, always: false, oneof: false, child: 0, order: 1, name: "SchemaUrl", json: "schemaUrl", alt: "schema_url"},
		{num: 2, wire: 2, kind: kMSG, rep: true, always: false, oneof: false, child: 30, order: 2, name: "LogRecords", json: "logRecords", alt: "log_records"},
		{num: 1, wire: 2, kind: kMSG, rep: false, always: true, oneof: false, child: 25, order: 3, name: "Scope", json: "scope", alt: "scope"},
	},
	{ // ScopeMetrics
		{num: 3, wire: 2, kind: kSTR, rep: false, always: false, oneof: false, child: 0, order: 1, name: "SchemaUrl", json: "schemaUrl", alt: "schema_url"},
		{num: 2, wire: 2, kind: kMSG, rep: true, always: false, oneof: false, child: 32, order: 2, name: "Metrics", json: "metrics", alt: "metrics"},
		{num: 1, wire: 2, kind: kMSG, rep: false, always: true, oneof: false, child: 25, order: 3, name: "Scope", json: "scope", alt: "scope"},
	},
	{ // ScopeProfiles
		{num: 3, wire: 2, kind: kSTR, rep: false, always: false, oneof: false, child: 0, order: 1, name: "SchemaUrl", json: "schemaUrl", alt: "schema_url"},
		{num: 2, wire: 2, kind: kMSG, rep: true, always: false, oneof: false, child: 34, order: 2, name: "Profiles", json: "profiles", alt: "profiles"},
		{num: 1, wire: 2, kind: kMSG, rep: false, always: true, oneof: false, child: 25, order: 3, name: "Scope", json: "scope", alt: "scope"},
	},
	{ // ScopeSpans
		{num: 3, wire: 2, kind: kSTR, rep: false, always: false, oneof: false, child: 0, order: 1, name: "SchemaUrl", json: "schemaUrl", alt: "schema_url"},
		{num: 2, wire: 2, kind: kMSG, rep: true, always: false, oneof: false, child: 46, order: 2, name: "Spans", json: "spans", alt: "spans"},
		{num: 1, wire: 2, kind: kMSG, rep: false, always: true, oneof: false, child: 25, order: 3, name: "Scope", json: "scope", alt: "scope"},
	},
	{ // Span
		{num: 15, wire: 2, kind: kMSG, rep: false, always: true, oneof: false, child: 50, order: 1, name: "Status", json: "status", alt: "status"},
		{num: 14, wire: 0, kind: kU32, rep: false, always: false, oneof: false, child: 0, order: 2, name: "DroppedLinksCount", json: "droppedLinksCount", alt: "dropped_links_count"},
		{num: 13, wire: 2, kind: kMSG, rep: true, always: false, oneof: false, child: 48, order: 3, name: "Links", json: "links", alt: "links"},
		{num: 12, wire: 0, kind: kU32, rep: false, always: false, oneof: false, child: 0, order: 4, name: "DroppedEventsCount", json: "droppedEventsCount", alt: "dropped_events_count"},
		{num: 11, wire: 2, kind: kMSG, rep: true, always: false, oneof: false, child: 47, order: 5, name: "Events", json: "events", alt: "events"},
		{num: 10, wire: 0, kind: kU32, rep: false, always: false, oneof: false, child: 0, order: 6, name: "DroppedAttributesCount", json: "droppedAttributesCount", alt: "dropped_attributes_count"},
		{num: 9, wire: 2, kind: kMSG, rep: true, always: false, oneof: false, child: 3, order: 7, name: "Attributes", json: "attributes", alt: "attributes"},
		{num: 8, wire: 1, kind: kFIX64, rep: false, always: false, oneof: false, child: 0, order: 8, name: "EndTimeUnixNano", json: "endTimeUnixNano", alt: "end_time_unix_nano"},
		{num: 7, wire: 1, kind: kFIX64, rep: false, always: false, oneof: false, child: 0, order: 9, name: "StartTimeUnixNano", json: "startTimeUnixNano", alt: "start_time_unix_nano"},
		{num: 6, wire: 0, kind: kENUM, rep: false, always: false, oneof: false, child: 0, order: 10, name: "Kind", json: "kind", alt: "kind"},
		{num: 5, wire: 2, kind: kSTR, rep: false, always: false, oneof: false, child: 0, order: 11, name: "Name", json: "name", alt: "name"},
		{num: 16, wire: 5, kind: kFIX32, rep: false, always: false, oneof: false, child: 0, order: 12, name: "Flags", json: "flags", alt: "flags"},
		{num: 4, wire: 2, kind: kID8, rep: false, always: true, oneof: false, child: 0, order: 13, name: "ParentSpanId", json: "parentSpanId", alt: "parent_span_id"},
		{num: 3, wire: 2, kind: kSTR, rep: false, always: false, oneof: false, child: 0, order: 14, name: "TraceState", json: "traceState", alt: "trace_state"},
		{num: 2, wire: 2, kind: kID8, rep: false, always: true, oneof: false, child: 0, order: 15, name: "SpanId", json: "spanId", alt: "span_id"},
		{num: 1, wire: 2, kind: kID16, rep: false, always: true, oneof: false, child: 0, order: 16, name: "TraceId", json: "traceId", alt: "trace_id"},
	},
	{ // SpanEvent
		{num: 4, wire: 0, kind: kU32, rep: false, always: false, oneof: false, child: 0, order: 1, name: "DroppedAttributesCount", json: "droppedAttributesCount", alt: "dropped_attributes_count"},
		{num: 3, wire: 2, kind: kMSG, rep: true, always: false, oneof: false, child: 3, order: 2, name: "Attributes", json: "attributes", alt: "attributes"},
		{num: 2, wire: 2, kind: kSTR, rep: false, always: false, oneof: false, child: 0, order: 3, name: "Name", json: "name", alt: "name"},
		{num: 1, wire: 1, kind: kFIX64, rep: false, always: false, oneof: false, child: 0, order: 4, name: "TimeUnixNano", json: "timeUnixNano", alt: "time_unix_nano"},
	},
	{ // SpanLink
		{num: 6, wire: 5, kind: kFIX32, rep: false, always: false, oneof: false, child: 0, order: 1, name: "Flags", json: "flags", alt: "flags"},
		{num: 5, wire: 0, kind: kU32, rep: false, always: false, oneof: false, child: 0, order: 2, name: "DroppedAttributesCount", json: "droppedAttributesCount", alt: "dropped_attributes_count"},
		{num: 4, wire: 2, kind: kMSG, rep: true, always: false, oneof: false, child: 3, order: 3, name: "Attributes", json: "attributes", alt: "attributes"},
		{num: 3, wire: 2, kind: kSTR, rep: false, always: false, oneof: false, child: 0, order: 4, name: "TraceState", json: "traceState", alt: "trace_state"},
		{num: 2, wire: 2, kind: kID8, rep: false, always: true, oneof: false, child: 0, order: 5, name: "SpanId", json: "spanId", alt: "span_id"},
		{num: 1, wire: 2, kind: kID16, rep: false, always: true, oneof: false, child: 0, order: 6, name: "TraceId", json: "traceId", alt: "trace_id"},
	},
	{ // Stack
		{num: 1, wire: 0, kind: kI32, rep: true, always: false, oneof: false, child: 0, order: 1, name: "LocationIndices", json: "locationIndices", alt: "location_indices"},
	},
	{ // Status
		{num: 3, wire: 0, kind: kENUM, rep: false, always: false, oneof: false, child: 0, order: 1, name: "Code", json: "code", alt: "code"},
		{num: 2, wire: 2, kind: kSTR, rep: false, always: false, oneof: false, child: 0, order: 2, name: "Message", json: "message", alt: "message"},
	},
	{ // Sum
		{num: 3, wire: 0, kind: kBOOL, rep: false, always: false, oneof: false, child: 0, order: 1, name: "IsMonotonic", json: "isMonotonic", alt: "is_monotonic"},
		{num: 2, wire: 0, kind: kENUM, rep: false, always: false, oneof: false, child: 0, order: 2, name: "AggregationTemporality", json: "aggregationTemporality", alt: "aggregation_temporality"},
		{num: 1, wire: 2, kind: kMSG, rep: true, always: false, oneof: false, child: 33, order: 3, name: "DataPoints", json: "dataPoints", alt: "data_points"},
	},
	{ // Summary
		{num: 1, wire: 2, kind: kMSG, rep: true, always: false, oneof: false, child: 53, order: 1, name: "DataPoints", json: "dataPoints", alt: "data_points"},
	},
	{ // SummaryDataPoint
		{num: 8, wire: 0, kind: kU32, rep: false, always: false, oneof: false, child: 0, order: 1, name: "Flags", json: "flags", alt: "flags"},
		{num: 6, wire: 2, kind: kMSG, rep: true, always: false, oneof: false, child: 54, order: 2, name: "QuantileValues", json: "quantileValues", alt: "quantile_values"},
		{num: 5, wire: 1, kind: kDOUBLE, rep: false, always: false, oneof: false, child: 0, order: 3, name: "Sum", json: "sum", alt: "sum"},
		{num: 4, wire: 1, kind: kFIX64, rep: false, always: false, oneof: false, child: 0, order: 4, name: "Count", json: "count", alt: "count"},
		{num: 3, wire: 1, kind: kFIX64, rep: false, always: false, oneof: false, child: 0, order: 5, name: "TimeUnixNano", json: "timeUnixNano", alt: "time_unix_nano"},
		{num: 2, wire: 1, kind: kFIX64, rep: false, always: false, oneof: false, child: 0, order: 6, name: "StartTimeUnixNano", json: "startTimeUnixNano", alt: "start_time_unix_nano"},
		{num: 7, wire: 2, kind: kMSG, rep: true, always: false, oneof: false, child: 3, order: 7, name: "Attributes", json: "attributes", alt: "attributes"},
	},
	{ // SummaryDataPointValueAtQuantile
		{num: 2, wire: 1, kind: kDOUBLE, rep: false, always: false, oneof: false, child: 0, order: 1, name: "Value", json: "value", alt: "value"},
		{num: 1, wire: 1, kind: kDOUBLE, rep: false, always: false, oneof: false, child: 0, order: 2, name: "Quantile", json: "quantile", alt: "quantile"},
	},
	{ // ValueType
		{num: 2, wire: 0, kind: kI32, rep: false, always: false, oneof: false, child: 0, order: 1, name: "UnitStrindex", json: "unitStrindex", alt: "unit_strindex"},
		{num: 1, wire: 0, kind: kI32, rep: false, always: false, oneof: false, child: 0, order: 2, name: "TypeStrindex", json: "typeStrindex", alt: "type_strindex"},
	},
}
