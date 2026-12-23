//go:build unit

package profile

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/eppsim/store"
)

func getProfile(t *testing.T, name string) *Profile {
	t.Helper()
	p, err := Get(name)
	require.NoError(t, err)
	return p
}

func TestNicatPollFormat(t *testing.T) {
	p := getProfile(t, "nicat")
	ev := store.PollEventData{Class: "verification_open", Domain: "example.at", Text: "Case <opened>",
		Deactivate: time.Date(2026, 1, 11, 0, 0, 0, 0, time.UTC)}
	got, ok := p.PollFormatter()(ev)
	require.True(t, ok)
	assert.True(t, got.ReplaceResData)
	assert.Equal(t, `<message xmlns="http://www.nic.at/xsd/at-ext-message-1.0" type="domain-verification-required"><desc>Case &lt;opened&gt;</desc><data><entry name="domain">example.at</entry><entry name="actiondate">2026-01-11T00:00:00Z</entry></data></message>`, got.ResData)

	ev.Class = "verification_delete"
	got, ok = p.PollFormatter()(ev)
	require.True(t, ok)
	assert.Equal(t, `<message xmlns="http://www.nic.at/xsd/at-ext-message-1.0" type="domain-deleted"><desc>Case &lt;opened&gt;</desc><data><entry name="domain">example.at</entry></data></message>`, got.ResData)

	for _, c := range []string{"verification_hold", "verification_close", "purge", "expiry", "autorenew", "domain_transfer"} {
		_, ok := p.PollFormatter()(store.PollEventData{Class: c, Domain: "example.at"})
		assert.False(t, ok, c)
	}
}

func TestEuridPollFormat(t *testing.T) {
	p := getProfile(t, "eurid")
	got, ok := p.PollFormatter()(store.PollEventData{Class: "suspend", Domain: "d.eu", Text: "x & y"})
	require.True(t, ok)
	assert.True(t, got.ReplaceResData)
	assert.Equal(t, `<poll-1.2:pollData xmlns:poll-1.2="http://www.eurid.eu/xml/epp/poll-1.2"><poll-1.2:context>LEGAL</poll-1.2:context><poll-1.2:objectType>DOMAIN</poll-1.2:objectType><poll-1.2:object>d.eu</poll-1.2:object><poll-1.2:objectUnicode>d.eu</poll-1.2:objectUnicode><poll-1.2:action>SUSPENDED</poll-1.2:action><poll-1.2:code>2110</poll-1.2:code><poll-1.2:detail>x &amp; y</poll-1.2:detail></poll-1.2:pollData>`, got.ResData)
	_, ok = p.PollFormatter()(store.PollEventData{Class: "reinstate", Domain: "d.eu"})
	assert.False(t, ok)
}

func TestInternetxPollFormatJob(t *testing.T) {
	p := getProfile(t, "internetx")
	at := time.Unix(1767225600, 0).UTC()
	got, ok := p.PollFormatter()(store.PollEventData{Class: "purge", Domain: "a&b.de", At: at})
	require.True(t, ok)
	assert.False(t, got.ReplaceResData)
	assert.Empty(t, got.ResData)
	assert.Equal(t, `<domainrobot:job xmlns:domainrobot="urn:org:domainrobot:ns:ext-1.0"><domainrobot:svTRID>EVT-purge-a&amp;b.de-1767225600</domainrobot:svTRID></domainrobot:job>`, got.Ext)

	// A closed transfer gets the job form, not foa3Notify.
	got, ok = p.PollFormatter()(store.PollEventData{Class: "domain_transfer", Domain: "example.de", At: at,
		Transfer: &store.TransferView{Name: "example.de", Status: store.TrServerApproved}})
	require.True(t, ok)
	assert.Contains(t, got.Ext, "<domainrobot:job ")
	assert.NotContains(t, got.Ext, "foa3Notify")
}

