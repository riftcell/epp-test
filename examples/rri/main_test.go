//go:build unit

// Package rri_test holds one runnable sample per stateful DENIC RRI command (AuthInfo1, AuthInfo2, CHPROV). Each
// sample starts the in-process RRI simulator and shows the flow from a client's side. The snippets in the docs are
// copied from the constants in these files.
package rri_test

import (
	"fmt"
	"os"
	"testing"

	"go.uber.org/goleak"
)

// TestMain installs goleak because the in-process mock RRI server starts goroutines.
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
