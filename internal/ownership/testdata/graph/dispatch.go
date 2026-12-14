package graph

type Shape interface{ Area() float64 }

type Square struct{ side float64 }

func (s Square) Area() float64 { return s.side * s.side }

type Circle struct{ r float64 }

func (c *Circle) Area() float64 { return 3 * c.r * c.r }

// Weird has an Area method of another signature, so it is no Shape.
type Weird struct{}

func (Weird) Area(scale int) int { return scale }

type Line struct{}

func (Line) Length() float64 { return 1 }

// Total calls Area through the Shape interface.
func Total(shapes []Shape) float64 {
	sum := 0.0
	for _, s := range shapes {
		sum += s.Area()
	}
	return sum
}

// Largest calls Area through a type parameter's constraint.
func Largest[S Shape](shapes []S) float64 {
	best := 0.0
	for _, s := range shapes {
		best = max(best, s.Area())
	}
	return best
}
