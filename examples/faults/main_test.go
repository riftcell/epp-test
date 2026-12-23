//go:build unit

// Package faults_test holds one runnable sample per fault-injection feature. Each sample starts an
// in-process mock server (or the mock-rri-server binary) and shows the feature from a client's side.
// The YAML snippets in docs/how-to-fault-injection.md are copied from the constants in these files,
// and docs_snippets_test.go fails when they drift apart.
package faults_test

import (
	"fmt"
	"os"
	"testing"

	"go.uber.org/goleak"
)

// TestMain installs goleak because the in-process mock EPP server starts goroutines
// (CONVENTIONS.md section 5), and removes the mock-rri-server binary built by rri_faults_test.go.
func TestMain(m *testing.M) {
	code := m.Run()
	if rriBinDir != "" {
		_ = os.RemoveAll(rriBinDir)
	}
	if code == 0 {
		if err := goleak.Find(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			code = 1
		}
	}
	os.Exit(code)
}
