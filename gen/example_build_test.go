package gen_test

import (
	"fmt"

	"github.com/chrisprijic/goracle/gen"
)

// A Company holds its links as indexes: a team is a place in Teams, and a
// manager is a place in Staff.
type Company struct {
	Teams []string
	Staff []Employee
}

type Employee struct {
	Name    string
	Team    int
	Manager *int // nil for no manager
}

func (c Company) String() string {
	s := ""
	for i, e := range c.Staff {
		s += fmt.Sprintf("%d: %s of %s", i, e.Name, c.Teams[e.Team])
		if e.Manager != nil {
			s += fmt.Sprintf(", under %d", *e.Manager)
		}
		s += "\n"
	}
	return s
}

// Things that point at each other need a generator that knows what it has
// drawn so far. Here a team is one of those drawn first, and a manager is an
// employee drawn earlier, so nobody is their own manager's manager.
func ExampleBuild() {
	names := gen.ConstantFrom("ann", "bob", "cid", "dee")
	companies := gen.Build(func(d *gen.Draws) Company {
		c := Company{Teams: gen.Draw(d, gen.Subset([]string{"sales", "support", "tools"}, 1, 3))}
		for i := range gen.Draw(d, gen.Integer(1, 5)) {
			e := Employee{Name: gen.Draw(d, names), Team: gen.Draw(d, gen.Integer(0, len(c.Teams)-1))}
			if i > 0 {
				e.Manager = gen.Draw(d, gen.Ptr(gen.Integer(0, i-1)))
			}
			c.Staff = append(c.Staff, e)
		}
		return c
	})
	for _, c := range gen.SampleSeed(companies, 6, 2) {
		fmt.Println(c)
	}
	// Output:
	// 0: bob of support
	// 1: bob of tools, under 0
	// 2: cid of tools, under 0
	// 3: cid of tools, under 1
	//
	// 0: ann of support
}
