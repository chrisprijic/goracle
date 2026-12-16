// Package oracletest holds helpers that other fixture packages import.
package oracletest

import (
	"testing"

	"github.com/chrisprijic/goracle"
)

// RegisterOwn registers a subtest that it writes.
func RegisterOwn(t *testing.T) {
	t.Run("own", func(t *testing.T) {
		if 1+1 != 2 {
			t.Error("arithmetic")
		}
	})
}

// Run skips a slow test under -short.
func Run(t *testing.T, d goracle.Declaration) {
	if testing.Short() {
		t.Skip("slow")
	}
	goracle.Run(t, d)
}
