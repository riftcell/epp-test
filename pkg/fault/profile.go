package fault

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"gopkg.in/yaml.v3"
)

// PerOpRule matches a raw frame substring and applies one or more faults.
// First matching rule in the PerOp list wins (D-02).
type PerOpRule struct {
	// Match selects the operation. A command-name pattern (domain:create, domain:*, *:create, *, poll)
	// matches the classified command regardless of namespace prefix; any other value is matched with
	// strings.Contains against the raw frame (v1.2.x behaviour). login, logout and hello are never
	// matched by name.
	Match string `yaml:"match" json:"match"`
	// Delay is an additional response delay stacked on top of ResponseDelay (additive per D-06).
	// A Go duration ("500ms") or a range ("50ms-500ms"). Empty means no extra delay.
	Delay string `yaml:"delay" json:"delay,omitempty"`
	// ResultCode overrides the EPP result code. Reserved for future use; 0 means no override.
	ResultCode int `yaml:"result_code" json:"result_code,omitempty"`
	// Mismatch triggers ActionMismatch response for this operation (EPP only, D-08).
	Mismatch bool `yaml:"mismatch" json:"mismatch,omitempty"`
	// Disconnect causes ActionDisconnect when this operation matches (D-04 on-op).
	Disconnect bool `yaml:"disconnect" json:"disconnect,omitempty"`
	// MalformedFrame corrupts the response to this operation (same kinds as the global field).
	MalformedFrame string `yaml:"malformed_frame" json:"malformed_frame,omitempty"`
	// Logins limits this rule to the listed login clIDs. Empty means every login.
	Logins []string `yaml:"logins" json:"logins,omitempty"`

	delaySpec DelaySpec // resolved from Delay by ParseDurations; unexported
}

// FaultProfile holds the static configuration for fault simulation.
// Treat it as read-only after ParseDurations() is called.
// Duration fields are strings because yaml.v3 cannot parse "2s" into time.Duration.
type FaultProfile struct {
	// ConnectDelay: sleep before any protocol action (D-05). E.g. "2s", "500ms".
	ConnectDelay string `yaml:"connect_delay" json:"connect_delay,omitempty"`
	// ResponseDelay: global sleep before every response write (D-06). E.g. "100ms" or "50ms-500ms".
	ResponseDelay string `yaml:"response_delay" json:"response_delay,omitempty"`
	// LoginDelay: sleep before the login response only. Same forms as ResponseDelay.
	LoginDelay string `yaml:"login_delay" json:"login_delay,omitempty"`
	// LoginMode: always|flap|hang|disconnect (D-03). Empty = normal login.
	LoginMode string `yaml:"login_mode" json:"login_mode,omitempty"`
	// LoginFailCount: number of initial failures in flap mode (D-03).
	LoginFailCount int `yaml:"login_fail_count" json:"login_fail_count,omitempty"`
	// DisconnectAt: "pre-greeting" or "post-greeting" (D-04).
	DisconnectAt string `yaml:"disconnect_at" json:"disconnect_at,omitempty"`
	// DisconnectAfter: close after N non-login operations. 0 = disabled (D-04).
	DisconnectAfter int `yaml:"disconnect_after" json:"disconnect_after,omitempty"`
	// MalformedFrame: a malformed-frame kind (D-07). EPP only for invalid_xml and garbage.
	MalformedFrame string `yaml:"malformed_frame" json:"malformed_frame,omitempty"`
	// SplitWrites: "<bytes>[,<delay>]" writes each response in chunks of that size.
	SplitWrites string `yaml:"split_writes" json:"split_writes,omitempty"`
	// FaultMismatch: global op selector enabling mismatch (D-08), e.g. "domain:create". Same matching
	// semantics as PerOpRule.Match: command-name pattern by classified name, otherwise raw substring.
	FaultMismatch string `yaml:"fault_mismatch" json:"fault_mismatch,omitempty"`
	// Logins limits the profile-level faults to the listed login clIDs. Empty means every login.
	Logins []string `yaml:"logins" json:"logins,omitempty"`
	// PerOp: per-operation fault rules. First match wins (D-02).
	PerOp []PerOpRule `yaml:"per_op" json:"per_op,omitempty"`

	connectDelay time.Duration // resolved by ParseDurations
	responseSpec DelaySpec     // resolved by ParseDurations
	loginDelay   DelaySpec     // resolved by ParseDurations
	split        SplitSpec     // resolved by ParseDurations
	splitSet     bool          // true when SplitWrites is set
}

