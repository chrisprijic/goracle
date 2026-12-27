// Command evals measures what an agent does with goracle's skills. It is for
// people who change them, and goracle's users do not get it. README.md
// explains the cases and how to read a result.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"slices"
)

const usage = `Usage: go run ./evals <command> [options], from the module's root

Without a model, as CI runs them:
  conformance  Compare goracle with upstream's own code and recordings
  check        Check that the cases load and their fixtures compile

With a model, on your own Claude Code account:
  calibrate    Give each judge replies that it must pass and fail
  run          Run the cases on one version of the skills
  compare      Run the cases on two versions and show both

  list         List the cases

Run go run ./evals <command> -h for the options.`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	os.Exit(run(ctx, os.Args[1:], os.Stdout, os.Stderr))
}

// run returns 0 when the command did its work, whatever the scores are, 1
// when a check failed or a run did not finish, and 2 for a wrong request.
func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(stderr, usage)
		return 2
	}
	goTest := func(args ...string) error {
		cmd := exec.CommandContext(ctx, "go", append([]string{"test", "-count=1"}, args...)...)
		cmd.Stdout, cmd.Stderr = stdout, stderr
		return cmd.Run()
	}
	var err error
	switch name, args := args[0], args[1:]; name {
	case "-h", "--help", "help":
		fmt.Fprintln(stdout, usage)
	case "conformance":
		err = goTest(append([]string{"-v", "-run", "^TestUpstream", ".", "./cmd/goracle"}, args...)...)
	case "check":
		err = goTest(append([]string{"./evals"}, args...)...)
	case "calibrate", "run", "compare", "list":
		err = runCases(ctx, name, args, stdout, stderr)
	default:
		fmt.Fprintf(stderr, "evals: unknown command %q\n\n%s\n", name, usage)
		return 2
	}
	switch {
	case errors.Is(err, flag.ErrHelp):
		return 0
	case errors.Is(err, errUsage):
		return 2
	case err != nil:
		fmt.Fprintln(stderr, "evals:", err)
		return 1
	}
	return 0
}

// errUsage is a wrong option, which the flag package has reported.
var errUsage = errors.New("wrong usage")

func runCases(ctx context.Context, name string, args []string, stdout, stderr io.Writer) error {
	all, err := load("evals")
	if err != nil {
		return err
	}
	var pick filter
	var o settings
	var before, after string
	flags := flag.NewFlagSet("evals "+name, flag.ContinueOnError)
	flags.SetOutput(stderr)
	if name != "calibrate" {
		flags.StringVar(&pick.name, "case", "", "only the cases whose name matches this `pattern`, such as 'design-*'")
		flags.StringVar(&pick.skill, "skill", "", "only the cases of this `skill`, such as explore")
		flags.StringVar(&pick.tag, "tag", "", "only the cases with this `tag`")
	}
	if name != "list" {
		flags.StringVar(&o.judge, "judge", "sonnet", "`model` that applies the rubrics")
		flags.IntVar(&o.jobs, "j", 4, "sessions at once, for each version")
		flags.Float64Var(&o.maxCost, "max-cost", 5, "stop a version once it cost this many US `dollars` at list price")
	}
	if name == "run" || name == "compare" {
		flags.StringVar(&o.model, "model", "sonnet", "`model` that does the work")
		flags.IntVar(&o.runs, "runs", 3, "runs of each case")
		flags.StringVar(&after, "new", "", "Git `revision` whose skills to run, default the working tree")
	}
	if name == "compare" {
		flags.StringVar(&before, "old", "main", "Git `revision` to compare with")
	}
	if err := flags.Parse(args); errors.Is(err, flag.ErrHelp) {
		return err
	} else if err != nil {
		return errUsage
	}
	if flags.NArg() > 0 {
		fmt.Fprintf(stderr, "evals: unknown argument %q\n", flags.Arg(0))
		return errUsage
	}
	if name == "calibrate" {
		return calibrate(ctx, all, o, stdout)
	}
	all.cases = slices.DeleteFunc(all.cases, func(c evalCase) bool { return !pick.match(c) })
	if len(all.cases) == 0 {
		return errors.New("no case matches; go run ./evals list shows them")
	}
	switch name {
	case "list":
		return all.list(stdout)
	case "run":
		return compare(ctx, all, []string{after}, o, stdout)
	default:
		return compare(ctx, all, []string{before, after}, o, stdout)
	}
}
