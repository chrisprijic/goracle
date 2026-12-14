// This oracle owns quota.go#Do.
//
//	quota.Do() // → 1
package quota_test

import (
	"fmt"
	"testing"

	"fixture/no-unit-test"
	"fixture/oracletest"
	"github.com/chrisprijic/goracle"
)

var p = goracle.Property[int, int]{
	ID: "p", Law: goracle.Law{Name: "one"}, Owns: []string{"quota.go#Do"},
	Histories: goracle.EnumeratedHistories[int]{Enumerated: []int{0}},
	Model:     func(int) goracle.Trace[int] { return nil },
	Driver:    func(int, *goracle.Recorder[int]) error { return nil },
}

var noModel = goracle.Property[int, int]{ID: "noModel", Law: p.Law, Owns: p.Owns, Histories: p.Histories, Driver: p.Driver}

func build() goracle.Property[int, int] { return p }

func TestRegisters(t *testing.T) { p.Run(t) }

func TestUnit(t *testing.T) {
	if quota.Do() != 1 {
		t.Errorf("Do() = %d", quota.Do())
	}
}

func TestEmpty(t *testing.T) {}

func TestParallelOnly(t *testing.T) { t.Parallel() }

func TestSubUnit(t *testing.T) {
	t.Run("arithmetic", func(t *testing.T) {
		if quota.Do()+1 != 2 {
			t.Fatal("sum")
		}
	})
}

func TestSubEmpty(t *testing.T) {
	t.Run("nothing", func(t *testing.T) {})
}

func TestSubRegisters(t *testing.T) {
	t.Run("p", func(t *testing.T) { p.Run(t) })
}

func TestHelperRegisters(t *testing.T) { registerAll(t) }

func TestHelperChecks(t *testing.T) { checkDo(t) }

func TestHelperOwn(t *testing.T) { checkCases(t) }

func TestHelperParameter(t *testing.T) {
	each(t, func(t *testing.T) { p.Run(t) })
}

func TestModuleOwn(t *testing.T) { oracletest.RegisterOwn(t) }

func TestModuleRegisters(t *testing.T) { oracletest.Shared.Run(t) }

func TestLocalHelper(t *testing.T) { local(t) }

func local(t *testing.T) {
	t.Run("local", func(t *testing.T) { t.Log(quota.Do()) })
}

func TestIncomplete(t *testing.T) {
	build().Run(t)
	noModel.Run(t)
}

func TestDeclared(t *testing.T) {
	q := goracle.Property[int, int]{ID: "q", Law: p.Law, Owns: p.Owns, Histories: p.Histories, Model: p.Model, Driver: p.Driver}
	q.Run(t)
}

func TestSkipOnly(t *testing.T) { t.Skip("later") }

func FuzzRegisters(f *testing.F) { p.Fuzz(f) }

func FuzzRaw(f *testing.F) {
	f.Fuzz(func(t *testing.T, n int) {})
}

func BenchmarkDo(b *testing.B) {
	for range b.N {
		quota.Do()
	}
}

func ExampleDo() {
	fmt.Println(quota.Do())
	// Output: 1
}

func ExampleDo_noOutput() {
	fmt.Println(quota.Do())
}

// go test runs neither: a lower-case letter follows the prefix.
func Testable(t *testing.T) { t.Log(quota.Do()) }

func Testüber(t *testing.T) { t.Log(quota.Do()) }

func TestÜber(t *testing.T) { t.Log(quota.Do()) }
