//go:build unit

// Package admin_test holds one runnable sample per admin-plane and settle feature (eager settle, per-registrar
// reset, sessions, logging, state lookups, runtime password). Each sample starts an in-process simulator and shows the
// feature from a client's side. The snippets in the docs are copied from the constants in these files.
package admin_test

import (
	"fmt"
	"os"
	"testing"

	"go.uber.org/goleak"
)

// TestMain installs goleak because the in-process mock EPP server starts goroutines.
func TestMain(m *testing.M) {
	code := m.Run()
	if code == 0 {
		if err := goleak.Find(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			code = 1
		}
	}
	os.Exit(code)
}
