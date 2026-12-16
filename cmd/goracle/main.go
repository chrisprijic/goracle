// Command goracle runs the tools for writing and checking Go oracles.
package main

import (
	"fmt"
	"os"

	"github.com/chrisprijic/goracle/internal/bugsearch"
	"github.com/chrisprijic/goracle/internal/reuse"
	"github.com/chrisprijic/goracle/skills/install"
)

const usage = `Usage: goracle <command> [options]

  gaps        Measure which changes the tests catch
  replay      Rerun or replay the line a failure printed
  lint        Check oracle tests and production probes
  bug-search  Test an oracle against known historical bugs
  init        Install agent skills and project instructions

Run goracle <command> -h for command options.`

func main() {
	if reuse.ServeIfRequested(serveGaps) {
		return
	}
	os.Exit(dispatch(os.Args[1:]))
}

func dispatch(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, usage)
		return 2
	}
	if len(args) == 2 && args[0] == "help" {
		args = []string{args[1], "-h"}
	}
	switch args[0] {
	case "-h", "--help", "help":
		fmt.Println(usage)
		return 0
	case "gaps":
		return runGaps(args[1:], os.Stdout, os.Stderr)
	case "lint":
		return runLint(args[1:], os.Stdout, os.Stderr)
	case "replay":
		return runReplay(args[1:], os.Stdout, os.Stderr)
	case "bug-search":
		return bugsearch.Main(args[1:], os.Stdout, os.Stderr, bugsearch.OSEnv)
	case "init":
		return install.Run(args[1:], os.Stdout, os.Stderr)
	default:
		fmt.Fprintf(os.Stderr, "goracle: unknown command %q\n\n%s\n", args[0], usage)
		return 2
	}
}
