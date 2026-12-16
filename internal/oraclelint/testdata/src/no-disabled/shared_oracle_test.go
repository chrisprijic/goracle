// This oracle owns quota.go#Do.
//
//	quota.Do() // → 1
package quota_test

import (
	"testing"

	"fixture/oracletest"
)

// A helper named Run is read like any other, with its skip.
func TestShared(t *testing.T) { oracletest.Run(t, p) }
