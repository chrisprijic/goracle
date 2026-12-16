package instrument_test

import (
	"encoding/json"
	"go/build"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle/internal/evidence"
	"github.com/chrisprijic/goracle/internal/instrument"
	"github.com/chrisprijic/goracle/internal/ownership"
)

const production = `package sample
import ("context";"fmt";"strings";"time";"unicode";"example.org/sample/dep";"github.com/chrisprijic/goracle/probe";p "github.com/chrisprijic/goracle/probe";. "github.com/chrisprijic/goracle/probe")
type Flag bool
type Num int
type Response struct{ OK bool; Code Num }
var ready=true
var steps int
func effect() bool {steps++;return true}
func Once(x bool) bool {return x && effect()}
func Record() Response{ return Response{OK:true,Code:Num(3)} }
func Compare[T ~int](a,b T)Flag{return a<b}
func Sum[T ~int | ~float64](a, b T) T { a += b; return a + b }
func Join[T ~int | ~string](a, b T) T { return a + b }
func Count(n Num)Num{ for i:=0;i<2;i++{ n+=1 };return n }
func Ready(x Flag)Flag{if !x{return true};return x}
func Empty(x *int)bool{return x==nil}
func Time()int64{return time.Now().Unix()}
func Called(){effect()}
func Both(x bool)bool{return x && x}
func Fraction(n int)bool{return float64(n)<0.5}
func Literal(x int)int{const n=3;var a [n+1]int;a[0]=x;return a[0]}
func Pair()(int,bool){return 1,true}
func Forward()(int,bool){return Pair()}
type buf struct{ n int }
type Holder struct{ buf buf }
func Shadow() Holder { buf := buf{n: 2}; return Holder{buf: buf} }
func Mask(bits uint) uint64 { var n uint64; n = 1<<bits - 1; return n }
func Fold(r rune) rune { rune := []rune{r}; return unicode.SimpleFold(rune[0]) }
func Lines(s string) int { n := 0; for range strings.SplitSeq(s, "\n") { n++ }; return n }
func Hidden() int { h := dep.New(); return h.N }
func Probed(ctx context.Context, x bool) { probe.Report(ctx, "a", !x); p.Report(ctx, "b", !x); Report(ctx, "c", !x) }
type Prober struct{}
func (Prober) Report(x bool) bool { return x }
func Probe(x bool) bool { return x }
func Own(x bool) bool { return Probe(!x) && Prober{}.Report(!x) }
func Same(n int) bool { if n > 0 { return false }; return false }
func Differ(n int) bool { if n > 0 { return true }; return false }
func Recovered() (s string) { defer func() { s = fmt.Sprint(recover()) }(); panic("stop") }
func Caught(x bool) (ok bool) { defer func() { ok = x && recover() != nil }(); panic("stop") }
func Scoped(n int) bool { ok := false; if ok := n > 0; ok { return ok }; return ok }
`

const tester = `package sample
import ("context";"testing";"os";"github.com/chrisprijic/goracle")
func TestSemantics(t *testing.T){
 if !ready||!bool(Compare(1,2))||bool(Compare(2,2))||Count(3)!=5||!bool(Ready(false))||!Empty(nil)||Literal(5)!=5{t.Fatal("changed evaluation")}
 if n,ok:=Forward();n!=1||!ok{t.Fatal("changed pair")}
 if Record()!=(Response{true,3}){t.Fatal("changed record")}
 if Shadow().buf.n!=2||Fold('a')!='A'||Mask(40)!=1<<40-1{t.Fatal("changed shadowed or shifted value")}
 if Lines("a\nb")!=2||Hidden()!=4{t.Fatal("changed a value of an unimported type")}
 if Recovered()!="stop"||!Caught(true){t.Fatal("changed recover")}
 if Sum(1,2)!=5||Join("a","b")!="ab"{t.Fatal("changed generic arithmetic")}
 if Once(false)!=(os.Getenv("GORACLE_MUTANT")!=""){t.Fatal("wrong logical operator")}
 if steps!=0 && os.Getenv("GORACLE_MUTANT")=="" {t.Fatal("lost short circuit")}
 Called()
 if os.Getenv("GORACLE_MUTANT")=="" && (steps!=1||!Once(true)||steps!=2){t.Fatal("repeated side effect")}
}
func TestTelemetry(t *testing.T){
 unit:=func(id string,f func()) goracle.Property[int,goracle.Trace]{
  return goracle.Property[int,goracle.Trace]{ID:id,Law:goracle.Law{Statement:"s",Authority:"a",Limits:"l"},Owns:[]string{"sample.go"},
   Histories:goracle.Enumerated[int]{Cases:[]int{0}},Label:func(int)string{return "once"},
   Model:func(int,goracle.Trace)goracle.Trace{return goracle.Trace{{Checkpoint:"done",Value:0}}},
   Driver:func(_ context.Context,_ int,observe goracle.Observe)error{f();observe("done",0);return nil},
   Check:goracle.Exact[int]}
 }
 goracle.Run(t,unit("count",func(){Count(3)}),unit("clock",func(){Time()}))
}
`

