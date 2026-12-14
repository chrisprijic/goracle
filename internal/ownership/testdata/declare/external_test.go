package declare_test

import (
	"testing"

	"github.com/chrisprijic/goracle/internal/ownership/testdata/declare"
)

func TestExternal(t *testing.T) {
	declare.Property[int, int]{ID: "external", Owns: declare.Owned}.Run(t)
}
