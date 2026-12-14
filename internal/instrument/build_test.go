package instrument_test

import (
	"encoding/json"
	"go/build"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chrisprijic/goracle/internal/instrument"
	"github.com/chrisprijic/goracle/internal/ownership"
)

const production = `package sample
import ("strings";"time";"unicode";"example.org/sample/dep")
type Flag bool
type Num int
type Response struct{ OK bool; Code Num }
var ready=true
var steps int
func effect() bool {steps++;return true}
func Once(x bool) bool {return x && effect()}
func Record() Response{ return Response{OK:true,Code:Num(3)} }
func Compare[T ~int](a,b T)Flag{return a<b}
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
`

const tester = `package sample
import ("testing";"os";"github.com/chrisprijic/goracle/site")
func TestSemantics(t *testing.T){
 site.Begin(0)
 if !ready||!bool(Compare(1,2))||bool(Compare(2,2))||Count(3)!=5||!bool(Ready(false))||!Empty(nil)||Literal(5)!=5{t.Fatal("changed evaluation")}
 if n,ok:=Forward();n!=1||!ok{t.Fatal("changed pair")}
 if Record()!=(Response{true,3}){t.Fatal("changed record")}
 if Shadow().buf.n!=2||Fold('a')!='A'||Mask(40)!=1<<40-1{t.Fatal("changed shadowed or shifted value")}
 if Lines("a\nb")!=2||Hidden()!=4{t.Fatal("changed a value of an unimported type")}
 if Once(false)!=(os.Getenv("GORACLE_MUTANT")!=""){t.Fatal("wrong logical operator")}
 if steps!=0 && os.Getenv("GORACLE_MUTANT")=="" {t.Fatal("lost short circuit")}
 Called()
 if os.Getenv("GORACLE_MUTANT")=="" && (steps!=1||!Once(true)||steps!=2){t.Fatal("repeated side effect")}
 st:=site.End()
 if len(st.Hits)==0||st.Work==0||st.Clocked{t.Fatalf("bad telemetry: %+v",st)}
 site.Begin(0);_ = Time(); if !site.End().Clocked{t.Fatal("wall clock not detected")}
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
		graph, err := ownership.Analyze(dir)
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
	var shadowed int
	ops := map[string]bool{}
	for i, s := range sites {
		if s.Key != moved[i].Key || s.Line+1 != moved[i].Line {
			t.Fatalf("unstable key %v", s)
		}
		ops[s.Operator] = true
		if s.Function == "Fraction" && s.From == "<" && s.Outside == "" {
			t.Error("missing evidence for integral input")
		}
		if s.Function == "Shadow" && s.Operator == "field-drop" && s.From == "buf" || s.Function == "Fold" && s.Operator == "value-zero" {
			shadowed++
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
		if s.Function == "Once" && s.From == "&&" {
			logical = s.ID
		}
		if s.Function == "Both" && s.From == "&&" && s.Evidence != "dead code" {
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
	if !masked {
		t.Error("no site for arithmetic on an untyped shift")
	}
	if shadowed != 2 {
		t.Errorf("%d of 2 sites whose type a local variable shadows", shadowed)
	}
	if !imported {
		t.Error("no site for a call whose type needs a new import")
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
		cmd := exec.Command(filepath.Join(dir, "run.test"))
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GORACLE_MUTANT="+id)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s %v: %s", id, err, out)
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
			dir, out := t.TempDir(), t.TempDir()
			write := func(path string, b []byte) {
				if err := os.WriteFile(path, b, 0600); err != nil {
					t.Fatal(err)
				}
			}
			write(filepath.Join(dir, "go.mod"), []byte("module example.org/corpus\n\ngo 1.26.0\n\nrequire github.com/chrisprijic/goracle v0.0.0\nreplace github.com/chrisprijic/goracle => "+root+"\n"))
			files := map[string][]byte{}
			for _, name := range pkg.GoFiles {
				b, err := os.ReadFile(filepath.Join(src, name))
				if err != nil {
					t.Fatal(err)
				}
				write(filepath.Join(dir, name), b)
				files[name] = b
			}
			graph, err := ownership.Analyze(dir)
			if err != nil {
				t.Fatal(err)
			}
			overlay, sites, err := instrument.Build(graph, files)
			if err != nil || len(sites) == 0 {
				t.Fatalf("%d sites: %v", len(sites), err)
			}
			replace := map[string]string{}
			for name, b := range overlay {
				write(filepath.Join(out, name), b)
				replace[filepath.Join(dir, name)] = filepath.Join(out, name)
			}
			spec, err := json.Marshal(map[string]any{"Replace": replace})
			if err != nil {
				t.Fatal(err)
			}
			write(filepath.Join(out, "overlay.json"), spec)
			cmd := exec.Command("go", "build", "-overlay", filepath.Join(out, "overlay.json"), ".")
			cmd.Dir = dir
			if b, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%d sites, %v:\n%s", len(sites), err, b)
			}
		})
	}
}
