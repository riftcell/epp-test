package eppmock

import (
	"errors"
	"io"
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
		if !errors.Is(err, ErrArgConflict) || !strings.Contains(err.Error(), "WithArgs -mode vs WithMode") {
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
		{WithMode(ModeStateful), WithArgs("-mode", "stateful")},
		{WithSAN("x"), WithArgs("--san=x")},
	}
	for i, c := range ok {
		if err := build(c...).checkConflicts(); err != nil {
			t.Errorf("case %d: %v", i, err)
		}
	}
}

func TestEnvConflicts(t *testing.T) {
	bad := []struct {
		name string
		opts []Option
		want string
	}{
		{"env vs typed", []Option{WithEnv(map[string]string{"EPP_MOCK_MODE": "stateless"}), WithMode(ModeStateful)}, `EPP_MOCK_MODE (WithEnv) vs WithMode: "stateless" != "stateful"`},
		{"env vs args", []Option{WithEnv(map[string]string{"EPP_MOCK_MODE": "stateless"}), WithArgs("--mode=stateful")}, "EPP_MOCK_MODE (WithEnv) vs WithArgs -mode"},
		{"clock", []Option{WithEnv(map[string]string{"EPP_MOCK_CLOCK_START": "2030-01-01T00:00:00Z"}), WithClockStart(time.Date(2031, 1, 1, 0, 0, 0, 0, time.UTC))}, "EPP_MOCK_CLOCK_START (WithEnv) vs WithClockStart"},
	}
	for _, c := range bad {
		err := build(c.opts...).checkConflicts()
		if !errors.Is(err, ErrArgConflict) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	good := [][]Option{
		{WithEnv(map[string]string{"EPP_MOCK_MODE": "stateful"}), WithMode(ModeStateful)},
		{WithEnv(map[string]string{"EPP_MOCK_CLOCK_START": "2030-01-01T01:00:00+01:00"}), WithClockStart(time.Date(2030, 1, 1, 0, 0, 0, 0, time.UTC))},
		{WithEnv(map[string]string{"UNRELATED": "x"}), WithMode(ModeStateful)},
	}
	for i, c := range good {
		if err := build(c...).checkConflicts(); err != nil {
			t.Errorf("good %d: %v", i, err)
		}
	}
	err := build(WithAdmin(), WithAdminToken("tok-aaa"), WithEnv(map[string]string{"EPP_MOCK_ADMIN_TOKEN": "tok-bbb"})).checkConflicts()
	if !errors.Is(err, ErrArgConflict) || strings.Contains(err.Error(), "tok-") {
		t.Errorf("token conflict: %v", err)
	}
}

func TestTokenAdoptionAndMergedEnv(t *testing.T) {
	o := build(WithAdmin(), WithEnv(map[string]string{"EPP_MOCK_ADMIN_TOKEN": "user-tok", "X": "1"}))
	if err := o.checkConflicts(); err != nil {
		t.Fatal(err)
	}
	if err := o.resolveAdminToken(); err != nil {
		t.Fatal(err)
	}
	if got := o.mergedEnv(); got["EPP_MOCK_ADMIN_TOKEN"] != "user-tok" || got["X"] != "1" {
		t.Fatalf("merged = %v", got)
	}
	g := build(WithAdmin())
	if err := g.resolveAdminToken(); err != nil {
		t.Fatal(err)
	}
	if tok := g.mergedEnv()["EPP_MOCK_ADMIN_TOKEN"]; len(tok) != 32 {
		t.Fatalf("generated token = %q", tok)
	}
	if got := build(WithMode(ModeStateful)).mergedEnv(); len(got) != 0 {
		t.Fatalf("merged = %v", got)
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

func TestLifecycleOptions(t *testing.T) {
	args := []struct {
		name string
		opt  []Option
		want []string
	}{
		{"rgp", []Option{WithRGP(RGPPeriods{})}, []string{"-rgp"}},
		{"rgp periods", []Option{WithRGP(RGPPeriods{Redemption: time.Hour, PendingDelete: 2 * time.Hour, PendingRestore: 3 * time.Hour})},
			[]string{"-rgp", "-rgp-redemption", "1h0m0s", "-rgp-pending-delete", "2h0m0s", "-rgp-pending-restore", "3h0m0s"}},
		{"clock", []Option{WithClock(ClockRunning)}, []string{"-clock", "running"}},
		{"window zero", []Option{WithTransferWindow(0)}, []string{"-transfer-window", "0s"}},
		{"grace", []Option{WithDeleteGrace(90 * time.Second)}, []string{"-delete-grace", "1m30s"}},
		{"stateless ok", []Option{WithMode(ModeStateless), WithRGP(RGPPeriods{})}, []string{"-mode", "stateless", "-rgp"}},
	}
	for _, c := range args {
		o := build(c.opt...)
		if err := o.validateEPP(); err != nil {
			t.Errorf("%s: %v", c.name, err)
		}
		if got := o.eppArgs(); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %v want %v", c.name, got, c.want)
		}
	}
	for name, opt := range map[string]Option{
		"clock":  WithClock("bogus"),
		"window": WithTransferWindow(-time.Second),
		"grace":  WithDeleteGrace(-time.Second),
		"rgp":    WithRGP(RGPPeriods{Redemption: -1}),
	} {
		if err := build(opt).validateEPP(); err == nil {
			t.Errorf("%s: want error", name)
		}
	}
	env := func(v string) Option { return WithEnv(map[string]string{"EPP_MOCK_TRANSFER_WINDOW": v}) }
	if err := build(env("30s"), WithTransferWindow(15*time.Second)).checkConflicts(); !errors.Is(err, ErrArgConflict) {
		t.Errorf("window conflict: %v", err)
	}
	if err := build(env("15000ms"), WithTransferWindow(15*time.Second)).checkConflicts(); err != nil {
		t.Errorf("window equal: %v", err)
	}
	for _, opt := range []Option{WithRGP(RGPPeriods{}), WithClock(ClockFrozen), WithTransferWindow(0), WithDeleteGrace(0)} {
		if build(opt).rriUnsupported() == "" {
			t.Error("rriUnsupported empty for lifecycle option")
		}
	}
}

func TestPhase21Options(t *testing.T) {
	cases := []struct {
		name string
		opt  []Option
		want []string
	}{
		{"grace", []Option{WithRGP(RGPPeriods{}), WithGrace(GracePeriods{})}, []string{"-rgp", "-grace"}},
		{"grace periods", []Option{WithRGP(RGPPeriods{}), WithGrace(GracePeriods{Add: time.Hour, Renew: 2 * time.Hour, AutoRenew: 3 * time.Hour, Transfer: 4 * time.Hour})},
			[]string{"-rgp", "-grace", "-add-grace", "1h0m0s", "-renew-grace", "2h0m0s", "-autorenew-grace", "3h0m0s", "-transfer-grace", "4h0m0s"}},
		{"exdate", []Option{WithExdateMode(ExdateAutoRenew)}, []string{"-exdate-mode", "autorenew"}},
		{"lock", []Option{WithTransferLock(time.Hour)}, []string{"-transfer-lock", "1h0m0s"}},
		{"contact", []Option{WithContactTransfer()}, []string{"-contact-transfer"}},
		{"host attr", []Option{WithHostAttr()}, []string{"-host-attr"}},
		{"restore mode", []Option{WithRestoreMode("request")}, []string{"-restore-mode", "request"}},
		{"poll format", []Option{WithPollFormat("profile")}, []string{"-poll-format", "profile"}},
		{"validate requests", []Option{WithValidateRequests("reject")}, []string{"-validate-requests", "reject"}},
		{"xsd dir", []Option{WithXSDDir(".")}, []string{"-xsd-dir", "/etc/epp-mock/xsd"}},
		{"validate responses", []Option{WithValidateResponses()}, []string{"-validate-responses"}},
		{"validate replayed", []Option{WithValidateResponses(), WithValidateReplayedResponses()}, []string{"-validate-responses", "-validate-responses-include-replay"}},
		{"poll", []Option{WithPollEvents(PollPurge, PollExpiry)}, []string{"-poll-events", "purge,expiry"}},
		{"poll registry", []Option{WithPollEvents(PollRegistryLock, PollContactCleanup)}, []string{"-poll-events", "registry_lock,contact_cleanup"}},
		{"poll pandata", []Option{WithPollEventPanData()}, []string{"-poll-event-pandata"}},
		{"pending", []Option{WithPendingActions(PendingCreate, PendingTransfer)}, []string{"-pending-actions", "create,transfer"}},
		{"cleanup interval", []Option{WithContactCleanupInterval(24 * time.Hour)}, []string{"-contact-cleanup-interval", "24h0m0s"}},
		{"quarantine", []Option{WithQuarantine(960 * time.Hour)}, []string{"-quarantine", "960h0m0s"}},
		{"quarantine none", []Option{WithQuarantine(GraceNone)}, []string{"-quarantine", "none"}},
		{"cleanup none", []Option{WithContactCleanupInterval(GraceNone)}, []string{"-contact-cleanup-interval", "none"}},
	}
	for _, c := range cases {
		o := build(c.opt...)
		if err := o.validateEPP(); err != nil {
			t.Errorf("%s: %v", c.name, err)
		}
		if got := o.eppArgs(); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %v want %v", c.name, got, c.want)
		}
		if err := o.checkConflicts(); err != nil {
			t.Errorf("%s: conflicts: %v", c.name, err)
		}
		if o.rriUnsupported() == "" {
			t.Errorf("%s: rriUnsupported empty", c.name)
		}
	}
	for name, opt := range map[string][]Option{
		"restore mode bogus":      {WithRestoreMode("bogus")},
		"poll format bogus":       {WithPollFormat("bogus")},
		"validate requests bogus": {WithValidateRequests("bogus")},
		"replayed alone":          {WithValidateReplayedResponses()},
		"xsd dir missing":         {WithXSDDir("/nonexistent-xsd-dir")},
		"grace without rgp":       {WithGrace(GracePeriods{})},
		"negative grace":          {WithRGP(RGPPeriods{}), WithGrace(GracePeriods{Add: -1})},
		"negative lock":           {WithTransferLock(-1)},
		"negative cleanup":        {WithContactCleanupInterval(-1)},
		"negative quarantine":     {WithQuarantine(-1)},
		"bad exdate":              {WithExdateMode("bogus")},
		"bad poll":                {WithPollEvents("bogus")},
		"bad pending":             {WithPendingActions("bogus")},
	} {
		if err := build(opt...).validateEPP(); err == nil {
			t.Errorf("%s: want error", name)
		}
	}
	env := WithEnv(map[string]string{"EPP_MOCK_EXDATE_MODE": "expire"})
	if err := build(env, WithExdateMode(ExdateAutoRenew)).checkConflicts(); !errors.Is(err, ErrArgConflict) {
		t.Errorf("exdate conflict: %v", err)
	}
	if err := build(env, WithExdateMode(ExdateExpire)).checkConflicts(); err != nil {
		t.Errorf("exdate equal: %v", err)
	}
}

func TestBytesOptions(t *testing.T) {
	src := []byte("a: 1")
	o := build(WithSeedBytes(src), WithFixturesBytes([]byte("f: 1")), WithReplayBytes([]byte("r: 1")), WithReplayStrict())
	src[0] = 'X'
	if err := o.validateEPP(); err != nil {
		t.Fatal(err)
	}
	args := strings.Join(o.eppArgs(), " ")
	for _, w := range []string{"-seed /etc/epp-mock/seed.yaml", "-fixtures /etc/epp-mock/fixtures.yaml", "-replay /etc/epp-mock/replay.yaml", "-replay-strict"} {
		if !strings.Contains(args, w) {
			t.Errorf("args %q missing %q", args, w)
		}
	}
	for round := 0; round < 2; round++ {
		files := o.containerFiles()
		if len(files) != 3 {
			t.Fatalf("got %d files", len(files))
		}
		f := files[0]
		if f.HostFilePath != "" || f.ContainerFilePath != containerSeedPath || f.Reader == nil {
			t.Fatalf("file = %+v", f)
		}
		b, err := io.ReadAll(f.Reader)
		if err != nil || string(b) != "a: 1" {
			t.Errorf("round %d: content %q err %v", round, b, err)
		}
	}
	if tv := o.typedValues()["seed"]; tv.option != "WithSeedBytes" || tv.value != containerSeedPath {
		t.Errorf("typed = %+v", tv)
	}
}

func TestBytesExclusivityAndValidation(t *testing.T) {
	p := tmpFile(t, "x.yaml")
	for _, c := range []struct {
		name string
		opts []Option
		want string
	}{
		{"seed", []Option{WithSeed(p), WithSeedBytes([]byte("a: 1"))}, "WithSeed vs WithSeedBytes"},
		{"fixtures", []Option{WithFixtures(p), WithFixturesBytes([]byte("a: 1"))}, "WithFixtures vs WithFixturesBytes"},
		{"replay", []Option{WithReplay(p), WithReplayBytes([]byte("a: 1"))}, "WithReplay vs WithReplayBytes"},
		{"empty", []Option{WithSeedBytes(nil)}, "eppmock: WithSeedBytes: content is empty"},
	} {
		err := build(c.opts...).validateEPP()
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v", c.name, err)
		}
		if c.name != "empty" && !errors.Is(err, ErrArgConflict) {
			t.Errorf("%s: not ErrArgConflict: %v", c.name, err)
		}
	}
	if err := build(WithReplayStrict()).validateEPP(); err == nil {
		t.Error("strict alone should fail")
	}
	if err := build(WithReplayBytes([]byte("r: 1")), WithReplayStrict()).validateEPP(); err != nil {
		t.Error(err)
	}
	err := build(WithEnv(map[string]string{"EPP_MOCK_SEED": "/other"}), WithSeedBytes([]byte("a: 1"))).checkConflicts()
	if !errors.Is(err, ErrArgConflict) {
		t.Errorf("env conflict err = %v", err)
	}
}
