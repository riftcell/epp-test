package eppmock

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func build(opts ...Option) *options { return newOptions(opts) }

func tmpFile(t *testing.T, name string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte("x: 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestEPPArgsLegacy(t *testing.T) {
	got := build(WithSAN("a", "b"), WithArgs("--login-mode=always")).eppArgs()
	want := []string{"-san", "a,b", "--login-mode=always"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v want %v", got, want)
	}
}

func TestEPPArgsAll(t *testing.T) {
	p := tmpFile(t, "f.yaml")
	o := build(
		WithMode(ModeStateful), WithProfile(ProfileNicat), WithStateScope(ScopeRegistrar),
		WithClockStart(time.Date(2026, 1, 15, 10, 0, 0, 0, time.FixedZone("x", 3600))),
		WithSeed(p), WithFixtures(p), WithReplay(p), WithReplayStrict(), WithAdmin(), WithAdminToken("tok"),
	)
	want := []string{"-mode", "stateful", "-profile", "nicat", "-state-scope", "registrar", "-clock-start", "2026-01-15T09:00:00Z",
		"-seed", "/etc/epp-mock/seed.yaml", "-fixtures", "/etc/epp-mock/fixtures.yaml", "-replay", "/etc/epp-mock/replay.yaml",
		"-replay-strict", "-admin-addr", "0.0.0.0:7702"}
	got := o.eppArgs()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v\nwant %v", got, want)
	}
	for _, a := range got {
		if strings.Contains(a, "admin-token") {
			t.Errorf("admin token flag in args: %v", got)
		}
	}
}

func TestRequires(t *testing.T) {
	o := build(WithImage("x"), WithArgs("a"), WithSAN("s"), WithStartupTimeout(time.Second))
	if len(o.requires) != 0 {
		t.Errorf("legacy options added requires: %v", o.requires)
	}
	if o.rriUnsupported() != "" {
		t.Error("rriUnsupported non-empty for legacy options")
	}
	o = build(WithMode(ModeStateful), WithSeed("p"), WithMode(ModeStateless))
	if !reflect.DeepEqual(o.requires, []string{"WithMode", "WithSeed"}) {
		t.Errorf("requires = %v", o.requires)
	}
	if o.rriUnsupported() != "WithMode" {
		t.Errorf("rriUnsupported = %q", o.rriUnsupported())
	}
}

func TestValidateEPP(t *testing.T) {
	f := tmpFile(t, "f.yaml")
	missing := filepath.Join(t.TempDir(), "nope.yaml")
	dir := t.TempDir()
	cases := []struct {
		name string
		opts []Option
		want string // empty = no error
	}{
		{"mode", []Option{WithMode("x")}, `WithMode: unknown mode "x"`},
		{"profile", []Option{WithProfile("foo")}, `WithProfile: unknown profile "foo"`},
		{"scope", []Option{WithStateScope("x")}, `WithStateScope: unknown state scope "x"`},
		{"named+stateless", []Option{WithProfile(ProfileNicat), WithMode(ModeStateless)}, `WithProfile("nicat") requires WithMode(ModeStateful)`},
		{"generic+stateless", []Option{WithProfile(ProfileGeneric), WithMode(ModeStateless)}, ""},
		{"strict alone", []Option{WithReplayStrict()}, "WithReplayStrict requires WithReplay"},
		{"strict+replay", []Option{WithReplayStrict(), WithReplay(f)}, ""},
		{"token alone", []Option{WithAdminToken("t")}, "WithAdminToken requires WithAdmin"},
		{"empty token", []Option{WithAdmin(), WithAdminToken("")}, "WithAdminToken: token is empty"},
		{"missing seed", []Option{WithSeed(missing)}, "WithSeed:"},
		{"dir fixtures", []Option{WithFixtures(dir)}, "is a directory, want a YAML file"},
	}
	for _, c := range cases {
		err := build(c.opts...).validateEPP()
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%s: unexpected %v", c.name, err)
		case c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)):
			t.Errorf("%s: err = %v, want contains %q", c.name, err, c.want)
		}
	}
	if err := build(WithSeed(missing)).validateEPP(); err == nil || !strings.Contains(err.Error(), missing) {
		t.Errorf("missing path not named: %v", err)
	}
	if err := build(WithFixtures(dir)).validateEPP(); err == nil || !strings.Contains(err.Error(), "WithFixtures:") {
		t.Errorf("option not named: %v", err)
	}
}

func TestCheckArgConflicts(t *testing.T) {
	conflict := [][]string{{"-mode", "stateless"}, {"--mode", "stateless"}, {"-mode=stateless"}, {"--mode=stateless"}}
	for _, args := range conflict {
		err := build(WithMode(ModeStateful), WithArgs(args...)).checkConflicts()
		if !errors.Is(err, ErrArgConflict) || !strings.Contains(err.Error(), "WithArgs sets -mode, which WithMode also sets") {
			t.Errorf("%v: %v", args, err)
		}
	}
	named := []struct {
		opts []Option
		opt  string
	}{
		{[]Option{WithAdmin(), WithArgs("--admin-token=x")}, "WithAdmin"},
		{[]Option{WithAdmin(), WithArgs("-admin-addr", "h:1")}, "WithAdmin"},
		{[]Option{WithSAN("x"), WithArgs("-san", "y")}, "WithSAN"},
	}
	for _, c := range named {
		err := build(c.opts...).checkConflicts()
		if !errors.Is(err, ErrArgConflict) || !strings.Contains(err.Error(), c.opt) {
			t.Errorf("%v: %v", c.opt, err)
		}
	}
	ok := [][]Option{
		{WithArgs("-mode", "stateless")},
		{WithMode(ModeStateful), WithArgs("--login-mode=always")},
		{WithMode(ModeStateful), WithArgs("--", "-mode", "x")},
	}
	for i, c := range ok {
		if err := build(c...).checkConflicts(); err != nil {
			t.Errorf("case %d: %v", i, err)
		}
	}
}

func TestContainerFiles(t *testing.T) {
	if got := build().containerFiles(); len(got) != 0 {
		t.Errorf("got %v", got)
	}
	got := build(WithSeed("/a"), WithFixtures("/b"), WithReplay("/c")).containerFiles()
	want := [][2]string{{"/a", "/etc/epp-mock/seed.yaml"}, {"/b", "/etc/epp-mock/fixtures.yaml"}, {"/c", "/etc/epp-mock/replay.yaml"}}
	if len(got) != 3 {
		t.Fatalf("got %d files", len(got))
	}
	for i, w := range want {
		if got[i].HostFilePath != w[0] || got[i].ContainerFilePath != w[1] || got[i].FileMode != 0o644 {
			t.Errorf("file %d = %+v", i, got[i])
		}
	}
}