func TestInternetxPollFormatFoa3(t *testing.T) {
	p := getProfile(t, "internetx")
	got, ok := p.PollFormatter()(store.PollEventData{Class: "domain_transfer", Domain: "example.de",
		Transfer: &store.TransferView{Name: "example.de", Status: store.TrPending, ReID: "reg-b", ReDate: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}})
	require.True(t, ok)
	assert.False(t, got.ReplaceResData)
	assert.Equal(t, `<domainrobot:foa3Notify xmlns:domainrobot="urn:org:domainrobot:ns:ext-1.0"><domainrobot:domain>example.de</domainrobot:domain><domainrobot:providerName>EPP Mock</domainrobot:providerName><domainrobot:transferStart>2026-01-01T00:00:00Z</domainrobot:transferStart><domainrobot:gainingRegistrar>reg-b</domainrobot:gainingRegistrar></domainrobot:foa3Notify>`, got.Ext)
	validateXSD(t, domainrobotX, []byte(got.Ext))
	assertXSDInvalid(t, domainrobotX, []byte(`<domainrobot:foa3Notify xmlns:domainrobot="urn:org:domainrobot:ns:ext-1.0"><domainrobot:gainingRegistrar>reg-b</domainrobot:gainingRegistrar><domainrobot:domain>example.de</domainrobot:domain></domainrobot:foa3Notify>`))
}

func TestInternetxPollFormatJobXSD(t *testing.T) {
	p := getProfile(t, "internetx")
	got, ok := p.PollFormatter()(store.PollEventData{Class: "restore", Domain: "example.de", At: time.Unix(1767225600, 0)})
	require.True(t, ok)
	validateXSD(t, domainrobotX, []byte(got.Ext))
	assertXSDInvalid(t, domainrobotX, []byte(`<domainrobot:job xmlns:domainrobot="urn:org:domainrobot:ns:ext-1.0"><domainrobot:jobID>1</domainrobot:jobID></domainrobot:job>`))
}

func TestInternetxPollFormatLeavesVerification(t *testing.T) {
	p := getProfile(t, "internetx")
	ev := store.PollEventData{Class: "verification_hold", Domain: "example.de"}
	_, ok := p.PollFormatter()(ev)
	assert.False(t, ok, "case payload already applies")
	got, ok := p.CasePayload(ev)
	require.True(t, ok)
	assert.Equal(t, 1, countOf(got.Ext, "caseVerificationNotify xmlns"))
}

func countOf(s, sub string) int {
	n := 0
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			n++
		}
	}
	return n
}

func TestGenericHasNoPollFormatter(t *testing.T) {
	assert.Nil(t, getProfile(t, "generic").PollFormatter())
}

// TestPollFormatClassCoverage keeps the declared lists honest: every template class is either rendered by the
// formatter or declared unmapped, and no unmapped class is rendered.
func TestPollFormatClassCoverage(t *testing.T) {
	for _, name := range []string{"nicat", "eurid", "internetx"} {
		p := getProfile(t, name)
		pf := p.data.PollFormat
		require.NotNil(t, pf, name)
		for c := range store.PollTemplateClasses {
			ev := store.PollEventData{Class: c, Domain: "example.tld", At: time.Unix(1767225600, 0),
				Transfer: &store.TransferView{Name: "example.tld", Status: store.TrPending, ReID: "reg-b"}}
			_, ok := p.PollFormatter()(ev)
			switch {
			case contains(pf.Mapped, c):
				// internetx verification classes are never mapped; mapped classes always render.
				assert.True(t, ok, "%s: %s is declared mapped but not rendered", name, c)
			case contains(pf.Unmapped, c):
				assert.False(t, ok, "%s: %s is declared unmapped but rendered", name, c)
			default:
				t.Errorf("%s: class %s is in neither list", name, c)
			}
		}
	}
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

func TestLifecycleSetPollFormat(t *testing.T) {
	for _, name := range []string{"nicat", "eurid", "internetx"} {
		s := getProfile(t, name).LifecycleSet()
		require.NotNil(t, s, name)
		require.NotNil(t, s.Values.PollFormat, name)
		assert.Equal(t, "profile", *s.Values.PollFormat)
		assert.NotEmpty(t, s.Cites["poll-format"], name)
	}
	assert.Nil(t, getProfile(t, "generic").LifecycleSet())
}
