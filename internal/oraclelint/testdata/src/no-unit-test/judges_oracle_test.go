package quota_test

import (
	"os"
	"testing"

	"fixture/no-unit-test"
	"github.com/chrisprijic/goracle"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/suite"
)

// Setup may surround a registration, but a test may not judge by itself.

func TestAlsoChecks(t *testing.T) {
	goracle.Run(t, p)
	if quota.Do() != 1 {
		t.Error("Do")
	}
}

func TestAssertion(t *testing.T) {
	goracle.Run(t, p)
	assert.Equal(t, 1, quota.Do())
}

func TestCheckFirst(t *testing.T) {
	if quota.Do() != 1 {
		t.Fatal("Do")
	}
	goracle.Run(t, p)
}

func TestGuardAfterRun(t *testing.T) {
	goracle.Run(t, p)
	if _, err := os.Stat("quota"); err != nil {
		t.Fatal(err)
	}
}

// suite.Run is not the framework's Run.
func TestSuite(t *testing.T) { suite.Run(t, new(quotaSuite)) }

type quotaSuite struct{ suite.Suite }

func TestNothingToRun(t *testing.T) { goracle.Run(t) }
