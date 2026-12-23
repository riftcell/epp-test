//go:build unit

package main

import (
	"flag"
	"os"
	"path/filepath"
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

// expectedEPPDefaults is the documented default (first word of the table Default column)
// for every flag added after v1.4.0. Flipping a default from off to on must edit this map,
// the table and the code together.
var expectedEPPDefaults = map[string]string{
	"ca-file": "none", "contact-cleanup-interval": "off", "fault-profile-yaml": "none",
	"host-attr": "false", "lifecycle-defaults": "false", "pending-actions": "none",
	"poll-event-pandata": "false", "poll-format": "generic", "quarantine": "off",
	"restore-mode": "report", "seed-yaml": "none", "split-writes": "none",
	"tls-cert": "none", "tls-key": "none", "validate-requests": "off",
	"validate-responses": "false", "validate-responses-include-replay": "false", "xsd-dir": "none",
}

// registeredDefaultOverride lists flags whose registered DefValue is not the documented
// spelling: the effective default is applied later (empty string) or "off" is a zero duration.
var registeredDefaultOverride = map[string]string{
	"contact-cleanup-interval": "0s", "quarantine": "0s", "poll-format": "", "restore-mode": "",
}

func firstWord(s string) string {
	f := strings.Fields(strings.ReplaceAll(s, "`", ""))
	if len(f) == 0 {
		return ""
	}
	return f[0]
}

// TestOptionsDriftEPP fails when a flag added after v1.4.0 lacks a release-notes row, a
// config-reference mention or an expected off/unchanged default.
func TestOptionsDriftEPP(t *testing.T) {
	rows := parseOptionRows(t, filepath.Join("..", "..", "docs", "release-notes", "v1.5.0.md"))
	cfgRaw, err := os.ReadFile(filepath.Join("..", "..", "docs", "config-reference.md"))
	if err != nil {
		t.Fatal(err)
	}
	cfg := string(cfgRaw)
	base := readBaseline(t, filepath.Join("testdata", "v1.4.0-flags.txt"))

	fs := flag.NewFlagSet("drift", flag.ContinueOnError)
	registerFlags(fs, envDefaults{})

	byFlag := map[string]optionRow{}
	for _, r := range rows {
		if strings.HasPrefix(r.env, "EPP_MOCK_") {
			byFlag[strings.TrimPrefix(r.flag, "-")] = r
		}
	}

	registered := map[string]bool{}
	fs.VisitAll(func(f *flag.Flag) {
		registered[f.Name] = true
		if base[f.Name] {
			return
		}
		r, ok := byFlag[f.Name]
		if !ok {
			t.Errorf("new flag -%s has no row in docs/release-notes/v1.5.0.md options table", f.Name)
			return
		}
		wantEnv := "EPP_MOCK_" + strings.ToUpper(strings.ReplaceAll(f.Name, "-", "_"))
		if r.env != wantEnv {
			t.Errorf("flag -%s: table env %q, want %q", f.Name, r.env, wantEnv)
		}
		want, ok := expectedEPPDefaults[f.Name]
		if !ok {
			t.Errorf("new flag -%s has no expected default in expectedEPPDefaults", f.Name)
			return
		}
		if got := firstWord(r.def); got != want {
			t.Errorf("flag -%s: table default %q, want %q", f.Name, got, want)
		}
		if ov, ok := registeredDefaultOverride[f.Name]; ok {
			if f.DefValue != ov {
				t.Errorf("flag -%s: registered default %q, expected %q (default flipped?)", f.Name, f.DefValue, ov)
			}
		} else if f.DefValue == "" {
			if want != "none" && want != "off" {
				t.Errorf("flag -%s: registered default is empty but expected default is %q", f.Name, want)
			}
		} else if f.DefValue != want {
			t.Errorf("flag -%s: registered default %q, expected %q (default flipped?)", f.Name, f.DefValue, want)
		}
		if !strings.Contains(cfg, "-"+f.Name) {
			t.Errorf("flag -%s not mentioned in docs/config-reference.md", f.Name)
		}
		if !strings.Contains(cfg, wantEnv) {
			t.Errorf("env %s not mentioned in docs/config-reference.md", wantEnv)
		}
	})
	for name := range byFlag {
		if !registered[name] {
			t.Errorf("release-notes table row for -%s but mock-epp-server registers no such flag", name)
		}
	}
	for name := range expectedEPPDefaults {
		if !registered[name] {
			t.Errorf("expectedEPPDefaults names -%s which is not registered", name)
		}
	}
}
