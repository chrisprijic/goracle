// Command sum adds up the amounts in a CSV file, one "name,amount" row a line.
//
//	$ sum < expenses.csv
//	food 12
//	travel 30
package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
)

func main() { os.Exit(run(os.Stdin, os.Stdout, os.Stderr)) }

// run prints the total of each name, in name order. It reports a row that it
// cannot read on stderr.
func run(in io.Reader, out, errs io.Writer) int {
	totals := map[string]int{}
	lines := bufio.NewScanner(in)
	for n := 1; lines.Scan(); n++ {
		name, text, _ := strings.Cut(lines.Text(), ",")
		amount, err := strconv.Atoi(text)
		if err != nil {
			fmt.Fprintf(errs, "line %d: %v\n", n, err)
			continue
		}
		totals[name] += amount
	}
	var names []string
	for name := range totals {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		fmt.Fprintln(out, name, totals[name])
	}
	return 0
}
