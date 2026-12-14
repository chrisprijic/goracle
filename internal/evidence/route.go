package evidence

type Route string

const (
	Case         Route = "case"
	FixedHistory Route = "fixed history"
	FixedSeed    Route = "fixed seed"
	RandomSeed   Route = "random seed"
	Calibration  Route = "calibration"
)

func (r Route) Reproducible() bool {
	return r == Case || r == FixedHistory || r == FixedSeed
}
