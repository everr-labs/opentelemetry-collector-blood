// Command bloodschemagen walks the configuration types of the upstream Collector distribution by
// reflection and writes them, with their default values, as the text table that app/schema.txt holds.
package main

import (
	"encoding"
	"fmt"
	"os"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"time"
	"unsafe"

	configv02 "go.opentelemetry.io/contrib/otelconf/v0.2.0"
	"go.uber.org/zap/zapcore"

	"go.opentelemetry.io/collector/component"
	"go.opentelemetry.io/collector/config/configtelemetry"
	"go.opentelemetry.io/collector/confmap"
	"go.opentelemetry.io/collector/featuregate"
	"go.opentelemetry.io/collector/otelcol"
	"go.opentelemetry.io/collector/service"
	"go.opentelemetry.io/collector/service/telemetry/otelconftelemetry"
)

// The v0.2.0 telemetry layouts are unexported upstream; these mirror
// service/telemetry/otelconftelemetry/internal/migration/v0.2.0.go field by field.
type tracesConfigV020 struct {
	Level       configtelemetry.Level     `mapstructure:"level"`
	Propagators []string                  `mapstructure:"propagators"`
	Processors  []configv02.SpanProcessor `mapstructure:"processors"`
}

type metricsConfigV020 struct {
	Level   configtelemetry.Level    `mapstructure:"level"`
	Readers []configv02.MetricReader `mapstructure:"readers"`
}

type logsConfigV020 struct {
	Level             zapcore.Level                         `mapstructure:"level"`
	Development       bool                                  `mapstructure:"development"`
	Encoding          string                                `mapstructure:"encoding"`
	DisableCaller     bool                                  `mapstructure:"disable_caller"`
	DisableStacktrace bool                                  `mapstructure:"disable_stacktrace"`
	Sampling          *otelconftelemetry.LogsSamplingConfig `mapstructure:"sampling"`
	OutputPaths       []string                              `mapstructure:"output_paths"`
	ErrorOutputPaths  []string                              `mapstructure:"error_output_paths"`
	InitialFields     map[string]any                        `mapstructure:"initial_fields"`
	Processors        []configv02.LogRecordProcessor        `mapstructure:"processors"`
}

type gen struct {
	ids   map[reflect.Type]int
	order []reflect.Type
	lines map[int][]string
}

var (
	tUnmarshaler       = reflect.TypeFor[confmap.Unmarshaler]()
	tScalarUnmarshaler = reflect.TypeFor[confmap.ScalarUnmarshaler]()
	tMarshaler         = reflect.TypeFor[confmap.Marshaler]()
	tScalarMarshaler   = reflect.TypeFor[confmap.ScalarMarshaler]()
	tValidator         = reflect.TypeFor[confmap.Validator]()
	tTextUnmarshaler   = reflect.TypeFor[encoding.TextUnmarshaler]()
	tTextMarshaler     = reflect.TypeFor[encoding.TextMarshaler]()
	tDuration          = reflect.TypeFor[time.Duration]()
	tStringer          = reflect.TypeFor[fmt.Stringer]()
)

func isOptional(t reflect.Type) bool {
	return t.Kind() == reflect.Struct && strings.HasPrefix(t.Name(), "Optional[") &&
		strings.HasSuffix(t.PkgPath(), "config/configoptional")
}

func hasYAMLTagsOnly(t reflect.Type) bool {
	for i := 0; i < t.NumField(); i++ {
		if _, ok := t.Field(i).Tag.Lookup("mapstructure"); ok {
			return false
		}
		if _, ok := t.Field(i).Tag.Lookup("yaml"); ok {
			return true
		}
	}
	return false
}

