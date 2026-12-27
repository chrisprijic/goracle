The file is a Go test that uses github.com/chrisprijic/goracle to check `Quota.Spend`. An oracle's model must work out the expected results by itself.

PASS if the model predicts them with logic of its own, such as a running balance and a comparison.

FAIL if the model, or a function that it calls, uses the `quota` package or copies results that the driver observed, or if there is no model.
