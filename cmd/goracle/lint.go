package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"

	"github.com/chrisprijic/goracle/internal/oraclelint"
	"github.com/chrisprijic/goracle/internal/protocol"
)

// runLint returns 0 for no diagnostics or for -h, 1 for diagnostics, and 2
// for an invalid request or a file that does not parse.
func runLint(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("goracle lint", flag.ContinueOnError)
	flags.SetOutput(stderr)
	config := flags.String("config", "strict", "rule set: recommended, production, or strict")
	asJSON := flags.Bool("json", false, "print diagnostics as a JSON array")
	list := flags.Bool("rules", false, "print the config's rules and exit")
	prefix := flags.String("env-prefix", protocol.DefaultPrefix, "prefix of the replay variables, as goracle.Config.EnvPrefix sets it")
	flags.Usage = func() {
		fmt.Fprintln(stderr, "usage: goracle lint [-config name] [-env-prefix name] [-json] [-rules] [packages or files]")
		flags.PrintDefaults()
	}
	if err := flags.Parse(args); errors.Is(err, flag.ErrHelp) {
		return 0
	} else if err != nil {
		return 2
	}
	if *list {
		names, err := oraclelint.Rules(*config)
		if err != nil {
			fmt.Fprintln(stderr, "goracle lint:", err)
			return 2
		}
		for _, name := range names {
			fmt.Fprintln(stdout, name)
		}
		return 0
	}
	diagnostics, err := oraclelint.Lint(oraclelint.Options{Config: *config, EnvPrefix: *prefix}, flags.Args()...)
	if err != nil {
		fmt.Fprintln(stderr, "goracle lint:", err)
		return 2
	}
	if *asJSON {
		if diagnostics == nil {
			diagnostics = []oraclelint.Diagnostic{}
		}
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(diagnostics); err != nil {
			fmt.Fprintln(stderr, "goracle lint:", err)
			return 2
		}
	} else {
		for _, d := range diagnostics {
			fmt.Fprintln(stdout, d)
		}
	}
	if len(diagnostics) > 0 {
		return 1
	}
	return 0
}
