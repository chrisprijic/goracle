package gen_test

import (
	"fmt"

	"github.com/chrisprijic/goracle/gen"
)

// A Version is a type of a library, which a program cannot build field by
// field.
type Version struct{ major, minor, patch int }

func ParseVersion(s string) (v Version, err error) {
	_, err = fmt.Sscanf(s, "v%d.%d.%d", &v.major, &v.minor, &v.patch)
	return v, err
}

func (v Version) String() string { return fmt.Sprintf("v%d.%d.%d", v.major, v.minor, v.patch) }

// Versions is the generator that the library offers its users. Each number
// of a version is at most max.
func Versions(max int) gen.Arbitrary[Version] {
	type numbers struct{ Major, Minor, Patch int }
	number := gen.Integer(0, max)
	return gen.MapBack(gen.StructOf[numbers](number, number, number),
		func(n numbers) Version { return Version{n.Major, n.Minor, n.Patch} },
		func(v Version) (numbers, bool) { return numbers{v.major, v.minor, v.patch}, true })
}

// VersionTexts draws versions as text, for a program that parses them and
// for a history, which a failure can then save.
func VersionTexts(max int) gen.Arbitrary[string] {
	return gen.MapBack(Versions(max), Version.String, func(s string) (Version, bool) {
		v, err := ParseVersion(s)
		return v, err == nil
	})
}

// A library brings its own generators as functions that return a
// gen.Arbitrary. A program uses them as it uses those of this package.
func Example_library() {
	type release struct {
		Version string
		Notes   string
		Yanked  bool
	}
	releases := gen.StructOf[release](VersionTexts(20), gen.LoremSentences(1), gen.Bool())
	for _, r := range gen.SampleSeed(releases, 1, 3) {
		fmt.Printf("%+v\n", r)
	}
	// Output:
	// {Version:v1.3.18 Notes:Pellentesque. Yanked:true}
	// {Version:v4.4.2 Notes:Congue vulputate mi, varius nibh sit suscipit pellentesque dolor lorem eleifend integer. Yanked:false}
	// {Version:v3.0.9 Notes:Augue aliquam, ut dui consectetuer tortor. Yanked:false}
}
