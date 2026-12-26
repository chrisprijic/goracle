# Static ownership

Read this when you write an `Owns` entry, when a gap report lists a site as `uncovered`, or when you change `internal/ownership`.

Package `internal/ownership` decides from source alone which properties own a site in one Go package. It ports `owners.mjs` and `declarations.mjs` of the upstream `oracle-gaps` command. It reads the package with `go list`, `go/parser`, and `go/types`, and it needs only the standard library.

## Entry forms

An `Owns` entry names a production file of the package by its base name. A `#` and a unit name may follow.

| Entry | Lists | Owns |
| --- | --- | --- |
| `quota.go` | Every site in `quota.go`. | The same, and nothing outside it. |
| `quota.go#New` | The function `New`. | `New` and its reference tree. |
| `quota.go#Quota.Spend` | The method `Spend`. | `Spend` and its reference tree. |
| `quota.go#limit` | The package variable or constant `limit`. | `limit` and its reference tree. |
| `quota.go#init` | Every `init` function of `quota.go`. | Those and their reference trees. |

An entry lists the code whose mutants its property is obliged to catch. It owns the code where its property's kill counts. A mutant that an owner reaches and no entry lists is `uncovered` unless an owner kills it: a warning, not a gap ([gaps](gaps.md)).

A unit is a top-level declaration: a function, a method, or a package-level variable or constant. A method's unit name uses the receiver's base type, as the gap command names mutation sites. `func (s *Stack[T]) Push(v T)` is `Stack.Push`. A method declared on an alias receiver uses the alias name as written. A blank name `_` is not a unit. A type is not a unit, so `quota.go#Quota` names nothing.

`Validate` refuses an entry when any of these holds:

- The file part is not a production Go file of the package, such as a missing file, a directory, or a path with a directory.
- The file is a test file of the package.
- The file is excluded from the build by its name or build constraints.
- The entry has a `#` and the file declares no unit of that name, including an empty name.

`Validate` reports every refused entry, each prefixed with `owns entry "<entry>"`.

## What a unit entry lists and owns

A unit entry lists the unit's text and every function literal inside that text. It owns those and every unit that the text reaches through references, transitively. The tree stops at the package boundary. A whole-file entry is not followed. It lists and owns the sites of its file only.

The unit's text is a function's body or a variable's initializer. When several names share one value, as in `var low, high = split(3)`, each of them lists and owns that value, and a report files its sites under the first name that is not blank. A unit's references are:

- Every package function, method, variable, or constant that an identifier in the text uses. The use can be a call, a read, a write, a method value, a method expression, or a function passed as a value. Generic instantiations, promoted methods of embedded types, and type aliases resolve to the declared unit.
- For a method call or method value through an interface or a type parameter's constraint, the method of that name on every package-level type whose pointer method set implements the interface. A generic type is a candidate whenever its method set has the name.
- For a value of a package type that the text converts to an interface, every method in that type's method set. The conversion can be explicit, or an assignment, a variable declaration, a call argument, a return value, a composite literal element, an `append` element, or a channel send. This covers callers outside the package, such as `sort.Sort` calling `Less` or `fmt` calling `String`.

A package variable whose initializer is a table of functions owns what the table holds. So does any function that reads the variable. For example, `var ops = map[string]func(int) int{"inc": Inc}` brings `Inc` into the tree of any function that reads `ops`.

`Owns(entries, file, symbol)` and `Lists(entries, file, symbol)` answer for one site. `file` is the site's base name. `symbol` is the unit that holds the site, named as above. A site outside any unit has the empty symbol, and only a whole-file entry owns or lists it. An entry that lists a site owns it. `OwnsAny(entries, file)` answers whether the entries own the file or any unit in it, whether or not the unit holds a site.

## Declarations from tests

`Declarations` maps each top-level test to the entries it declares. A top-level test is a function `TestXxx` with one `*testing.T` parameter, where `Xxx` does not start with a lowercase letter. The map has a key only for tests that write an `Owns` field.

A test declares every value that its reference tree writes to a struct field named `Owns` whose type is a string slice. The tree is the test's text and the test-file units it reaches, by the reference rules above, across the internal and external test packages. Production files are not read. A write is a keyed or positional composite literal element, such as `goracle.Property{Owns: ...}` or a wrapper's options struct, or an assignment such as `p.Owns = ...` or `p.Owns[0] = ...`.

