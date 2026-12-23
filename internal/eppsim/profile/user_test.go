//go:build unit

package profile

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/eppsim/store"
)

func TestUserMinimal(t *testing.T) {
	p, err := ParseUser("t.yaml", []byte("name: acme\n"))
	require.NoError(t, err)
	assert.Equal(t, "acme", p.Name())
	assert.Equal(t, "generic", p.Base())
	assert.Empty(t, p.ExtURIs())
	assert.Nil(t, p.PollTemplates())
	assert.True(t, p.UserDefined())
	assert.False(t, p.Generic())
}

func TestUserBaseInheritAndReplace(t *testing.T) {
	nicat, err := Get("nicat")
	require.NoError(t, err)
	require.NotEmpty(t, nicat.ExtURIs())

	p, err := ParseUser("t", []byte("name: acme\nbase: nicat\n"))
	require.NoError(t, err)
	assert.Equal(t, nicat.ExtURIs(), p.ExtURIs())
	assert.Equal(t, nicat.Data().Fees, p.Data().Fees)
	assert.Equal(t, nicat.Ledger(), p.Ledger())

	p, err = ParseUser("t", []byte("name: acme\nbase: nicat\next_uris: []\n"))
	require.NoError(t, err)
	assert.Empty(t, p.ExtURIs())

	p, err = ParseUser("t", []byte("name: acme\nbase: nicat\next_uris:\n  - uri: urn:x\n"))
	require.NoError(t, err)
	assert.Equal(t, []string{"urn:x"}, p.ExtURIs())
}

func TestUserUnknownKeys(t *testing.T) {
	_, err := ParseUser("t", []byte("name: acme\nbogus: 1\n"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "field bogus not found")
	assert.Contains(t, err.Error(), "line")

	for _, y := range []string{
		"name: acme\ndefaults:\n  rgp: {value: true, rule: [x]}\n",
		"name: acme\ndefaults:\n  add_grace: {value: 1h, rule: [x]}\n",
		"name: acme\ndefaults:\n  exdate_mode: {value: off, rule: [x]}\n",
	} {
		_, err := ParseUser("t", []byte(y))
		require.Error(t, err, y)
		assert.Contains(t, err.Error(), "rule not found", y)
		assert.Contains(t, err.Error(), "line", y)
	}
}

func TestUserNameBase(t *testing.T) {
	for _, y := range []string{
		"base: nicat\n", "name: nicat\n", "name: generic\n", "name: Acme!\n", "name: acme\nbase: foo\n",
	} {
		_, err := ParseUser("t", []byte(y))
		require.Error(t, err, y)
	}
	_, err := ParseUser("t", []byte("name: acme\nbase: foo\n"))
	assert.Contains(t, err.Error(), "generic, nicat, internetx or eurid")
	_, err = ParseUser("t", []byte("base: nicat\n"))
	assert.Contains(t, err.Error(), "name")
}

func TestUserSizeAndDocs(t *testing.T) {
	big := "name: acme\n# " + strings.Repeat("x", MaxUserProfileFile) + "\n"
	_, err := ParseUser("t", []byte(big))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "exceeds 262144 bytes")

	_, err = ParseUser("t", []byte("name: acme\n---\nname: b\n"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "multiple")
}

func TestUserAliasBomb(t *testing.T) {
	var sb strings.Builder
	sb.WriteString("name: acme\nx0: &a0 [a,a,a,a,a,a,a,a,a,a]\n")
	for i := 1; i < 10; i++ {
		sb.WriteString("x" + string(rune('0'+i)) + ": &a" + string(rune('0'+i)) + " [")
		for j := 0; j < 10; j++ {
			sb.WriteString("*a" + string(rune('0'+i-1)) + ",")
		}
		sb.WriteString("]\n")
	}
	start := time.Now()
	_, err := ParseUser("t", []byte(sb.String()))
	assert.Less(t, time.Since(start), 2*time.Second)
	assert.Error(t, err)
}

func TestUserRulesIgnored(t *testing.T) {
	p, err := ParseUser("t", []byte("name: acme\ndefaults:\n  transfer_immediate: {value: true, rules: [whatever]}\n  auth_info_ttl: {value: 720h, rules: [nope]}\n"))
	require.NoError(t, err)
	d := p.Defaults()
	assert.True(t, d.TransferImmediate)
	assert.Equal(t, 720*time.Hour, d.AuthInfoTTL)
	assert.Equal(t, "authInfo expired: valid for 30 days after it was set", d.AuthInfoTTLReason)
}

func TestUserValueChecks(t *testing.T) {
	y := `name: acme
defaults:
  auth_info_ttl: 0s
  add_grace: -1h
  exdate_mode: bogus
  transfer_lock: -1h
  delete_grace: -5m
fees:
  currency: eur
  prices: [{tld: x, command: create, amount: "12"}]
poll_messages:
  nope: hi
`
	_, err := ParseUser("t.yaml", []byte(y))
	require.Error(t, err)
	msg := err.Error()
	for _, want := range []string{"auth_info_ttl", "add_grace", "exdate_mode", "transfer_lock", "delete_grace", "fees.currency", "amount", "poll_messages"} {
		assert.Contains(t, msg, want)
	}
	assert.Contains(t, msg, "profile file t.yaml:")
}

func TestUserGraceWithoutRGPOK(t *testing.T) {
	p, err := ParseUser("t", []byte("name: acme\ndefaults:\n  grace: true\n"))
	require.NoError(t, err)
	require.NotNil(t, p.Defaults().Lifecycle.Grace)
	assert.True(t, *p.Defaults().Lifecycle.Grace)
}

func TestUserLifecycleAndTemplates(t *testing.T) {
	y := `name: acme
base: nicat
defaults:
  grace: true
  add_grace: 120h
  exdate_mode: autorenew
  transfer_lock: 0s
  rgp: true
  delete_grace: 120h
poll_messages:
  purge: "Domain {name} purged on {date}."
  expiry: "Expired {name}"
`
	p, err := ParseUser("t", []byte(y))
	require.NoError(t, err)
	d := p.Defaults()
	require.NotNil(t, d.Lifecycle)
	assert.Equal(t, 120*time.Hour, *d.Lifecycle.AddGrace)
	assert.Equal(t, "autorenew", *d.Lifecycle.ExDateMode)
	assert.Equal(t, time.Duration(0), *d.Lifecycle.TransferLock)
	assert.Nil(t, d.Lifecycle.RenewGrace)
	assert.Len(t, d.PollTemplates, 2)
	d.PollTemplates["purge"] = "changed"
	assert.NotEqual(t, "changed", p.PollTemplates()["purge"])

	assert.Equal(t, "epp-mock acme: user-defined profile (file)", p.Label())
	in := p.Info()
	assert.Equal(t, "user-defined, not verified", in.Provenance)
	assert.Equal(t, []string{"expiry", "purge"}, in.PollTemplates)
	assert.Equal(t, "nicat", in.Base)
	assert.Equal(t, "file", in.Source)
	b, _ := json.Marshal(in)
	assert.Contains(t, string(b), `"source":"file"`)
	assert.Contains(t, string(b), `"base":"nicat"`)
	assert.Contains(t, string(b), `"poll_templates":["expiry","purge"]`)
}

func TestUserBuiltinUnchanged(t *testing.T) {
	p, err := Get("nicat")
	require.NoError(t, err)
	b, _ := json.Marshal(p.Info())
	assert.NotContains(t, string(b), "source")
	assert.NotContains(t, string(b), "poll_templates")
	assert.Nil(t, p.Defaults().Lifecycle)
	assert.Nil(t, p.Defaults().PollTemplates)
}

func TestUserLoadFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "p.yaml")
	require.NoError(t, os.WriteFile(path, []byte("name: acme\n"), 0o600))
	p, err := LoadFile(path)
	require.NoError(t, err)
	assert.Equal(t, "acme", p.Name())
	_, err = LoadFile(path + ".missing")
	assert.Error(t, err)
	require.NoError(t, os.WriteFile(path, []byte("name: acme\n#"+strings.Repeat("x", MaxUserProfileFile)), 0o600))
	_, err = LoadFile(path)
	assert.Error(t, err)
}

