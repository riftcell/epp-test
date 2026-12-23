//go:build unit

package profile

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/eppsim/store"
)

func inxCaseEvent(domain string) store.PollEventData {
	return store.PollEventData{
		Class: "verification_hold", Domain: domain, ClID: "reg-a",
		Deactivate: time.Date(2026, 1, 11, 0, 0, 0, 0, time.UTC),
		Delete:     time.Date(2026, 2, 10, 0, 0, 0, 0, time.UTC),
	}
}

func TestInternetxCasePayload(t *testing.T) {
	p, _ := inxProfile(t)
	got, ok := p.CasePayload(inxCaseEvent("example.de"))
	require.True(t, ok)
	assert.False(t, got.ReplaceResData)
	want := `<domainrobot:caseVerificationNotify xmlns:domainrobot="urn:org:domainrobot:ns:ext-1.0"><domainrobot:domain><domainrobot:name>example.de</domainrobot:name><domainrobot:deletionDate>2026-02-10T00:00:00Z</domainrobot:deletionDate><domainrobot:deactivationDate>2026-01-11T00:00:00Z</domainrobot:deactivationDate></domainrobot:domain><domainrobot:providerName>EPP Mock</domainrobot:providerName></domainrobot:caseVerificationNotify>`
	assert.Equal(t, want, got.Ext)

	validateXSD(t, domainrobotX, []byte(got.Ext))

	// deactivationDate first breaks the schema sequence: the check bites.
	bad := strings.Replace(want, `<domainrobot:deletionDate>2026-02-10T00:00:00Z</domainrobot:deletionDate><domainrobot:deactivationDate>2026-01-11T00:00:00Z</domainrobot:deactivationDate>`,
		`<domainrobot:deactivationDate>2026-01-11T00:00:00Z</domainrobot:deactivationDate><domainrobot:deletionDate>2026-02-10T00:00:00Z</domainrobot:deletionDate>`, 1)
	require.NotEqual(t, want, bad)
	assertXSDInvalid(t, domainrobotX, []byte(bad))
}

func TestInternetxCasePayloadEscapes(t *testing.T) {
	p, _ := inxProfile(t)
	got, ok := p.CasePayload(inxCaseEvent("a&b<c>.de"))
	require.True(t, ok)
	assert.Contains(t, got.Ext, `<domainrobot:name>a&amp;b&lt;c&gt;.de</domainrobot:name>`)
}

func TestCasePayloadClassesAndProfiles(t *testing.T) {
	p, _ := inxProfile(t)
	for _, c := range []string{"verification_open", "verification_hold", "verification_close", "verification_delete"} {
		ev := inxCaseEvent("example.de")
		ev.Class = c
		_, ok := p.CasePayload(ev)
		assert.True(t, ok, c)
	}
	ev := inxCaseEvent("example.de")
	ev.Class = "domain_transfer"
	_, ok := p.CasePayload(ev)
	assert.False(t, ok)
	for _, name := range []string{"generic", "nicat", "eurid"} {
		o, err := Get(name)
		require.NoError(t, err)
		_, ok := o.CasePayload(inxCaseEvent("example.de"))
		assert.False(t, ok, name)
	}
}
