//go:build unit

package main

import (
	"flag"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// TestEppmockSettingsDrift fails when a flag or env name owned by testcontainers/eppmock
// (settings.txt) does not exist on this server. The reverse direction is not asserted.
func TestEppmockSettingsDrift(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "testcontainers", "eppmock", "settings.txt"))
	if err != nil {
		t.Fatal(err)
	}
	fs := flag.NewFlagSet("drift", flag.ContinueOnError)
	registerFlags(fs, envDefaults{})

	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	envRe := regexp.MustCompile(`"(EPP_MOCK_[A-Z_]+)"`)
	envs := map[string]bool{}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range envRe.FindAllStringSubmatch(string(b), -1) {
			envs[m[1]] = true
		}
	}

	rows := 0
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Fields(line)
		if len(f) != 4 {
			t.Errorf("bad row %q", line)
			continue
		}
		rows++
		if f[0] != "-" && fs.Lookup(f[0]) == nil {
			t.Errorf("settings.txt flag %q does not exist on mock-epp-server", f[0])
		}
		if f[1] != "-" && !envs[f[1]] {
			t.Errorf("settings.txt env %q does not exist on mock-epp-server", f[1])
		}
	}
	if rows == 0 {
		t.Fatal("no rows parsed")
	}
}