func TestUserDefaultsNone(t *testing.T) {
	y := `name: acme
defaults:
  add_grace: none
  renew_grace: NONE
  auto_renew_grace: none
  transfer_grace: none
  transfer_lock: none
  delete_grace: none
`
	p, err := ParseUser("t", []byte(y))
	require.NoError(t, err)
	l := p.Defaults().Lifecycle
	require.NotNil(t, l)
	for name, v := range map[string]*time.Duration{"add": l.AddGrace, "renew": l.RenewGrace, "autorenew": l.AutoRenewGrace,
		"transfer": l.TransferGrace, "lock": l.TransferLock, "delete": l.DeleteGrace} {
		require.NotNil(t, v, name)
		assert.Equal(t, store.DurationNone, *v, name)
	}
}

func TestUserDefaultsNoneStillRejectsZeroAndNegative(t *testing.T) {
	_, err := ParseUser("t", []byte("name: acme\ndefaults:\n  add_grace: 0\n"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "is out of range")
	_, err = ParseUser("t", []byte("name: acme\ndefaults:\n  add_grace: -5s\n"))
	require.Error(t, err)
	_, err = ParseUser("t", []byte("name: acme\ndefaults:\n  add_grace: abc\n"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), `defaults.add_grace "abc" is not a duration`)
	p, err := ParseUser("t", []byte("name: acme\ndefaults:\n  transfer_lock: 0\n"))
	require.NoError(t, err)
	assert.Equal(t, time.Duration(0), *p.Defaults().Lifecycle.TransferLock)
}

func TestUserPollFormatKey(t *testing.T) {
	_, err := ParseUser("t.yaml", []byte("name: acme\ndefaults:\n  poll_format: profile\n"))
	require.NoError(t, err)
	_, err = ParseUser("t.yaml", []byte("name: acme\ndefaults:\n  poll_format: nonsense\n"))
	require.ErrorContains(t, err, "defaults.poll_format")
}
