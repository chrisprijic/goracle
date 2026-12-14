// This oracle owns quota.go#Quota.Spend.
//
//	quota.New(1).Spend(1) // → balance 0
package quota_test

import (
	"slices"
	"testing"

	"github.com/chrisprijic/goracle"
)

type h = int

func model(h) goracle.Trace[int] { return nil }

func driver(h, *goracle.Recorder[int]) error { return nil }

var law = goracle.Law{Name: "budget"}

var cases = []goracle.Case[h]{{Name: "zero"}}

var missing = goracle.Property[h, int]{ID: "missing", Law: law, Cases: cases, Model: model, Driver: driver}

var empty = goracle.Property[h, int]{ID: "empty", Law: law, Owns: []string{}, Cases: cases, Model: model, Driver: driver}

var null = goracle.Property[h, int]{ID: "null", Law: law, Owns: nil, Cases: cases, Model: model, Driver: driver}

var emptyVar = goracle.Property[h, int]{ID: "emptyVar", Law: law, Owns: none, Cases: cases, Model: model, Driver: driver}

var crossFile = goracle.Property[h, int]{ID: "crossFile", Law: law, Owns: owners, Cases: cases, Model: model, Driver: driver}

var appended = goracle.Property[h, int]{ID: "appended", Law: law, Owns: append(owners, "quota.go#New"), Cases: cases, Model: model, Driver: driver}

var concat = goracle.Property[h, int]{ID: "concat", Law: law, Owns: slices.Concat(owners, []string{"quota.go"}), Cases: cases, Model: model, Driver: driver}

var opaque = goracle.Property[h, int]{ID: "opaque", Law: law, Owns: lookup(), Cases: cases, Model: model, Driver: driver}

var unknown = goracle.Property[h, int]{
	ID: "unknown", Law: law, Cases: cases, Model: model, Driver: driver,
	Owns: []string{
		"quota.go#Missing",
		"other.go",
		"owners_test.go",
		"dir/quota.go",
		"quota.go#Spend",
		"quota.go#Quota.Spend",
		"quota.go#Quota",
	},
}

var pointer = &goracle.Property[h, int]{ID: "pointer", Law: law, Cases: cases, Model: model, Driver: driver}

func TestLocal(t *testing.T) {
	inner := goracle.Property[h, int]{ID: "inner", Law: law, Owns: []string{owners[0]}, Cases: cases, Model: model, Driver: driver}
	inner.Run(t)
}

// Package variables, constants, and init functions are units too.
var units = goracle.Property[h, int]{
	ID: "units", Law: law, Cases: cases, Model: model, Driver: driver,
	Owns: []string{
		"quota.go#limit",
		"quota.go#spent",
		"quota.go#init",
		"quota.go#_",
		"quota_ignored.go#Ignored",
		"quota_plan9.go",
	},
}

var cloned = goracle.Property[h, int]{
	ID: "cloned", Law: law, Cases: cases, Model: model, Driver: driver,
	Owns: slices.Clone([]string{"quota.go#Gone"}),
}