func TestTypedOverlay(t *testing.T) {
	dir := t.TempDir()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	write := func(path, s string) {
		if err := os.WriteFile(filepath.Join(dir, path), []byte(s), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module example.org/sample\n\ngo 1.26.0\n\nrequire github.com/chrisprijic/goracle v0.0.0\nreplace github.com/chrisprijic/goracle => "+root+"\n")
	write("sample_test.go", tester)
	if err := os.MkdirAll(filepath.Join(dir, "dep/internal/hid"), 0700); err != nil {
		t.Fatal(err)
	}
	write("dep/internal/hid/hid.go", "package hid\ntype T struct{ N int }\n")
	write("dep/dep.go", "package dep\nimport \"example.org/sample/dep/internal/hid\"\nfunc New() hid.T { return hid.T{N: 4} }\n")
	build := func(src string) ([]byte, []instrument.Mutation) {
		write("sample.go", src)
		graph, err := ownership.Analyze(t.Context(), dir)
		if err != nil {
			t.Fatal(err)
		}
		files, ms, err := instrument.Build(graph, map[string][]byte{"sample.go": []byte(src)})
		if err != nil {
			t.Fatal(err)
		}
		return files["sample.go"], ms
	}
	code, sites := build(production)
	_, moved := build("\n" + production)
	build(production)
	if len(moved) != len(sites) {
		t.Fatal("site count changed")
	}
	var logical string
	var masked, imported bool
	var shadowed, own, same, generic int
	ops := map[string]bool{}
	for i, s := range sites {
		if s.Key != moved[i].Key || s.Line+1 != moved[i].Line {
			t.Fatalf("unstable key %v", s)
		}
		// A key is readable: the statement's tokens, as upstream's anchor is
		// (report.mjs lines 17 to 21).
		if s.Function == "Compare" && s.Operator == "binary-swap" && s.Key != "sample.go#Compare:binary-swap:return a < b" {
			t.Errorf("key %q", s.Key)
		}
		ops[s.Operator] = true
		if s.Function == "Fraction" && s.Original == "<" && s.Outside == "" {
			t.Error("missing evidence for integral input")
		}
		if s.Function == "Shadow" && s.Operator == "field-drop" && s.Original == "buf" || s.Function == "Fold" && s.Operator == "value-zero" {
			shadowed++
		}
		if s.Function == "Join" && s.Operator == "arithmetic-swap" {
			t.Errorf("a swap to - on a type parameter that allows strings: %+v", s)
		}
		if s.Function == "Sum" && s.Operator == "arithmetic-swap" {
			generic++
		}
		if s.Function == "Mask" && s.Operator == "arithmetic-swap" {
			masked = true
		}
		if s.Function == "Lines" && s.Operator == "value-zero" {
			imported = true
		}
		if s.Function == "Hidden" && s.Operator == "value-zero" {
			t.Error("imported an internal package from outside its tree")
		}
		if s.Function == "Probed" {
			t.Errorf("a site in a probe call: %+v", s)
		}
		if s.Function == "Own" && s.Operator == "drop-not" {
			own++
		}
		if s.Function == "Same" && s.Evidence == "dead code" {
			same++
		}
		// Scoped's two returns read two variables of one name.
		if (s.Function == "Differ" || s.Function == "Scoped") && s.Evidence == "dead code" {
			t.Errorf("dead code in an if whose branches differ: %+v", s)
		}
		if s.Function == "Once" && s.Original == "&&" {
			logical = s.ID
		}
		if s.Function == "Both" && s.Original == "&&" && s.Evidence != "dead code" {
			t.Error("no redundant expression evidence")
		}
	}
	for _, op := range []string{"arithmetic-swap", "field-drop", "value-zero", "return-zero", "delete-call", "drop-not", "bool-flip", "binary-swap", "if-true", "if-false", "loop-false"} {
		if !ops[op] {
			t.Errorf("missing %s", op)
		}
	}
	if logical == "" {
		t.Fatal("no logical site")
	}
	if generic != 2 {
		t.Errorf("%d of 2 arithmetic sites on a numeric type parameter", generic)
	}
	if !masked {
		t.Error("no site for arithmetic on an untyped shift")
	}
	if shadowed != 2 {
		t.Errorf("%d of 2 sites whose type a local variable shadows", shadowed)
	}
	if !imported {
		t.Error("no site for a call whose type needs a new import")
	}
	// Both of Same's branches return false: no forced outcome of its if, nor
	// the swap of its comparison, can show.
	if same != 3 {
		t.Errorf("%d of 3 sites in an if with the same branches are dead code", same)
	}
	if own != 2 {
		t.Errorf("%d of 2 sites in calls of the package's own Probe and Report", own)
	}
	write("generated.txt", string(code))
	overlay, _ := json.Marshal(map[string]any{"Replace": map[string]string{filepath.Join(dir, "sample.go"): filepath.Join(dir, "generated.txt")}})
	write("overlay.json", string(overlay))
	cmd := exec.Command("go", "test", "-vet=off", "-c", "-cover=false", "-overlay=overlay.json", "-o", "run.test", ".")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s\n%s", err, out, code)
	}
	for _, id := range []string{"", logical} {
		evidenceDir := t.TempDir()
		cmd := exec.Command(filepath.Join(dir, "run.test"))
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GORACLE_MUTANT="+id, "GORACLE_EVIDENCE_DIR="+evidenceDir)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s %v: %s", id, err, out)
		}
		if id != "" {
			continue
		}
		units, _, err := evidence.Read(evidenceDir)
		if err != nil {
			t.Fatal(err)
		}
		records := make(map[string]evidence.Record)
		for _, u := range units {
			records[u.Test] = u.Record
		}
		if r := records["TestTelemetry/count/once"]; len(r.Hits) == 0 || r.Work == 0 || r.Clocked {
			t.Fatalf("bad telemetry: %+v", r)
		}
		if !records["TestTelemetry/clock/once"].Clocked {
			t.Fatal("wall clock not detected")
		}
	}
	if s, err := os.ReadFile(filepath.Join(dir, "sample.go")); err != nil || string(s) != production {
		t.Fatal("source changed")
	}
}

