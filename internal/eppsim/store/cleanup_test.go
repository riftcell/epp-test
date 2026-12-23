//go:build unit

package store

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func cleanupFixture(t *testing.T, o Options) *Registry {
	t.Helper()
	r := newReg(t, o)
	mustRegistrant(t, r, "used")
	_, err := r.CreateDomain("reg-a", DomainCreate{Name: "example.com", Registrant: "used"})
	require.NoError(t, err)
	mustRegistrant(t, r, "free2")
	mustRegistrant(t, r, "free1")
	mustRegistrant(t, r, "held")
	r.contacts["held"].Statuses = []string{"clientDeleteProhibited"}
	return r
}

func TestCleanupDeletesOnlyEligible(t *testing.T) {
	r := cleanupFixture(t, Options{PollEvents: PollContactCleanup})
	got, err := r.CleanupContacts("")
	require.NoError(t, err)
	assert.Equal(t, map[string][]string{"reg-a": {"free1", "free2"}}, got)
	assert.Contains(t, r.contacts, "used")
	assert.Contains(t, r.contacts, "held")
	q := queued(r, "reg-a")
	require.Len(t, q, 2)
	assert.Equal(t, "Contact free1 was removed by registry cleanup.", q[0].Text)
	assert.Nil(t, q[0].Pan)
}

func TestCleanupSkipsServerProhibitedAndPendingTransfer(t *testing.T) {
	r := cleanupFixture(t, Options{ContactTransfer: true})
	r.contacts["free1"].Statuses = append(r.contacts["free1"].Statuses, "serverDeleteProhibited")
	_, err := r.ContactTransferRequest("reg-b", "free2", "pw-free2")
	require.NoError(t, err)
	got, err := r.CleanupContacts("")
	require.NoError(t, err)
	assert.Empty(t, got)
	assert.Contains(t, r.contacts, "free1")
	assert.Contains(t, r.contacts, "free2")
}

func TestCleanupTemplateAndDisabledClass(t *testing.T) {
	r := cleanupFixture(t, Options{PollEvents: PollContactCleanup, PollTemplates: map[string]string{"contact_cleanup": "gone {id} {date} {registrar}"}})
	_, err := r.CleanupContacts("")
	require.NoError(t, err)
	assert.Equal(t, "gone free1 2026-01-15 reg-a", queued(r, "reg-a")[0].Text)

	r = cleanupFixture(t, Options{})
	got, err := r.CleanupContacts("")
	require.NoError(t, err)
	assert.Len(t, got["reg-a"], 2)
	assert.Empty(t, queued(r, "reg-a"))
}

func TestCleanupRegistrarFilterAndFullQueue(t *testing.T) {
	r := cleanupFixture(t, Options{PollEvents: PollContactCleanup, MaxQueue: 1})
	got, err := r.CleanupContacts("reg-b")
	require.NoError(t, err)
	assert.Empty(t, got)
	got, err = r.CleanupContacts("reg-a")
	require.NoError(t, err)
	assert.Len(t, got["reg-a"], 2)
	assert.Len(t, queued(r, "reg-a"), 1)
	assert.NotContains(t, r.contacts, "free2")
}