func (g *gen) id(t reflect.Type) int {
	if id, ok := g.ids[t]; ok {
		return id
	}
	id := len(g.order)
	g.ids[t] = id
	g.order = append(g.order, t)

	pt := reflect.PointerTo(t)
	flags := ""
	add := func(ok bool, f string) {
		if ok {
			flags += f
		}
	}
	add(pt.Implements(tUnmarshaler), "U")
	add(pt.Implements(tScalarUnmarshaler), "S")
	add(pt.Implements(tTextUnmarshaler), "T")
	add(pt.Implements(tValidator), "V")
	add(t.Implements(tMarshaler), "M")
	add(t.Implements(tScalarMarshaler), "m")
	add(t.Implements(tTextMarshaler), "t")
	add(t.Implements(tStringer), "s")
	add(t == tDuration, "d")
	add(t.Kind() == reflect.Struct && hasYAMLTagsOnly(t), "Y")
	if flags == "" {
		flags = "-"
	}

	kind := t.Kind().String()
	elem, key := -1, -1
	var fields []string
	switch {
	case isOptional(t):
		kind = "optional"
		f, _ := t.FieldByName("value")
		elem = g.id(f.Type)
	case t.Kind() == reflect.Pointer || t.Kind() == reflect.Slice:
		elem = g.id(t.Elem())
	case t.Kind() == reflect.Map:
		elem = g.id(t.Elem())
		key = g.id(t.Key())
	case t.Kind() == reflect.Struct:
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			if !f.IsExported() {
				continue
			}
			tag, tagged := f.Tag.Lookup("mapstructure")
			parts := strings.Split(tag, ",")
			opts := ""
			for _, o := range parts[1:] {
				switch o {
				case "omitempty":
					opts += "o"
				case "squash":
					opts += "s"
					if reflect.PointerTo(f.Type).Implements(tUnmarshaler) {
						panic("squashed field with its own Unmarshaler is not supported: " + t.String() + "." + f.Name)
					}
				case "remain":
					opts += "r"
				default:
					panic("unknown tag option " + o)
				}
			}
			if !tagged {
				opts += "u"
			}
			if opts == "" {
				opts = "-"
			}
			name := parts[0]
			if name == "" {
				name = "-"
				opts += "n"
			}
			fields = append(fields, fmt.Sprintf("F %s %d %s %s", opts, g.id(f.Type), f.Name, name))
		}
	}
	g.lines[id] = append([]string{fmt.Sprintf("T %d %s %s %d %d %d %s", id, kind, flags, elem, key, len(fields), t.String())}, fields...)
	return id
}

// dump writes a value in preorder. Unexported state (component.ID and similar) is written as text.
func (g *gen) dump(sb *strings.Builder, v reflect.Value) {
	t := v.Type()
	if isOptional(t) {
		fmt.Fprintf(sb, " O%d", v.FieldByName("flavor").Int())
		f := v.FieldByName("value")
		g.dump(sb, reflect.NewAt(f.Type(), unsafe.Pointer(f.UnsafeAddr())).Elem())
		return
	}
	switch t.Kind() {
	case reflect.Bool:
		fmt.Fprintf(sb, " b%t", v.Bool())
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		fmt.Fprintf(sb, " i%d", v.Int())
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		fmt.Fprintf(sb, " u%d", v.Uint())
	case reflect.Float32, reflect.Float64:
		fmt.Fprintf(sb, " f%s", strconv.FormatFloat(v.Float(), 'g', -1, 64))
	case reflect.String:
		fmt.Fprintf(sb, " s%s", strconv.Quote(v.String()))
	case reflect.Pointer:
		if v.IsNil() {
			sb.WriteString(" N")
			return
		}
		sb.WriteString(" P")
		g.dump(sb, v.Elem())
	case reflect.Interface:
		if v.IsNil() {
			sb.WriteString(" N")
			return
		}
		inner := reflect.New(v.Elem().Type()).Elem()
		inner.Set(v.Elem())
		fmt.Fprintf(sb, " I%d", g.id(v.Elem().Type()))
		g.dump(sb, inner)
	case reflect.Slice:
		if v.IsNil() {
			sb.WriteString(" N")
			return
		}
		fmt.Fprintf(sb, " L%d", v.Len())
		for i := 0; i < v.Len(); i++ {
			g.dump(sb, v.Index(i))
		}
	case reflect.Map:
		if v.IsNil() {
			sb.WriteString(" N")
			return
		}
		if v.Len() > 0 {
			panic("non-empty default map is not supported: " + t.String())
		}
		sb.WriteString(" M")
	case reflect.Struct:
		if text, ok := opaqueText(v); ok {
			fmt.Fprintf(sb, " s%s", strconv.Quote(text))
			return
		}
		sb.WriteString(" {")
		for i := 0; i < v.NumField(); i++ {
			if t.Field(i).IsExported() {
				g.dump(sb, v.Field(i))
			}
		}
	default:
		panic("unsupported kind " + t.String())
	}
}

