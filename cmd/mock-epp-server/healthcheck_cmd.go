package main

import (
	"io"
	"os"

	"github.com/riftcell/epp-test/internal/healthprobe"
)

// runHealthcheck probes a running mock server (EPP TLS first, then RRI TCP); exit 0 healthy, 1 not.
func runHealthcheck(args []string, stdout, stderr io.Writer) int {
	return healthprobe.Run(args, stdout, stderr, os.Getenv)
}
