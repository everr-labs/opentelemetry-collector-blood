# yamlv4

A Blood port of the parts of `go.yaml.in/yaml/v4` v4.0.0 that the OpenTelemetry collector uses:
`yaml.Unmarshal(b, &v)` into an `any`, and `yaml.Marshal(v)` of the values that produces, both with
default options. Values, error text and output are the same bytes as Go's.

No dependencies, no capabilities.

## API

```
pub fn load(src: [u8]) -> Value fails { LoadError }   // LoadError { msg }: err.Error()
pub fn marshal(v: Value) -> str                       // string(yaml.Marshal(v))
pub fn go_type_name(v: Value) -> str                  // %T
pub fn go_sprint(v: Value) -> str                     // %v
pub fn go_sprint_bytes(v: Value) -> Vec<u8>           // %v, exact when strings are not UTF-8

pub enum Value {
    Null, Bool(bool), Int(i64), Int64(i64), Uint64(u64), Float(f64), Str(str), RawStr(Vec<u8>),
    Time(Timestamp), Duration(i64), List(Vec<Value>), NilList, Map(Mapping),
}
pub struct Timestamp { sec: i64, nsec: u32, offset: i32, zone: Zone }   // Zone: Utc, Local, Fixed
```

- `RawStr` is a Go string that is not UTF-8. Only `!!binary` loads as one.
- `NilList` is a nil `[]any`; `Mapping.new_nil(general)` is a nil map. `load` produces neither, and
  never `Int64` or `Duration`.

Reading a tree without cloning:

- `Value.len`, `at(i)`, `key_at(i)`, `get(key)`, `children()`, `child_keys()`, and
  `Value.key_eq(a, b)` for Go map key equality.
- `Mapping` keeps document order. `is_general()` tells `map[any]any` from `map[string]any`.
  - Making one: `new`, `new_general`, `new_nil`.
  - Looking: `len`, `is_empty`, `is_nil`, `keys`, `values`, `key_str(i)`, `key_at(i)`, `value_at(i)`,
    `find`, `find_key`, `contains`, `get`.
  - Changing: `get_mut(key)` (a slice of one value, empty when absent), `values_mut`, `insert`,
    `insert_key`, `replace`, `remove`, `into_entries`.

Nothing recurses natively: values millions of levels deep load, print, marshal and free.

## Differential harness

`conformance/yaml` runs each input through Go and through this package and compares five things byte
for byte: the error, the typed value, the marshalled text, `%v` and `%T`.

```
git clone --depth 1 --branch data-2022-01-17 https://github.com/yaml/yaml-test-suite .work/yamlv4/yts
COLLECTOR=<collector source tree> conformance/yaml/run.sh                  # 40,000 generated cases, seed 1
COLLECTOR=<collector source tree> conformance/yaml/run.sh -n 240000 -seed 5
```

It needs `blood` and `go` on the `PATH`. `-only <group>` narrows a run, `-show <n>` prints more
mismatches, and every mismatch is written to `.work/yamlv4/run/failures`.

Results with Go 1.26.2 on darwin/arm64:

| Run | Cases | Same | Differ | Go varies |
| --- | ---: | ---: | ---: | ---: |
| Seeds 1 to 8, `-n 240000` each | 1,982,880 | 1,982,658 | 0 | 222 |

Each run repeats the same 7,860 fixed inputs: 458 collector YAML files, 4,590 yaml/v4 files and the
strings in them, 706 from yaml-test-suite, 1,807 written by hand and 299 extreme ones.

"Go varies" counts maps with keys that tie in Go's sort (`NaN`, or two timestamps when marshalling),
where Go's output depends on map iteration order. A case lands there only after Go itself has printed
the value in more than one way, one of them being exactly this package's output.

The harness sorts map entries, so document order is covered by the unit tests instead.

## Known differences

- **Equal instants in unusual zones.** With `%v`, Go orders two timestamp keys for the same instant by
  the heap address of their zones when an offset is not a whole hour between -12 and +14. The order
  changes between runs of the same Go program; this package puts such zones last, in document order.
  Reproducer: `run.sh -hand conformance/yaml/known-differences -only hand`.
- **Mixed key types.** `%v` orders keys of different types by the address of their type descriptors.
  This package uses the order found in Go 1.26 binaries, checked against the collector's own output:
  nil, string, int64, uint64, int, float64, bool, Duration, Time. Another Go version may differ.
- **Local time zone.** A `+00:00` offset is Go's `time.Local` when the process runs in UTC, and this
  package always assumes that. The harness runs Go with `TZ=UTC`.
- **Error text above 256 MiB** is cut off. Not covered by the harness.

## Tables

`unicode.blood` is generated: `cd conformance/yaml/oracle && go run ./unicodetables`.