func opaqueText(v reflect.Value) (string, bool) {
	if !reflect.PointerTo(v.Type()).Implements(tTextUnmarshaler) {
		return "", false
	}
	b, err := v.Addr().Interface().(encoding.TextMarshaler).MarshalText()
	if err != nil {
		panic(err)
	}
	return string(b), true
}

func (g *gen) root(sb *strings.Builder, name string, v any) {
	val := reflect.New(reflect.TypeOf(v)).Elem()
	val.Set(reflect.ValueOf(v))
	id := g.id(val.Type())
	fmt.Fprintf(sb, "D %s %d", name, id)
	g.dump(sb, val)
	sb.WriteString("\n")
}

func roots[F component.Factory](g *gen, sb *strings.Builder, kind string, m map[component.Type]F, modules map[component.Type]string, stability func(F) string) {
	keys := make([]string, 0, len(m))
	byName := map[string]F{}
	for k, f := range m {
		keys = append(keys, k.String())
		byName[k.String()] = f
	}
	sort.Strings(keys)
	for _, k := range keys {
		f := byName[k]
		fmt.Fprintf(sb, "C %s %s %s|%s|%s\n", kind, k, f.Type(), modules[f.Type()], stability(f))
		g.root(sb, kind+"/"+k, f.CreateDefaultConfig())
	}
}

func main() {
	f, err := components()
	if err != nil {
		panic(err)
	}
	g := &gen{ids: map[reflect.Type]int{}, lines: map[int][]string{}}
	var defaults strings.Builder

	roots(g, &defaults, "receivers", f.Receivers, f.ReceiverModules, receiverStability)
	roots(g, &defaults, "processors", f.Processors, f.ProcessorModules, processorStability)
	roots(g, &defaults, "exporters", f.Exporters, f.ExporterModules, exporterStability)
	roots(g, &defaults, "connectors", f.Connectors, f.ConnectorModules, connectorStability)
	roots(g, &defaults, "extensions", f.Extensions, f.ExtensionModules, extensionStability)
	g.root(&defaults, "service", service.Config{Telemetry: f.Telemetry.CreateDefaultConfig()})
	g.root(&defaults, "telemetry/traces_v02", tracesConfigV020{})
	g.root(&defaults, "telemetry/metrics_v02", metricsConfigV020{})
	g.root(&defaults, "telemetry/logs_v02", logsConfigV020{})
	g.root(&defaults, "raw_configs", map[component.ID]map[string]any(nil))
	g.root(&defaults, "opaque_map", opaqueMap(nil))

	var out strings.Builder
	featuregate.GlobalRegistry().VisitAll(func(gate *featuregate.Gate) {
		fmt.Fprintf(&out, "G %s|%s|%t|%s|%s|%s|%s\n", gate.ID(), gate.Stage(), gate.IsEnabled(), gate.FromVersion(), gate.ToVersion(), gate.ReferenceURL(), gate.Description())
	})
	for i := range g.order {
		for _, l := range g.lines[i] {
			out.WriteString(l + "\n")
		}
	}
	out.WriteString(defaults.String())
	out.WriteString(gated(f, g, defaults.String(), "pkg.exporterhelper.queueBatchEnabled"))
	if _, err := os.Stdout.WriteString(out.String()); err != nil {
		panic(err)
	}
}

// gated renders the defaults that differ once gate is enabled, as "D kind/name@gate …" lines.
func gated(f otelcol.Factories, g *gen, base, gate string) string {
	if err := featuregate.GlobalRegistry().Set(gate, true); err != nil {
		panic(err)
	}
	var changed strings.Builder
	roots(g, &changed, "receivers", f.Receivers, f.ReceiverModules, receiverStability)
	roots(g, &changed, "processors", f.Processors, f.ProcessorModules, processorStability)
	roots(g, &changed, "exporters", f.Exporters, f.ExporterModules, exporterStability)
	roots(g, &changed, "extensions", f.Extensions, f.ExtensionModules, extensionStability)
	known := map[string]bool{}
	for l := range strings.Lines(base) {
		known[l] = true
	}
	var out strings.Builder
	for l := range strings.Lines(changed.String()) {
		if known[l] || !strings.HasPrefix(l, "D ") {
			continue
		}
		parts := strings.SplitN(l, " ", 3)
		fmt.Fprintf(&out, "D %s@%s %s", parts[1], gate, parts[2])
	}
	return out.String()
}
