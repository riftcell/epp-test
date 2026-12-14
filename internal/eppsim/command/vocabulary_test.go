//go:build unit

package command

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCommandNames(t *testing.T) {
	want := []string{
		"domain:check", "domain:info", "domain:create", "domain:update", "domain:delete", "domain:renew", "domain:transfer",
		"contact:check", "contact:info", "contact:create", "contact:update", "contact:delete", "contact:renew", "contact:transfer",
		"host:check", "host:info", "host:create", "host:update", "host:delete", "host:renew", "host:transfer",
		"poll",
	}
	got := CommandNames()
	require.Len(t, got, 22)
	assert.Equal(t, want, got)

	got[0] = "mutated"
	assert.Equal(t, "domain:check", CommandNames()[0])
}

func TestVocabularyIsCommandName(t *testing.T) {
	tests := []struct {
		name string
		want bool
	}{
		{"domain:check", true},
		{"poll", true},
		{"host:transfer", true},
		{"login", false},
		{"hello", false},
		{"d:check", false},
		{"", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, IsCommandName(tc.name))
		})
	}
}

func TestObjectFromURI(t *testing.T) {
	assert.Equal(t, "domain", ObjectFromURI("urn:ietf:params:xml:ns:domain-1.0"))
	assert.Equal(t, "contact", ObjectFromURI("urn:ietf:params:xml:ns:contact-1.0"))
	assert.Equal(t, "host", ObjectFromURI("urn:ietf:params:xml:ns:host-1.0"))
	assert.Equal(t, "", ObjectFromURI("domain"))
	assert.Equal(t, "", ObjectFromURI(""))
}

func TestTargetLocal(t *testing.T) {
	assert.Equal(t, "name", TargetLocal("domain"))
	assert.Equal(t, "name", TargetLocal("host"))
	assert.Equal(t, "id", TargetLocal("contact"))
	assert.Equal(t, "", TargetLocal("x"))
}
