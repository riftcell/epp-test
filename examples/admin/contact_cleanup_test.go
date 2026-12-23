//go:build unit

package admin_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/mock/admin"
	eppmock "github.com/riftcell/epp-test/pkg/mock/epp"
)

// This file is the sample test for the contact cleanup doc section: manual cleanup through the admin API,
// the contacts it must leave alone, a per-registrar pass, and the interval trigger driven by the virtual clock.

const contactNS = "urn:ietf:params:xml:ns:contact-1.0"

func infoContactXML(id string) string {
	return eppOpen + `<info><contact:info xmlns:contact="` + contactNS + `"><contact:id>` + id +
		`</contact:id></contact:info></info>` + eppClose("CI-1")
}

// contactSeed renders a contact entry for the seed YAML.
func contactSeed(id, clID string, statuses ...string) string {
	s := fmt.Sprintf("  - id: %s\n    clID: %s\n    authInfo: s3cretAuth\n    postalInfo:\n      - type: int\n        name: Max\n        addr:\n          city: Berlin\n          cc: DE\n    email: max@example.com\n", id, clID)
	if len(statuses) > 0 {
		s += "    statuses: [" + strings.Join(statuses, ", ") + "]\n"
	}
	return s
}

func TestContactCleanup(t *testing.T) {
	t.Run("manual", func(t *testing.T) {
		seed := "contacts:\n" + contactSeed("CC1", "reg-a") + contactSeed("CC2", "reg-a") +
			contactSeed("CC3", "reg-a", "clientDeleteProhibited") + contactSeed("DD1", "reg-b") +
			"domains:\n  - name: used.example\n    clID: reg-a\n    registrant: CC2\n    authInfo: s3cretAuth\n"
		sim := startSim(t, eppmock.WithSeedYAML([]byte(seed)), eppmock.WithAdmin(""),
			eppmock.WithPollEvents("contact_cleanup"))
		c := admin.New(sim.AdminURL(), "")
		conn, resp := loginAs(t, sim, "reg-a", "secret")
		require.Contains(t, resp, `code="1000"`)

		got, err := c.CleanupContacts(t.Context(), "reg-a")
		require.NoError(t, err)
		assert.Equal(t, map[string][]string{"reg-a": {"CC1"}}, got)

		// the referenced and the delete-prohibited contacts survive
		assert.Contains(t, send(t, conn, infoContactXML("CC2")), `code="1000"`)
		assert.Contains(t, send(t, conn, infoContactXML("CC3")), `code="1000"`)
		assert.Contains(t, send(t, conn, infoContactXML("CC1")), `code="2303"`)

		// exactly one contact_cleanup message, naming CC1
		r := send(t, conn, pollReqXML())
		require.Contains(t, r, `code="1301"`)
		assert.Contains(t, r, "CC1")
		assert.Contains(t, send(t, conn, pollAckXML(msgID(t, r))), `code="1000"`)
		assert.Contains(t, send(t, conn, pollReqXML()), `code="1300"`)

		// nothing left to delete: an empty map, not null
		got, err = c.CleanupContacts(t.Context(), "reg-a")
		require.NoError(t, err)
		assert.NotNil(t, got)
		assert.Empty(t, got)

		// the registrar filter keeps reg-b's contact until reg-b is cleaned
		connB, resp := loginAs(t, sim, "reg-b", "secret")
		require.Contains(t, resp, `code="1000"`)
		assert.Contains(t, send(t, connB, infoContactXML("DD1")), `code="1000"`)
		got, err = c.CleanupContacts(t.Context(), "reg-b")
		require.NoError(t, err)
		assert.Equal(t, map[string][]string{"reg-b": {"DD1"}}, got)
		assert.Contains(t, send(t, connB, infoContactXML("DD1")), `code="2303"`)
	})

	t.Run("interval", func(t *testing.T) {
		seed := "contacts:\n" + contactSeed("CC4", "reg-a")
		sim := startSim(t, eppmock.WithSeedYAML([]byte(seed)), eppmock.WithAdmin(""),
			eppmock.WithPollEvents("contact_cleanup"), eppmock.WithContactCleanupInterval(24*time.Hour))
		c := admin.New(sim.AdminURL(), "")
		conn, resp := loginAs(t, sim, "reg-a", "secret")
		require.Contains(t, resp, `code="1000"`)

		assert.Contains(t, send(t, conn, infoContactXML("CC4")), `code="1000"`)
		_, err := c.Advance(t.Context(), "25h")
		require.NoError(t, err)

		r := send(t, conn, pollReqXML())
		require.Contains(t, r, `code="1301"`)
		assert.Contains(t, r, "CC4")
		assert.Contains(t, send(t, conn, infoContactXML("CC4")), `code="2303"`)
	})
}
