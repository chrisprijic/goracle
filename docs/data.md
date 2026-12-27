# Data in histories and observations

Read this when a history or an observed value fails as data, when a replay token will not decode, or when you change `internal/data`.

Package `internal/data` decides what a history or an observation may hold. It follows the data rules of upstream `oracle-property.ts` (`encodeData`, `snapshotOf`, and `reportText`) and maps them to Go types. One canonical JSON encoding defines the domain. `Encode` accepts exactly the values that are data. Two values of one type are equal when their encodings are the same bytes. Package `gen` imports nothing from goracle, so it compares values and orders map keys with code of its own. `internal/data/gen_test.go` checks that the two agree on data.

| Function | Result |
| --- | --- |
| `Clone[T](v T) (T, error)` | A deep copy of `v`, or a `*data.Error` when `v` is not data. |
| `EqualChecked(a, b any) (bool, error)` | True when `a` and `b` have the same dynamic type and the same encoding, and every interface inside them holds the same dynamic type. A value past the limit on either side returns the limit error, even when the types differ. Otherwise a value outside the domain compares with `reflect.DeepEqual`. |
| `Equal(a, b any) bool` | `EqualChecked` without the error. A value past the limit is never equal. |
| `Encode(v any) ([]byte, error)` | The canonical encoding of `v` under its dynamic type. |
| `EncodeTyped[T](v T) ([]byte, error)` | The canonical encoding of `v` under its static type `T`, which `Decode` reads back into a `T`. |
| `Decode(b []byte, dst any) error` | Replaces `*dst` with the value that `b` encodes. |
| `Frame(cp string, v any) ([]byte, error)` | One observation as bytes for comparison and digests: the checkpoint, the dynamic type's full name, and the encoding, each after its length as a uvarint. A frame holds type names, not types, so two function-local types of one name can give the same frame. |
| `Display(v any) string` | The encoding for a report, at most 2,000 bytes with the ellipsis. A value that is not data shows as `<type: path: reason>`. |
| `Inspect(v any) string` | Any value, data or not, in Go composite literal syntax with full package paths, at most 2,000 bytes with the ellipsis. |

None of these functions calls a method on the value it reads. `MarshalJSON`, `UnmarshalJSON`, `MarshalText`, `String`, `GoString`, `Error`, `Format`, and `IsZero` never run.

`Inspect` prints a pointer as `&` and its target, a pointer, map, or slice met again inside itself as `<cycle>`, a func as `<func T>`, and a channel as `<chan T>`. It sorts map entries by the text of their keys and includes unexported fields. Its work is bounded whatever the value: one call spends at most 8,000 units, one for each value it visits, taken before it descends, and one for each byte of map key it writes in order to sort the keys. A value reached past that prints as `…`, and a map whose keys spend the rest prints as `T{…}`, whatever order Go iterates it in. It quotes no more of a string than its text can show.

## What counts as data

| Go value | Data when |
| --- | --- |
| `bool`, integers, `uintptr`, strings | Always. A string may hold invalid UTF-8. |
| `float32`, `float64` | Always, including NaN, the infinities, and -0. |
| Pointers | Nil is data. A non-nil pointer is data when its target is data and does not encode as `null`, so `&nilSlice` is not data. |
| Slices, arrays | Every element is data. A nil slice and an empty slice are different data. |
| Maps | Every key and value is data. When several are not, the error does not follow Go's random map order. A key that is not data is reported before any value, a limit before any other key, and otherwise the error with the first text. Among values, the value of the first key in sorted order is reported. |
| Interfaces | The dynamic value is data, and its type name stands for no other type in the same value. Nil is data. |
| Structs | Every field in the `encoding/json` form is data, and every other field holds its zero value. |
| Complex numbers, channels, funcs, `unsafe.Pointer` | Never. |