The reader resolves a value flow-insensitively over the test's tree. A variable or parameter holds every value that the tree assigns or passes to it. A field read holds every value that the tree writes to a field of that name. The reader resolves these forms:

- A slice literal whose elements are constant strings, such as `[]string{file + "#Run"}`.
- A variable, including a package variable, a local, a range variable, and a named result.
- A parameter of a test-file function or function literal, bound at each direct call, through function variables, and as a method receiver. A variadic parameter receives its trailing arguments.
- A field read, such as `tc.owns` in a table-driven test or `s.Owns` in a wrapper.
- `append`, `slices.Concat`, `slices.Clone`, a conversion, an index into a list of lists, and the returned value of a test-file function.

Any other form adds no entries and records a `Problem`. Examples are a call to another package, such as `strings.Fields(...)`, and a wrapper called through a map of functions. `goracle gaps` refuses a package with such a problem, since an entry it cannot read would hide gaps.

`Problems` also lists each test file that does not parse, and the first type error of each test package that does not type-check. Errors for unused variables and imports are left out. A test file that does not parse contributes no tests. A test package that does not type-check is still read. An `Owns` key in a literal of unknown type counts as a declaration, so a property whose import fails still declares its entries.

## Loading

`Analyze(dir)` takes an absolute package directory. It runs `go list -e -export -deps -test -json .` in `dir`. Imports come from export data, through each package's import map. When the package has internal test files, the dependencies that `go test` recompiles for them are type-checked from source against the test build of the package. Without internal test files, the external tests import the package from export data. Either way, the external tests and their helpers see one copy of the package under test.

`Analyze` refuses these packages:

- The directory is relative.
- `go list` fails or reports an error for the package.
- The package has cgo files.
- A production file does not parse or type-check.

Broken test files never cause a refusal.

A `Graph` is safe for concurrent use. It memoizes each unit's reference tree on first use.

## Limits

- Ownership is static. Code reached only through reflection, `go:linkname`, or a function value that enters the package from outside is not followed.
- Interface dispatch considers package-level types only. Promoted methods of types declared inside functions are not candidates.
- Declarations read only test-file code in the package. A wrapper in another package, or a method chain that builds the list, is a problem.
- An element written through another variable, as in `list := p.Owns; list[0] = ...`, is not seen. The check still validates the entries that the test registers.
- Writes in `init` or `TestMain` belong to no test unless the test's tree reaches them.
- Every struct field named `Owns` with a string-slice type is a declaration, including a type that only holds data, such as an evidence record that a test compares.
- `f(g())` with a multi-valued `g` binds no parameters.
- Export data comes from the `go` command on `PATH`. A toolchain newer than the one that built the analysis can write export data that the analysis cannot read.

## Package declarations

The public package `declarations` gives the declarations as plain data, for a tool that lists or checks a package's owners without running its tests. `declarations.Read(dir)` returns `Declarations`, whose `Tests` maps each top-level test to its entries and whose `Problems` lists what could not be read, each a `Problem` with the test, position, and reason. `declarations.ReadFile(name, src)` answers for one test file from its syntax alone, as a lint rule or an editor reads it: `OracleFile`, the union of its `Owns` entries, the last `Problem` of a list it could not read, and each candidate registration call `x.Run(t, ...)` with its byte range, its receiver text in `Config`, and each `Argument` with its range, the package variable it names in `Binding`, and its `List` class. `Named` is an `Owns` field with entries, or one that is not a list of literal strings, `Empty` a list with no entries, `Missing` a keyed literal with no `Owns`, and `Unknown` a declaration the file does not show as a literal. One file cannot tell whether `x` is `goracle` or a `Config`, so every such call is a candidate. A value is followed through the variables and constants of the file that hold one value.

Upstream's `declarations.mjs` exports three functions.

| Upstream | Go |
| --- | --- |
| `readDeclarations(ts, file)`, line 302 | `declarations.ReadFile(name, src)` for one file, and `declarations.Read(dir)` for the package, since an `Owns` value can reach a test through another test file of the package. The Go lint rule `oracle/owns` reads the package's syntax itself, so it follows values across files. |
| `cliTypeScript()`, line 362 | None. Go's parser and type checker are in the standard library, so there is no compiler copy to choose. |
| `declarationsOf(path, text, ts)`, line 381 | None. Upstream keeps the last parse for two lint rules that read the same file in turn. `goracle lint` parses each package once and shares its syntax among the rules, so there is nothing to keep. |