// TestStdlibCorpus instruments real packages and compiles every overlay.
// The first four each failed to compile before their fix.
func TestStdlibCorpus(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"regexp/syntax", "debug/dwarf", "compress/bzip2", "compress/lzw", "compress/flate", "encoding/csv", "go/printer", "text/template/parse"} {
		t.Run(path, func(t *testing.T) {
			t.Parallel()
			src := filepath.Join(build.Default.GOROOT, "src", path)
			pkg, err := build.ImportDir(src, 0)
			if err != nil {
				t.Skip(err)
			}
			for _, imp := range pkg.Imports {
				if strings.Contains("/"+imp+"/", "/internal/") {
					t.Skipf("imports %s, which only the standard library may", imp)
				}
			}
			dir := t.TempDir()
			write := func(name string, b []byte) {
				if err := os.WriteFile(filepath.Join(dir, name), b, 0600); err != nil {
					t.Fatal(err)
				}
			}
			write("go.mod", []byte("module example.org/corpus\n\ngo 1.26.0\n\nrequire github.com/chrisprijic/goracle v0.0.0\nreplace github.com/chrisprijic/goracle => "+root+"\n"))
			for _, name := range pkg.GoFiles {
				b, err := os.ReadFile(filepath.Join(src, name))
				if err != nil {
					t.Fatal(err)
				}
				write(name, b)
			}
			spec, sites := instrumented(t, dir, pkg.GoFiles...)
			if len(sites) == 0 {
				t.Fatal("no sites")
			}
			cmd := exec.Command("go", "build", "-overlay", spec, ".")
			cmd.Dir = dir
			if b, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%d sites, %v:\n%s", len(sites), err, b)
			}
		})
	}
}