A struct's JSON form follows `encoding/json`: exported fields, `json` tag names, promoted fields of embedded structs, and its rules for conflicting names. A field outside that form must be zero, because leaving it out of the encoding would lose it. Such fields include unexported fields, fields tagged `json:"-"`, fields that another field hides, and unexported embedded pointers. An unexported embedded pointer must be nil even when a `json` tag names it, because reflection can neither allocate nor set it, so `Clone` would drop it and `Decode` could not rebuild it. A zero `sync.Mutex` is data, and so is a zero `time.Time`. Any other `time.Time` is not, also one a struct embeds by value or by pointer, and its error says what to record instead:

```text
At: time.Time is not data; record UnixNano() or a duration instead
```

A non-nil embedded pointer must write at least one promoted field. `Decode` allocates an embedded pointer only when it reads a field through it, so a non-nil one whose fields are all omitted would come back nil:

```text
Quiet: a non-nil embedded pointer whose fields are all omitted is not data: its encoding cannot tell it from nil
```

These rules, with the one type per name below make the encoding exact. Two data values of one type with the same encoding decode to values that encode the same, and a decoded value encodes to the bytes it came from, so a saved replay token holds the history that failed, when it decodes at all (see the limits below and named types in interfaces).

An encoding does not keep identity. A history that reaches one pointer or map twice would decode to two copies, and a rebuilt `io.EOF` would no longer match the sentinel, so production code could take another branch on the decoded history. Neither kind of history gets a saved token. `data.Shares(v)` reports the first kind, and `Decode` refuses the second.

A value that refers to itself through a pointer, map, or slice is a cycle and is not data. Data nested more than 10,000 levels deep fails with an error that wraps `data.ErrLimit`, because a Go stack overflow cannot be recovered. An interface adds no level, because it always holds a concrete value, so `Clone[any](v)`, `Encode(v)` and `EncodeTyped` count the same depth for the same value. `Decode` reports JSON nested more than 10,000 arrays and objects deep the same way. The two limits count different things. A map in the array-of-pairs form takes two JSON levels for one Go level, so a deep value can encode and then fail to decode with `ErrLimit`. A replay token is saved only after its bytes decode and encode again to the same bytes, so such a history gets no token. A limit error is not a `*data.Error`: the value may be data that the codec cannot handle, so callers report it as a framework limit.

## Encoding

Ordinary data encodes exactly as `json.Marshal` encodes it, so replay tokens written by `json.Marshal` still decode and re-encode to the same bytes. The differential test in `internal/data/wire_test.go` checks this. Other data uses the smallest form JSON can hold:

| Value | Form | Example |
| --- | --- | --- |
| NaN, +Inf, -Inf | A JSON string where a float is expected | `{"F":"NaN","G":"+Inf"}` |
| -0 | The number `-0`, as `json.Marshal` writes it | `-0` |
| A string with invalid UTF-8 | An array of its bytes | `[97,255,98]` |
| A map whose keys are not strings or integers, or whose string keys hold invalid UTF-8 | An array of `[key, value]` pairs, sorted by their encodings | `[["NaN","y"],[1.5,"x"]]` |
| An interface value that JSON would lose | `{"$type": name, "$value": encoding}` | `{"$type":"int","$value":1}` |

Map keys sort as `encoding/json` sorts them, so encoding the same data always gives the same bytes in any process. `omitempty` and `omitzero` leave out only a zero value, so an empty non-nil slice and -0 stay in the encoding.

### Interface values

An empty interface such as `any` holds `bool`, `float64`, `string`, `[]any`, and `map[string]any` as plain JSON, because `json.Unmarshal` rebuilds those types. Every other dynamic value is tagged with its type name. Tags also cover the values of those five types that plain JSON would read back as something else: a nil `[]any`, a NaN or infinite `float64`, a string with invalid UTF-8, and a `map[string]any` that is nil, has a `"$type"` key, or has a key with invalid UTF-8. An interface with methods, such as `error` or a history's `Op` interface, tags every non-nil value.

```text
[{"$type":"int","$value":1},1.5,"s",null,{"$type":"[]int","$value":[3]}]
```

