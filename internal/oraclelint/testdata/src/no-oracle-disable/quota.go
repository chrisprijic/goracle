// Package quota holds directives in production code.
package quota

func a() error { return nil }

func directives() {
	_ = a() //nolint
	_ = a() //nolint:errcheck
	_ = a() //nolint:errcheck,oracle // reason
	_ = a() //nolint:all
	_ = a() //nolint:oracle-lint
	_ = a() //nolint // blanket, with a reason
	_ = a() // nolint
	_ = a() //nolintx
	//lint:ignore oracle/no-disabled the reason
	_ = a()
	//lint:ignore SA1019 the reason
	_ = a()
	//lint:file-ignore SA1019,ORACLE/owns the reason
	_ = a()
}
