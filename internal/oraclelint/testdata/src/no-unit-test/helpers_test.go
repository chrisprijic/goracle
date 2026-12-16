package quota_test

import (
	"fmt"
	"testing"

	"fixture/no-unit-test"
	"github.com/chrisprijic/goracle"
)

func registerAll(t *testing.T) {
	t.Helper()
	goracle.Run(t, p)
}

func checkDo(t *testing.T) {
	if quota.Do() != 1 {
		t.Error("Do")
	}
}

func checkCases(t *testing.T) {
	for _, n := range []int{1, 2} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			if quota.Do() != 1 {
				t.Error("Do")
			}
		})
	}
}

func each(t *testing.T, body func(*testing.T)) {
	for _, name := range []string{"a", "b"} {
		t.Run(name, body)
	}
}
