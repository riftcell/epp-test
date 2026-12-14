//go:build unit

package eppsim

import (
	"strings"
	"testing"
)

func TestParseMode(t *testing.T) {
	for in, want := range map[string]Mode{"stateful": ModeStateful, " stateless ": ModeStateless} {
		got, err := ParseMode(in)
		if err != nil || got != want {
			t.Errorf("ParseMode(%q) = %q, %v", in, got, err)
		}
	}
	for _, in := range []string{"", "Stateful", "legacy"} {
		if _, err := ParseMode(in); err == nil || !strings.Contains(err.Error(), "must be stateful or stateless") {
			t.Errorf("ParseMode(%q) err = %v", in, err)
		}
	}
}

func TestNewDefaultsToStateful(t *testing.T) {
	if New(Config{}).cfg.Mode != ModeStateful {
		t.Error("zero Mode should be stateful")
	}
	if New(Config{Mode: ModeStateless}).cfg.Mode != ModeStateless {
		t.Error("explicit stateless lost")
	}
}
