// Package lint exposes the goracle lint rule sets to editors and CI tools.
package lint

import "github.com/chrisprijic/goracle/internal/oraclelint"

type Options = oraclelint.Options
type Diagnostic = oraclelint.Diagnostic

// Rules lists the checks enabled by a named configuration.
func Rules(config string) ([]string, error) { return oraclelint.Rules(config) }

// Check examines Go files and package patterns with the same rules as goracle lint.
func Check(options Options, patterns ...string) ([]Diagnostic, error) {
	return oraclelint.Lint(options, patterns...)
}
