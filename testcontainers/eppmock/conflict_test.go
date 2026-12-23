package eppmock

import (
	"errors"
	"strings"
	"testing"
)

func TestSettingsTable(t *testing.T) {
	if len(settings) != 47 {
		t.Fatalf("settings = %d, want 47", len(settings))
	}
	if settingsEnv["EPP_MOCK_RGP"].option != "WithRGP" || settingsFlag["admin-token"].kind != kindSecret {
		t.Fatal("table lookup broken")
	}
}

func TestNormalize(t *testing.T) {
	cases := []struct {
		k    kind
		a, b string
		same bool
	}{
		{kindDuration, "15s", "15000ms", true},
		{kindDuration, "15s", "30s", false},
		{kindBool, "true", "TRUE", true},
		{kindBool, "1", "true", true},
		{kindBool, "false", "true", false},
		{kindRFC3339, "2030-01-01T00:00:00Z", "2030-01-01T01:00:00+01:00", true},
		{kindRFC3339, "2030-01-01T00:00:00Z", "2031-01-01T00:00:00Z", false},
		{kindDuration, "bogus", "15s", false},
		{kindString, "a", "a", true},
	}
	for _, c := range cases {
		av, _ := normalize(c.k, c.a)
		bv, _ := normalize(c.k, c.b)
		got := conflictBetween(c.k, []source{{"A", c.a}, {"B", c.b}}) == nil
		if got != c.same {
			t.Errorf("%s %q vs %q: same=%v, want %v (%q %q)", c.k, c.a, c.b, got, c.same, av, bv)
		}
	}
}

func TestParseArgsForms(t *testing.T) {
	for _, args := range [][]string{{"-mode", "x"}, {"--mode", "x"}, {"-mode=x"}, {"--mode=x"}} {
		if got := parseArgs(args)["mode"].value; got != "x" {
			t.Errorf("%v: %q", args, got)
		}
	}
	if got := parseArgs([]string{"-rgp"})["rgp"].value; got != "true" {
		t.Errorf("bare bool = %q", got)
	}
	if got := parseArgs([]string{"--rgp=false"})["rgp"].value; got != "false" {
		t.Errorf("--rgp=false = %q", got)
	}
	if _, ok := parseArgs([]string{"--", "-mode", "x"})["mode"]; ok {
		t.Error("parsed past --")
	}
	if _, ok := parseArgs([]string{"-login-mode", "always"})["login-mode"]; ok {
		t.Error("unknown flag parsed")
	}
}

func TestConflictBetweenMessages(t *testing.T) {
	err := conflictBetween(kindBool, []source{{"EPP_MOCK_RGP (WithEnv)", "false"}, {"WithRGP", "true"}})
	want := `eppmock: conflicting options: EPP_MOCK_RGP (WithEnv) vs WithRGP: "false" != "true"`
	if !errors.Is(err, ErrArgConflict) || err.Error() != want {
		t.Fatalf("err = %v", err)
	}
	err = conflictBetween(kindSecret, []source{{"A", "sekret-a"}, {"B", "sekret-b"}})
	if err == nil || strings.Contains(err.Error(), "sekret") || !strings.Contains(err.Error(), "values differ") {
		t.Fatalf("secret leaked or missing: %v", err)
	}
	if err := conflictBetween(kindDuration, []source{{"A", "15s"}, {"B", "15000ms"}, {"C", "15s"}}); err != nil {
		t.Fatal(err)
	}
	if err := conflictBetween(kindRFC3339, []source{{"A", "nope"}, {"B", "2030-01-01T00:00:00Z"}}); err == nil {
		t.Fatal("unparsable must differ")
	}
}
