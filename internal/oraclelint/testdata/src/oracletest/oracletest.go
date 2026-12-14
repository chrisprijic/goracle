// Package oracletest holds helpers that other fixture packages import.
package oracletest

import "testing"

// RegisterOwn registers a subtest that it writes.
func RegisterOwn(t *testing.T) {
	t.Run("own", func(t *testing.T) {
		if 1+1 != 2 {
			t.Error("arithmetic")
		}
	})
}
