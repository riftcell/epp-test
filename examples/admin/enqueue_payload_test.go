//go:build unit

package admin_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/mock/admin"
	eppmock "github.com/riftcell/epp-test/pkg/mock/epp"
)

// enqueuePayloadSample is the snippet shown in the payload-enqueue doc section.
const enqueuePayloadSample = `c := admin.New(sim.AdminURL(), "")
_, err := c.EnqueueMessage(ctx, admin.MessageSpec{
	Registrar: "reg-a",
	Msg:       "registry notice",
	Ext:       ` + "`" + `<x:note xmlns:x="urn:example:note">hello</x:note>` + "`" + `,
	ResData:   ` + "`" + `<n:data xmlns:n="urn:example:data"><n:v>1</n:v></n:data>` + "`" + `,
})`

// TestEnqueuePayload queues a message with extension and resData payloads, polls it and acks it (EVT-09).
func TestEnqueuePayload(t *testing.T) {
	require.Contains(t, enqueuePayloadSample, "EnqueueMessage")
	ctx := context.Background()
	sim := startSim(t, eppmock.WithSeedYAML([]byte(baseSeed)), eppmock.WithAdmin(""))
	c := admin.New(sim.AdminURL(), "")
	conn, resp := loginAs(t, sim, "reg-a", "secret")
	require.Contains(t, resp, `code="1000"`)

	t.Run("payloadDelivered", func(t *testing.T) {
		_, err := c.EnqueueMessage(ctx, admin.MessageSpec{
			Registrar: "reg-a",
			Msg:       "registry notice",
			Ext:       `<x:note xmlns:x="urn:example:note">hello</x:note>`,
			ResData:   `<n:data xmlns:n="urn:example:data"><n:v>1</n:v></n:data>`,
		})
		require.NoError(t, err)

		r := send(t, conn, pollReqXML())
		assert.Contains(t, r, `code="1301"`)
		assert.Contains(t, r, `<x:note xmlns:x="urn:example:note">hello</x:note>`)
		assert.Contains(t, r, `<n:data xmlns:n="urn:example:data"><n:v>1</n:v></n:data>`)

		ack := send(t, conn, pollAckXML("1"))
		assert.Contains(t, ack, `code="1000"`)
		assert.Contains(t, send(t, conn, pollReqXML()), `code="1300"`)
	})

	t.Run("unboundPrefixRefused", func(t *testing.T) {
		_, err := c.EnqueueMessage(ctx, admin.MessageSpec{Registrar: "reg-a", Msg: "bad", Ext: `<a:b/>`})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "invalid message XML")
		assert.Contains(t, send(t, conn, pollReqXML()), `code="1300"`)
	})
}
