package eppmock

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestFaultProfileYAMLEnv(t *testing.T) {
	o := build(WithFaultProfileYAML("response_delay: 1s"))
	if err := o.validateEPP(); err != nil {
		t.Fatal(err)
	}
	if got := o.mergedEnv()["EPP_MOCK_FAULT_PROFILE_YAML"]; got != "response_delay: 1s" {
		t.Errorf("env = %q", got)
	}
	if err := o.checkConflicts(); err != nil {
		t.Errorf("unexpected conflict: %v", err)
	}
	same := build(WithFaultProfileYAML("a: 1"), WithEnv(map[string]string{"EPP_MOCK_FAULT_PROFILE_YAML": "a: 1"}))
	if err := same.checkConflicts(); err != nil {
		t.Errorf("identical values must be accepted: %v", err)
	}
	diff := build(WithFaultProfileYAML("a: 1"), WithEnv(map[string]string{"EPP_MOCK_FAULT_PROFILE_YAML": "b: 2"}))
	if err := diff.checkConflicts(); !errors.Is(err, ErrArgConflict) {
		t.Errorf("want ErrArgConflict, got %v", err)
	}
}

func TestSeedYAMLConflicts(t *testing.T) {
	p := tmpFile(t, "seed.yaml")
	for name, opts := range map[string][]Option{
		"WithSeed":      {WithSeed(p), WithSeedYAML("x: 1")},
		"WithSeedBytes": {WithSeedBytes([]byte("x: 1")), WithSeedYAML("x: 1")},
	} {
		err := build(opts...).validateEPP()
		if !errors.Is(err, ErrArgConflict) || !strings.Contains(err.Error(), name) || !strings.Contains(err.Error(), "WithSeedYAML") {
			t.Errorf("%s: err = %v", name, err)
		}
	}
	o := build(WithSeedYAML("domains: []"))
	if err := o.validateEPP(); err != nil {
		t.Fatal(err)
	}
	if o.mergedEnv()["EPP_MOCK_SEED_YAML"] != "domains: []" {
		t.Errorf("env = %v", o.mergedEnv())
	}
	if err := build(WithSeedYAML("")).validateEPP(); err == nil {
		t.Error("empty seed YAML accepted")
	}
}

func TestSplitWrites(t *testing.T) {
	e := build(WithSplitWrites(5, 10*time.Millisecond))
	if err := e.validateEPP(); err != nil {
		t.Fatal(err)
	}
	if got := e.mergedEnv()["EPP_MOCK_SPLIT_WRITES"]; got != "5,10ms" {
		t.Errorf("epp env = %q", got)
	}
	if got := build(WithSplitWrites(8, 0)).splitValue(); got != "8" {
		t.Errorf("no-delay value = %q", got)
	}
	r := build(WithSplitWrites(5, 10*time.Millisecond))
	if name := r.rriUnsupported(); name != "" {
		t.Errorf("RRI rejects %s", name)
	}
	if err := r.validateRRI(); err != nil {
		t.Fatal(err)
	}
	if got := r.rriEnv()["RRI_MOCK_SPLIT_WRITES"]; got != "5,10ms" {
		t.Errorf("rri env = %q", got)
	}
	for _, o := range []*options{build(WithSplitWrites(0, 0)), build(WithSplitWrites(3, -time.Second))} {
		if err := o.validateEPP(); err == nil || !strings.Contains(err.Error(), "WithSplitWrites") {
			t.Errorf("EPP err = %v", err)
		}
		if err := o.validateRRI(); err == nil || !strings.Contains(err.Error(), "WithSplitWrites") {
			t.Errorf("RRI err = %v", err)
		}
	}
}

func TestMalformedFrame(t *testing.T) {
	r := build(WithMalformedFrame("length_huge"))
	if name := r.rriUnsupported(); name != "" {
		t.Errorf("RRI rejects %s", name)
	}
	if err := r.validateRRI(); err != nil {
		t.Fatal(err)
	}
	if got := r.rriEnv()["RRI_MOCK_MALFORMED_FRAME"]; got != "length_huge" {
		t.Errorf("rri env = %q", got)
	}
	for _, k := range []string{"invalid_xml", "garbage", "nope"} {
		err := build(WithMalformedFrame(k)).validateRRI()
		if err == nil || !strings.Contains(err.Error(), "length_overflow") {
			t.Errorf("RRI kind %s: err = %v", k, err)
		}
	}
	if err := build(WithMalformedFrame("nope")).validateEPP(); err == nil || !strings.Contains(err.Error(), "garbage") {
		t.Errorf("EPP unknown kind err = %v", err)
	}
	e := build(WithMalformedFrame("garbage"))
	if err := e.validateEPP(); err != nil {
		t.Fatal(err)
	}
	if got := e.mergedEnv()["EPP_MOCK_FAULT_PROFILE_YAML"]; got != "malformed_frame: garbage" {
		t.Errorf("epp env = %q", got)
	}
	both := build(WithMalformedFrame("garbage"), WithFaultProfileYAML("response_delay: 1s"))
	if err := both.validateEPP(); !errors.Is(err, ErrArgConflict) || !strings.Contains(err.Error(), "malformed_frame in the YAML") {
		t.Errorf("both err = %v", err)
	}
}

func TestTLSFiles(t *testing.T) {
	cert, key := tmpFile(t, "cert.pem"), tmpFile(t, "key.pem")
	o := build(WithTLSFiles(cert, key))
	if err := o.validateEPP(); err != nil {
		t.Fatal(err)
	}
	env := o.mergedEnv()
	if env["EPP_MOCK_TLS_CERT"] != "/tls/cert.pem" || env["EPP_MOCK_TLS_KEY"] != "/tls/key.pem" {
		t.Errorf("env = %v", env)
	}
	got := map[string]string{}
	for _, f := range o.containerFiles() {
		got[f.ContainerFilePath] = f.HostFilePath
	}
	if got["/tls/cert.pem"] != cert || got["/tls/key.pem"] != key {
		t.Errorf("files = %v", got)
	}
	if err := build(WithTLSFiles("/no/such/cert.pem", key)).validateEPP(); err == nil || !strings.Contains(err.Error(), "WithTLSFiles") {
		t.Errorf("missing file err = %v", err)
	}
	if err := build(WithTLSFiles(cert, key), WithSAN("a.example")).validateEPP(); !errors.Is(err, ErrArgConflict) {
		t.Errorf("SAN conflict err = %v", err)
	}
	if name := o.rriUnsupported(); name != "WithTLSFiles" {
		t.Errorf("rriUnsupported = %q", name)
	}
}

func TestFaultOptionsEPPOnlyOnRRI(t *testing.T) {
	for name, opt := range map[string]Option{
		"WithFaultProfileYAML": WithFaultProfileYAML("a: 1"),
		"WithSeedYAML":         WithSeedYAML("a: 1"),
	} {
		if got := build(opt).rriUnsupported(); got != name {
			t.Errorf("%s: rriUnsupported = %q", name, got)
		}
	}
}
