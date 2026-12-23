//go:build unit

package store

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParsePollEventsRegistryClasses(t *testing.T) {
	got, err := ParsePollEvents("registry_lock,suspend")
	require.NoError(t, err)
	assert.Equal(t, PollRegistryLock|PollSuspend, got)

	all, err := ParsePollEvents("all")
	require.NoError(t, err)
	assert.Equal(t, PollAll, all)
	for _, c := range []PollEvents{PollRegistryLock, PollRegistryUnlock, PollSuspend, PollReinstate, PollContactCleanup} {
		assert.True(t, all.Has(c))
	}

	_, err = ParsePollEvents("bogus")
	require.Error(t, err)
	for _, n := range []string{"registry_lock", "registry_unlock", "suspend", "reinstate", "contact_cleanup"} {
		assert.Contains(t, err.Error(), n)
	}
}

func TestValidatePollTemplatesRegistryClasses(t *testing.T) {
	require.NoError(t, ValidatePollTemplates(map[string]string{
		"registry_lock":   "{name} {date} {registrar} {status}",
		"registry_unlock": "{name} {date} {registrar} {status}",
		"suspend":         "{name} {date} {registrar}",
		"reinstate":       "{name} {date} {registrar}",
		"contact_cleanup": "{id} {date} {registrar}",
		"pending_action":  "{name} {date} {registrar} {action} {result}",
	}))
	assert.Error(t, ValidatePollTemplates(map[string]string{"suspend": "{bogus}"}))
	assert.Error(t, ValidatePollTemplates(map[string]string{"contact_cleanup": "{name}"}))
}

func TestHasPollTemplateRegistryLock(t *testing.T) {
	r := &Registry{pollTemplates: map[string]string{"registry_lock": "x"}}
	assert.True(t, r.hasPollTemplate("registry_lock"))
	assert.False(t, r.hasPollTemplate("suspend"))
}