Type names use full package paths at every level, such as `example.com/quota.Spend` and `struct { X *html/template.Template }`, so two types that Go prints alike still get different names. A struct's name lists every field by name, and an embedded field as `Name = Type`, so two structs that embed one type through the aliases `East` and `West` get the names `struct { East = example.com/b.Badge }` and `struct { West = example.com/b.Badge }`. Reflection cannot tell two function-local types of one name apart, such as a `type op struct` that each of two tests declares. One value that holds both is not data:

```text
[1]: two types share the name example.com/quota.op, which reflection cannot tell apart
```

Two values that each hold one of them are data, and `EqualChecked` finds them different. Their frames, and so any digest of them, hold only the name and can be the same bytes.

`Encode` takes `any`, so it sees an interface type only when the interface sits inside another value. To keep the type of a variable that is itself an interface, encode it with `EncodeTyped(op)`, which encodes under the static type, and decode with `Decode(b, &op)`. `EncodeTyped` is also the way to save any history: `Encode(&h)` rejects a nil `h`, because a non-nil pointer to a nil value is not data.

### Errors

The standard library builds `errors.New`, `fmt.Errorf` with `%w`, and `errors.Join` errors from unexported fields. `internal/data` reads those fields without calling `Error`, and encodes them by field name. `Decode` builds none of them, because code tells such errors apart by identity with `errors.Is`, which a copy loses.

```text
{"$type":"*fmt.wrapError","$value":{"msg":"spend 5: over budget","err":{"$type":"*errors.errorString","$value":{"s":"over budget"}}}}
```

Other error types are data under the struct rules. `*fs.PathError` and an error struct with exported fields qualify. `*json.SyntaxError` keeps its message in an unexported field and does not qualify. Record such an error as its message or code.

Two errors are equal when their types and data match. The type plays the part of an upstream error's `name`, so `fmt.Errorf("a: %w", io.EOF)` does not equal `errors.New("a: EOF")`.

## Clone

`Clone` checks `v` with the encoder, then copies it. Pointers and maps that appear twice in `v` appear twice in the copy as one new pointer or map. Slices are copied separately.

`Clone` shares error values that sit in interfaces instead of copying them. Go errors are immutable by convention, and sharing keeps `errors.Is` and `errors.As` working against sentinel errors in a cloned trace. If production code changes an error after returning it, a clone sees the change.

## Decode

`Decode` reads what `Encode` writes and what `json.Marshal` writes for ordinary data. It replaces the destination instead of merging into it. These inputs fail with a `*data.Error` that names the path:

- An object key that matches no field. Field names match exactly, not case-insensitively as in `encoding/json`.
- Bytes after the JSON value.
- An integer that does not fit its type.
- An untagged value where an interface with methods is expected.
- A tag that names a type this process cannot build.

Go cannot look up a type by name at run time. `Decode` builds the predeclared boolean, string, integer, and float types, `error`, and pointers, slices, arrays, and maps of those types. A named type in an interface, such as `Spend` in a `[]Op` history, cannot be built in another process and produces this diagnostic.

```text
[0]: type example.com/quota.Spend cannot be built from its name in this process
```

Concrete histories decode as they are. A failing history that holds a named type or an error behind an interface prints no saved token. Its Replay line replays it by seed and path instead, or its Rerun line when it is a case or a fixed history.

## Limits

- NaN payload bits are not data. Every NaN encodes as `"NaN"` and decodes as `math.NaN()`.
- Types whose JSON comes from their methods, such as `time.Time`, `json.Number`, and `json.RawMessage`, encode by their Go structure instead. A replay token that `json.Marshal` wrote for them does not round trip.
- An interior pointer into another value, such as `&s.X` beside `&s`, is copied separately from that value.
- Shared subtrees are encoded once per path. Data with many shared references can encode slowly.
- An anonymous struct, or a named type such as `*fs.PathError` or `syscall.Errno`, does not decode in another process when it sits behind an interface.
