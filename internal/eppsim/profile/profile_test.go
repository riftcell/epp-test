//go:build unit

package profile

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/eppsim/result"
)

func capture(p *Profile) *[]string {
	var lines []string
	p.logf = func(format string, args ...any) { lines = append(lines, fmt.Sprintf(format, args...)) }
	return &lines
}

func TestGetGeneric(t *testing.T) {
	for _, name := range []string{"", "generic"} {
		p, err := Get(name)
		require.NoError(t, err)
		assert.Equal(t, "generic", p.Name())
		assert.True(t, p.Generic())
		assert.Equal(t, "", p.Label())
		assert.Nil(t, p.ExtURIs())
		assert.Equal(t, Defaults{}, p.Defaults())
		assert.Equal(t, 0, p.GuessRules())
		assert.Equal(t, Info{Name: "generic", Provenance: "RFC baseline (no registry profile)"}, p.Info())
	}
}

func TestGetUnknown(t *testing.T) {
	for _, name := range []string{"foo", "NICAT", "denic"} {
		_, err := Get(name)
		require.ErrorIs(t, err, ErrUnknown)
		assert.Equal(t, fmt.Sprintf("unknown profile %q (want generic, nicat, internetx or eurid)", name), err.Error())
	}
}

func TestGetFreshInstances(t *testing.T) {
	a, err := Get("nicat")
	require.NoError(t, err)
	b, err := Get("nicat")
	require.NoError(t, err)
	assert.NotSame(t, a, b)
}

func TestLabel(t *testing.T) {
	for _, name := range Names() {
		p, err := Get(name)
		require.NoError(t, err)
		assert.LessOrEqual(t, len(p.Label()), 64, name)
		if name != "generic" {
			assert.Equal(t, "epp-mock "+name+": documentation-based, not OT&E-verified", p.Label())
			assert.Contains(t, p.Label(), "documentation-based, not OT&E-verified")
		}
	}
}

func TestExtURIs(t *testing.T) {
	want := map[string][]string{
		"nicat":     {"http://www.nic.at/xsd/at-ext-verification-1.0"},
		"internetx": {"urn:ietf:params:xml:ns:epp:fee-1.0", "urn:org:domainrobot:ns:ext-1.0"},
		"eurid": {
			"urn:ietf:params:xml:ns:contact-ext-1.3", "urn:ietf:params:xml:ns:domain-ext-2.4",
			"urn:ietf:params:xml:ns:nsgroup-1.1", "urn:ietf:params:xml:ns:homoglyph-1.0",
			"urn:ietf:params:xml:ns:dnsQuality-2.0",
		},
	}
	for name, uris := range want {
		p, err := Get(name)
		require.NoError(t, err)
		assert.Equal(t, uris, p.ExtURIs(), name)
	}
}

func TestDefaults(t *testing.T) {
	n, _ := Get("nicat")
	assert.True(t, n.Defaults().TransferImmediate)
	e, _ := Get("eurid")
	d := e.Defaults()
	assert.Equal(t, 960*time.Hour, d.AuthInfoTTL)
	assert.True(t, strings.HasPrefix(d.AuthInfoTTLReason, "[eurid.authinfo.ttl] "), d.AuthInfoTTLReason)
	assert.Contains(t, d.AuthInfoTTLReason, "40 days")
	i, _ := Get("internetx")
	assert.Equal(t, Defaults{}, i.Defaults())
}

func TestGuessRulesAndInfo(t *testing.T) {
	for _, name := range Names() {
		if name == "generic" {
			continue
		}
		p, err := Get(name)
		require.NoError(t, err)
		want := 0
		for _, r := range p.Ledger().Rules {
			if r.Confidence == Guess {
				want++
			}
		}
		assert.Equal(t, want, p.GuessRules(), name)
		assert.Equal(t, Info{Name: name, Provenance: "documentation-based, not OT&E-verified", GuessRules: want, Rules: len(p.Ledger().Rules)}, p.Info())
	}
	e, _ := Get("eurid")
	assert.GreaterOrEqual(t, e.GuessRules(), 2)
}

func TestReject(t *testing.T) {
	p, _ := Get("eurid")
	capture(p)
	s := p.Reject(result.CodePolicyError, "eurid.namespace.form", "v", "x")
	assert.Equal(t, &result.Spec{Code: result.CodePolicyError, Value: "v", Reason: "[eurid.namespace.form] x"}, s)

	long := p.Reject(result.CodePolicyError, "eurid.namespace.form", "v", strings.Repeat("é", 200))
	assert.LessOrEqual(t, len(long.Reason), result.MaxDetailLen)
	assert.True(t, strings.HasPrefix(long.Reason, "[eurid.namespace.form] "))
	assert.NotContains(t, long.Reason, "�")
	assert.True(t, strings.ToValidUTF8(long.Reason, "") == long.Reason)
}

func TestFire(t *testing.T) {
	p, _ := Get("eurid")
	lines := capture(p)
	for range 5 {
		p.Fire("eurid.namespace.form")
	}
	require.Len(t, *lines, 1)
	assert.Contains(t, (*lines)[0], "guess rule eurid.namespace.form")

	p.Fire("eurid.authinfo.ttl") // inferred: silent
	assert.Len(t, *lines, 1)

	p.Fire("eurid.nope.nope")
	require.Len(t, *lines, 2)
	assert.Contains(t, (*lines)[1], "unknown rule id eurid.nope.nope")

	q, _ := Get("generic")
	lines2 := capture(q)
	q.Fire("eurid.namespace.form")
	assert.Len(t, *lines2, 1)
}

func TestLoadRejectsUnknownRuleRef(t *testing.T) {
	ledger := []byte(`profile: nicat
rules:
  - id: nicat.a.b
    confidence: guess
    description: d
    source: {url: "https://example.com", retrieved: 2026-12-11}
`)
	good := []byte("name: nicat\next_uris:\n  - {uri: \"urn:x\", rules: [nicat.a.b]}\n")
	_, err := load("nicat", good, ledger, nicatHooks{})
	require.NoError(t, err)

	bad := []byte("name: nicat\next_uris:\n  - {uri: \"urn:x\", rules: [nicat.missing.rule]}\n")
	_, err = load("nicat", bad, ledger, nicatHooks{})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "nicat.missing.rule")

	nocite := []byte("name: nicat\next_uris:\n  - {uri: \"urn:x\"}\n")
	_, err = load("nicat", nocite, ledger, nicatHooks{})
	require.Error(t, err)
}

func TestHooksNoOp(t *testing.T) {
	p, _ := Get("nicat")
	assert.Nil(t, p.PreContactCreate(Env{}, nil, nil))
	assert.Nil(t, p.PreContactUpdate(Env{}, nil, nil))
	q, _ := Get("generic")
	assert.Equal(t, "", q.ContactInfoExt(Env{}, storeContact()))
	x, s := p.DomainCheckExt(Env{}, nil, nil)
	assert.Equal(t, "", x)
	assert.Nil(t, s)
	assert.True(t, Env{}.CanEmit("urn:x"))
	assert.False(t, Env{Emit: func(string) bool { return false }}.CanEmit("urn:x"))
}
