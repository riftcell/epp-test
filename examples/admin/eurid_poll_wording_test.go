//go:build unit

package admin_test

import (
	"context"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/mock/admin"
	eppmock "github.com/riftcell/epp-test/pkg/mock/epp"
)

// This file is the sample test for the EURid poll message wording: it polls the five registry event
// messages the way a client sees them and checks the default eurid wording.

// euridPollWordingSample is the default eurid wording shown in the profile doc. {name} and {id} are the
// object, {date} is the virtual clock date. The test below builds its expected messages from this text.
const euridPollWordingSample = "- `registry_lock`: `Domain {name} was placed under registry lock on {date}.`\n" +
	"- `registry_unlock`: `The registry lock on domain {name} was lifted on {date}.`\n" +
	"- `suspend`: `Domain {name} was suspended on {date}.`\n" +
	"- `reinstate`: `Domain {name} was reinstated on {date}.`\n" +
	"- `contact_cleanup`: `Contact {id} was removed by the registry cleanup on {date}.`"

var euridWordingLineRe = regexp.MustCompile("^- `(\\w+)`: `(.*)`$")

// euridWording parses euridPollWordingSample into class -> template.
func euridWording(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, line := range strings.Split(euridPollWordingSample, "\n") {
		m := euridWordingLineRe.FindStringSubmatch(line)
		require.NotNil(t, m, line)
		out[m[1]] = m[2]
	}
	require.Len(t, out, 5)
	return out
}

const euridWordingSeed = baseSeed + `
  - id: orphan1
    clID: reg-a
    authInfo: s3cretAuth
    postalInfo:
      - type: int
        name: Max
        addr:
          city: Berlin
          cc: DE
    email: max@example.com
`

func TestEuridPollWording(t *testing.T) {
	ctx := context.Background()
	wording := euridWording(t)
	sim := startSim(t, eppmock.WithProfile("eurid"), eppmock.WithSeedYAML([]byte(euridWordingSeed)), eppmock.WithAdmin(""),
		eppmock.WithPollEvents("registry_lock", "registry_unlock", "suspend", "reinstate", "contact_cleanup"))
	c := admin.New(sim.AdminURL(), "")
	conn, resp := loginAs(t, sim, "reg-a", "secret")
	require.Contains(t, resp, `code="1000"`)
	require.Contains(t, send(t, conn, createXML("worded.example", "pw1")), `code="1000"`)

	date := sim.Now().UTC().Format("2006-01-02")
	expect := func(class, name, id string) string {
		return strings.NewReplacer("{name}", name, "{id}", id, "{date}", date).Replace(wording[class])
	}
	pollOne := func(t *testing.T, want string) {
		t.Helper()
		r := send(t, conn, pollReqXML())
		require.Contains(t, r, `code="1301"`)
		assert.Contains(t, r, want)
		assert.Contains(t, send(t, conn, pollAckXML(msgID(t, r))), `code="1000"`)
	}

	require.NoError(t, c.LockDomain(ctx, "reg-a", "worded.example"))
	pollOne(t, expect("registry_lock", "worded.example", ""))
	require.NoError(t, c.UnlockDomain(ctx, "reg-a", "worded.example"))
	pollOne(t, expect("registry_unlock", "worded.example", ""))
	require.NoError(t, c.SuspendDomain(ctx, "reg-a", "worded.example"))
	pollOne(t, expect("suspend", "worded.example", ""))
	require.NoError(t, c.ReinstateDomain(ctx, "reg-a", "worded.example"))
	pollOne(t, expect("reinstate", "worded.example", ""))

	_, err := c.CleanupContacts(ctx, "reg-a")
	require.NoError(t, err)
	pollOne(t, expect("contact_cleanup", "", "orphan1"))
}

// TestEuridPollWordingNeedsEvents shows the wording only applies when the class is enabled.
func TestEuridPollWordingNeedsEvents(t *testing.T) {
	sim := startSim(t, eppmock.WithProfile("eurid"), eppmock.WithSeedYAML([]byte(baseSeed)), eppmock.WithAdmin(""))
	c := admin.New(sim.AdminURL(), "")
	conn, resp := loginAs(t, sim, "reg-a", "secret")
	require.Contains(t, resp, `code="1000"`)
	require.Contains(t, send(t, conn, createXML("quiet.example", "pw1")), `code="1000"`)
	require.NoError(t, c.LockDomain(context.Background(), "reg-a", "quiet.example"))
	assert.Contains(t, send(t, conn, pollReqXML()), `code="1300"`)
}