// ParseDurations parses all duration string fields into unexported fields.
// Must be called after decoding and after any CLI flag overrides, before NewFaultEngine.
func (p *FaultProfile) ParseDurations() error {
	if p.ConnectDelay != "" {
		d, err := time.ParseDuration(p.ConnectDelay)
		if err != nil {
			return fmt.Errorf("connect_delay: %w", err)
		}
		p.connectDelay = d
	}
	var err error
	if p.responseSpec, err = ParseDelaySpec("response_delay", p.ResponseDelay); err != nil {
		return err
	}
	if p.loginDelay, err = ParseDelaySpec("login_delay", p.LoginDelay); err != nil {
		return err
	}
	if p.split, p.splitSet, err = ParseSplitWrites("split_writes", p.SplitWrites); err != nil {
		return err
	}
	for i := range p.PerOp {
		spec, err := ParseDelaySpec(fmt.Sprintf("per_op[%d].delay", i), p.PerOp[i].Delay)
		if err != nil {
			return err
		}
		p.PerOp[i].delaySpec = spec
	}
	return nil
}

var (
	loginModes     = map[string]bool{"": true, "always": true, "flap": true, "hang": true, "disconnect": true}
	disconnectAts  = map[string]bool{"": true, "pre-greeting": true, "post-greeting": true}
	malformedKinds = map[string]bool{
		"": true, "length_overflow": true, "length_huge": true, "zero_length": true, "short_header": true,
		"truncate_close": true, "invalid_xml": true, "garbage": true,
	}
)

// preLoginFields lists the profile fields that fire before any login is known. A profile that
// limits itself to logins cannot use them. Fields are rejected by default; add new pre-login
// fields here.
func (p *FaultProfile) preLoginFields() []struct {
	name string
	set  bool
} {
	return []struct {
		name string
		set  bool
	}{
		{"connect_delay", p.ConnectDelay != ""},
		{"disconnect_at", p.DisconnectAt != ""},
	}
}

// Validate checks enum values, ranges and field combinations.
func (p *FaultProfile) Validate() error {
	if !loginModes[p.LoginMode] {
		return fmt.Errorf("login_mode: unknown value %q (want always|flap|hang|disconnect)", p.LoginMode)
	}
	if !disconnectAts[p.DisconnectAt] {
		return fmt.Errorf("disconnect_at: unknown value %q (want pre-greeting|post-greeting)", p.DisconnectAt)
	}
	if !malformedKinds[p.MalformedFrame] {
		return fmt.Errorf("malformed_frame: unknown value %q", p.MalformedFrame)
	}
	if p.DisconnectAfter < 0 {
		return fmt.Errorf("disconnect_after: must not be negative, got %d", p.DisconnectAfter)
	}
	if p.LoginFailCount < 0 {
		return fmt.Errorf("login_fail_count: must not be negative, got %d", p.LoginFailCount)
	}
	for i, r := range p.PerOp {
		if !malformedKinds[r.MalformedFrame] {
			return fmt.Errorf("per_op[%d].malformed_frame: unknown value %q", i, r.MalformedFrame)
		}
	}
	if len(p.Logins) > 0 {
		for _, f := range p.preLoginFields() {
			if f.set {
				return fmt.Errorf("logins: %s cannot be limited to logins (it fires before login)", f.name)
			}
		}
	}
	return nil
}

