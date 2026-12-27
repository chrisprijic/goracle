// Package badgetest has the generators of package badge, in a package of
// their own so that a program that uses badge does not import goracle.
package badgetest

import (
	"github.com/chrisprijic/goracle/gen"
	"github.com/chrisprijic/goracle/gen/internal/badge"
)

// Rules lets gen.Derive draw a struct that uses the types of badge.
var Rules = gen.Rules{IDs(), Expiries()}

// IDs draws valid IDs.
func IDs() gen.Arbitrary[badge.ID] {
	type parts struct{ A, B, C byte }
	part := gen.Integer[byte](0, 255)
	return gen.MapBack(gen.StructOf[parts](part, part, part),
		func(p parts) badge.ID { return badge.NewID(p.A, p.B, p.C) },
		func(id badge.ID) (parts, bool) { return parts{id[0], id[1], id[2]}, true })
}

// Expiries draws the months of 2020 to 2039.
func Expiries() gen.Arbitrary[badge.Expiry] {
	type parts struct{ Year, Month int }
	return gen.MapBack(gen.StructOf[parts](gen.Integer(2020, 2039), gen.Integer(1, 12)),
		func(p parts) badge.Expiry {
			e, err := badge.NewExpiry(p.Year, p.Month)
			if err != nil {
				panic(err)
			}
			return e
		},
		func(e badge.Expiry) (parts, bool) { return parts{e.Year(), e.Month()}, true })
}
