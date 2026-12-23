//go:build unit

package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// optionRow is one row of the "Options" table in the v1.5.0 release notes.
type optionRow struct{ flag, env, option, def string }

func tick(s string) string { return strings.Trim(strings.TrimSpace(s), "`") }

// parseOptionRows reads the options table between "## Options (all off by default)"
// and the next "## " heading.
func parseOptionRows(t *testing.T, path string) []optionRow {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var rows []optionRow
	in := false
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(line, "## ") {
			in = strings.HasPrefix(line, "## Options (all off by default)")
			continue
		}
		if !in || !strings.HasPrefix(line, "|") {
			continue
		}
		c := strings.Split(strings.Trim(line, "| "), "|")
		if len(c) != 6 || strings.TrimSpace(c[0]) == "Option" || strings.HasPrefix(strings.TrimSpace(c[0]), "---") {
			continue
		}
		rows = append(rows, optionRow{tick(c[1]), tick(c[2]), strings.TrimSpace(c[3]), strings.TrimSpace(c[4])})
	}
	if len(rows) == 0 {
		t.Fatal("no options table rows parsed")
	}
	return rows
}

func readBaseline(t *testing.T, path string) map[string]bool {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]bool{}
	for _, l := range strings.Split(string(raw), "\n") {
		l = strings.TrimSpace(l)
		if l != "" && !strings.HasPrefix(l, "#") {
			m[l] = true
		}
	}
	if len(m) == 0 {
		t.Fatal("empty baseline " + path)
	}
	return m
}

// expectedRRIDefaults is the documented default (first word of the table Default column)
// for every flag added after v1.4.0.
var expectedRRIDefaults = map[string]string{
	"admin-addr": "none", "admin-token": "none", "clock": "frozen", "clock-start": "now",
	"failed-window": "720h", "failing-domain": "none", "failing-ns": "none",
	"fault-mismatch": "none", "malformed-frame": "none", "mode": "scripted", "profile": "none",
	"rand-seed": "random,", "rgp-redemption": "720h", "seed-file": "none", "seed-yaml": "none",
	"split-writes": "none", "user": "none",
}

// rriEnvExceptions are flags whose env name is not RRI_MOCK_<UPPER_FLAG>.
var rriEnvExceptions = map[string]string{"seed-file": "RRI_MOCK_SEED", "user": "RRI_MOCK_USERS"}

// flags registered on the global flag set; the binary registers them inside main(), so
// they are enumerated from source.
var rriFlagRe = regexp.MustCompile(`flag\.(?:String|Int|Bool|Duration|Var)\(\s*(?:&\w+,\s*)?"([a-z0-9-]+)"`)

func firstWord(s string) string {
	f := strings.Fields(strings.ReplaceAll(s, "`", ""))
	if len(f) == 0 {
		return ""
	}
	return f[0]
}

// TestOptionsDriftRRI fails when a flag added after v1.4.0 lacks a release-notes row, a
// config-reference mention or an expected off/unchanged default.
func TestOptionsDriftRRI(t *testing.T) {
	rows := parseOptionRows(t, filepath.Join("..", "..", "docs", "release-notes", "v1.5.0.md"))
	cfgRaw, err := os.ReadFile(filepath.Join("..", "..", "docs", "config-reference.md"))
	if err != nil {
		t.Fatal(err)
	}
	cfg := string(cfgRaw)
	base := readBaseline(t, filepath.Join("testdata", "v1.4.0-flags.txt"))

	src, err := os.ReadFile("main.go")
	if err != nil {
		t.Fatal(err)
	}
	lines := map[string]string{}
	for _, ln := range strings.Split(string(src), "\n") {
		if m := rriFlagRe.FindStringSubmatch(ln); m != nil {
			lines[m[1]] = ln
		}
	}
	if len(lines) < 20 {
		t.Fatalf("only %d flags found in main.go; regexp stale?", len(lines))
	}

	byFlag := map[string]optionRow{}
	for _, r := range rows {
		if strings.HasPrefix(r.env, "RRI_MOCK_") {
			byFlag[strings.TrimPrefix(r.flag, "-")] = r
		}
	}

	for name, ln := range lines {
		if base[name] {
			continue
		}
		r, ok := byFlag[name]
		if !ok {
			t.Errorf("new flag -%s has no RRI_MOCK_ row in docs/release-notes/v1.5.0.md options table", name)
			continue
		}
		wantEnv := "RRI_MOCK_" + strings.ToUpper(strings.ReplaceAll(name, "-", "_"))
		if x, ok := rriEnvExceptions[name]; ok {
			wantEnv = x
		}
		if r.env != wantEnv {
			t.Errorf("flag -%s: table env %q, want %q", name, r.env, wantEnv)
		}
		want, ok := expectedRRIDefaults[name]
		if !ok {
			t.Errorf("new flag -%s has no expected default in expectedRRIDefaults", name)
			continue
		}
		if got := firstWord(r.def); got != want {
			t.Errorf("flag -%s: table default %q, want %q", name, got, want)
		}
		switch name {
		case "clock":
			if !strings.Contains(ln, `"frozen"`) {
				t.Errorf("flag -clock registered default is not frozen (default flipped?): %s", ln)
			}
		case "mode":
			if !strings.Contains(ln, "modeScripted") {
				t.Errorf("flag -mode registered default is not scripted (default flipped?): %s", ln)
			}
		}
		if !strings.Contains(cfg, "-"+name) {
			t.Errorf("flag -%s not mentioned in docs/config-reference.md", name)
		}
		if !strings.Contains(cfg, wantEnv) {
			t.Errorf("env %s not mentioned in docs/config-reference.md", wantEnv)
		}
	}
	for name := range byFlag {
		if _, ok := lines[name]; !ok {
			t.Errorf("release-notes table row for -%s but mock-rri-server registers no such flag", name)
		}
	}
	for name := range expectedRRIDefaults {
		if _, ok := lines[name]; !ok {
			t.Errorf("expectedRRIDefaults names -%s which is not registered", name)
		}
	}
}
