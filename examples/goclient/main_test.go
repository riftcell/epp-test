//go:build unit

package goclient_test

import (
	"testing"

	"go.uber.org/goleak"
)

// TestMain installs goleak because the in-process mock EPP server starts goroutines
// (CONVENTIONS.md §5).
func TestMain(m *testing.M) {
	goleak.VerifyTestMain(m)
}
