package main

import (
	"flag"
	"fmt"
	"io"
	"log"

	"github.com/riftcell/epp-test/internal/eppsim/fixture"
)

const fixturesUsage = "usage: mock-epp-server fixtures lint <file>"

// runFixtures implements `mock-epp-server fixtures lint <file>` (D-15). It runs the same validator as server startup.
// Exit codes: 0 valid (warnings allowed), 1 invalid, 2 usage error.
func runFixtures(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] != "lint" {
		emit(stderr, "%s\n", fixturesUsage)
		return 2
	}
	fs := flag.NewFlagSet("fixtures lint", flag.ContinueOnError)
	fs.SetOutput(stderr)
	if err := fs.Parse(args[1:]); err != nil || fs.NArg() != 1 {
		emit(stderr, "%s\n", fixturesUsage)
		return 2
	}
	path := fs.Arg(0)

	set, warns, err := fixture.LoadFile(path)
	for _, w := range warns {
		emit(stderr, "warning: %s\n", w)
	}
	if err != nil {
		var errs []error
		if m, ok := err.(interface{ Unwrap() []error }); ok { //nolint:errorlint // errors.Join result is inspected directly
			errs = m.Unwrap()
		} else {
			errs = []error{err}
		}
		for _, e := range errs {
			emit(stderr, "error: %s\n", e)
		}
		if len(errs) == 1 {
			emit(stderr, "%s\n", "1 error")
		} else {
			emit(stderr, "%d errors\n", len(errs))
		}
		return 1
	}
	emit(stdout, "%s: ok (%d fixtures)\n", path, set.Len())
	for _, l := range set.Summary() {
		emit(stdout, "  %s\n", l)
	}
	return 0
}

// fixtureListing returns the startup lines for the loaded fixtures (D-16), logged after the existing banner lines.
func fixtureListing(path string, set *fixture.Set, warnings []string) []string {
	out := []string{fmt.Sprintf("fixtures=%s (%d loaded)", path, set.Len())}
	for _, l := range set.Summary() {
		out = append(out, "  "+l)
	}
	for _, w := range warnings {
		out = append(out, "warning: "+w)
	}
	return out
}

// emit writes best-effort CLI output; a failed write (closed pipe) is logged, not fatal.
func emit(w io.Writer, format string, a ...any) {
	if _, err := fmt.Fprintf(w, format, a...); err != nil {
		log.Printf("mock-epp-server: write output: %v", err)
	}
}
