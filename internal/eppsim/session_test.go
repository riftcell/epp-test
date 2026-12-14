//go:build unit

package eppsim

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/riftcell/epp-test/internal/eppsim/command"
)

func TestSessionLifecycle(t *testing.T) {
	s := newSession()
	assert.False(t, s.loggedIn())
	assert.False(t, s.hasObjURI(command.NSDomain))

	s.login(&command.Login{ClID: "reg-a", ObjURIs: []string{command.NSDomain}, ExtURIs: []string{"urn:x:ext-1.0"}})
	assert.True(t, s.loggedIn())
	assert.Equal(t, "reg-a", s.clID)
	assert.True(t, s.hasObjURI(command.NSDomain))
	assert.False(t, s.hasObjURI(command.NSHost))
	assert.True(t, s.hasExtURI("urn:x:ext-1.0"))
	assert.False(t, s.hasExtURI("urn:x:other"))
}

func TestIsOffered(t *testing.T) {
	for _, u := range offeredObjURIs {
		assert.True(t, isOffered(u))
	}
	assert.False(t, isOffered("urn:example:nope"))
}

func TestOfferedMatchesGreeting(t *testing.T) {
	g := string(greeting())
	for _, u := range offeredObjURIs {
		assert.Contains(t, g, "<objURI>"+u+"</objURI>")
	}
	assert.Contains(t, g, "<version>"+offeredVersion+"</version>")
	assert.Contains(t, g, "<lang>"+offeredLang+"</lang>")
}

func TestOfferedExtMatchesStatefulGreeting(t *testing.T) {
	s := New(Config{Mode: ModeStateful})
	g := string(s.statefulGreeting())
	for _, u := range s.offeredExtURIs() {
		assert.Contains(t, g, "<extURI>"+u+"</extURI>")
	}
	assert.NotContains(t, string(greeting()), "svcExtension")
}