// ValidateRRI additionally rejects fields that need an XML body (the RRI wire is text).
func (p *FaultProfile) ValidateRRI() error {
	if err := p.Validate(); err != nil {
		return err
	}
	xmlOnly := func(v string) bool { return v == "invalid_xml" || v == "garbage" }
	if xmlOnly(p.MalformedFrame) {
		return fmt.Errorf("malformed_frame: %q is not supported for RRI (no XML body)", p.MalformedFrame)
	}
	for i, r := range p.PerOp {
		if xmlOnly(r.MalformedFrame) {
			return fmt.Errorf("per_op[%d].malformed_frame: %q is not supported for RRI (no XML body)", i, r.MalformedFrame)
		}
	}
	return nil
}

// decodeYAML decodes strictly: unknown keys are an error. Empty input yields a zero profile.
func decodeYAML(data []byte) (FaultProfile, error) {
	var p FaultProfile
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&p); err != nil && !errors.Is(err, io.EOF) {
		return FaultProfile{}, err //nolint:wrapcheck // callers add context
	}
	return p, nil
}

// ParseProfileRaw decodes a YAML (or JSON) profile strictly WITHOUT resolving durations or
// validating, so the caller can apply overrides first and then call ParseDurations and Validate.
func ParseProfileRaw(data []byte) (FaultProfile, error) {
	p, err := decodeYAML(data)
	if err != nil {
		return FaultProfile{}, fmt.Errorf("fault: parse profile: %w", err)
	}
	return p, nil
}

// HasDelayRange reports whether any delay in the profile is a min-max range (drawn from the
// seeded RNG). Call after ParseDurations.
func (p FaultProfile) HasDelayRange() bool {
	if p.responseSpec.IsRange() || p.loginDelay.IsRange() {
		return true
	}
	for _, r := range p.PerOp {
		if r.delaySpec.IsRange() {
			return true
		}
	}
	return false
}

// ParseProfile decodes a YAML (or JSON, which is valid YAML) profile strictly, then resolves
// durations and validates.
func ParseProfile(data []byte) (FaultProfile, error) {
	p, err := ParseProfileRaw(data)
	if err != nil {
		return FaultProfile{}, err
	}
	if err := p.ParseDurations(); err != nil {
		return FaultProfile{}, err
	}
	if err := p.Validate(); err != nil {
		return FaultProfile{}, err
	}
	return p, nil
}

// ParseProfileJSON decodes a JSON profile, refusing unknown fields, then resolves durations and
// validates.
func ParseProfileJSON(data []byte) (FaultProfile, error) {
	var p FaultProfile
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&p); err != nil {
		return FaultProfile{}, fmt.Errorf("fault: parse profile: %w", err)
	}
	if err := p.ParseDurations(); err != nil {
		return FaultProfile{}, err
	}
	if err := p.Validate(); err != nil {
		return FaultProfile{}, err
	}
	return p, nil
}

// LoadProfile reads and unmarshals a YAML fault profile from path.
// Unknown keys are ignored, exactly as in v1.4 (the compat suite pins this); use
// LoadProfileStrict to refuse them.
// Does NOT call ParseDurations or Validate: the caller applies flag overrides first.
// Returns a zero-value FaultProfile (no faults) if path is empty.
func LoadProfile(path string) (FaultProfile, error) {
	return loadProfile(path, false)
}

// LoadProfileStrict is LoadProfile but refuses unknown keys with an error naming the key.
func LoadProfileStrict(path string) (FaultProfile, error) {
	return loadProfile(path, true)
}

func loadProfile(path string, strict bool) (FaultProfile, error) {
	if path == "" {
		return FaultProfile{}, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return FaultProfile{}, fmt.Errorf("fault: read %q: %w", path, err)
	}
	var p FaultProfile
	if strict {
		p, err = decodeYAML(data)
	} else {
		err = yaml.Unmarshal(data, &p)
	}
	if err != nil {
		return FaultProfile{}, fmt.Errorf("fault: parse %q: %w", path, err)
	}
	return p, nil
}
