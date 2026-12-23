//go:build unit

package admin_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	eppmock "github.com/riftcell/epp-test/pkg/mock/epp"
)

// This file is the sample test for the poll format doc section. Each test runs against the in-process
// simulator on the virtual clock; the poll format only changes how a queued message looks.

// pollFormatEuridSample is the Go snippet shown in the poll formats doc section.
const pollFormatEuridSample = `sim := eppmock.NewSimServer(t,
	eppmock.WithProfile("eurid"),
	eppmock.WithPollFormat("profile"),
	eppmock.WithPollEvents("suspend"))
// after SuspendDomain, poll req carries poll-1.2:pollData with code 2110`

// foa3NotifySample is the extension element shown in the foa3Notify doc section.
const foa3NotifySample = `<domainrobot:foa3Notify xmlns:domainrobot="urn:org:domainrobot:ns:ext-1.0"><domainrobot:domain>example.com</domainrobot:domain><domainrobot:providerName>EPP Mock</domainrobot:providerName><domainrobot:transferStart>2026-01-01T00:00:00Z</domainrobot:transferStart><domainrobot:gainingRegistrar>reg-b</domainrobot:gainingRegistrar></domainrobot:foa3Notify>`

func TestPollFormat_NicatCaseMessage(t *testing.T) {
	for format, want := range map[string]bool{"profile": true, "generic": false, "": false} {
		t.Run("format="+format, func(t *testing.T) {
			opts := []eppmock.SimOption{eppmock.WithProfile("nicat")}
			if format != "" {
				opts = append(opts, eppmock.WithPollFormat(format))
			}
			sim, _ := caseSim(t, opts...)
			_, err := sim.OpenVerificationCase("reg-a", "example.com", eppmock.VerificationDeadline{}, eppmock.VerificationDeadline{})
			require.NoError(t, err)

			got := send(t, pollConn(t, sim), pollReqXML())
			require.Contains(t, got, `code="1301"`)
			assert.Equal(t, want, contains(got, "at-ext-message-1.0"), got)
		})
	}
}

func TestPollFormat_EuridSuspendPollData(t *testing.T) {
	require.Contains(t, pollFormatEuridSample, "WithPollFormat")
	sim, _ := caseSim(t, eppmock.WithProfile("eurid"), eppmock.WithPollFormat("profile"), eppmock.WithPollEvents("suspend"))
	require.NoError(t, sim.SuspendDomain("reg-a", "example.com"))

	got := send(t, pollConn(t, sim), pollReqXML())
	assert.Contains(t, got, "poll-1.2:pollData")
	assert.Contains(t, got, "<poll-1.2:code>2110</poll-1.2:code>")
}

func TestPollFormat_InternetxTransferFoa3Notify(t *testing.T) {
	for format, want := range map[string]bool{"profile": true, "generic": false} {
		t.Run("format="+format, func(t *testing.T) {
			sim, _ := caseSim(t, eppmock.WithProfile("internetx"), eppmock.WithPollFormat(format))
			b, resp := loginAs(t, sim, "reg-b", "pw")
			require.Contains(t, resp, `code="1000"`)
			require.Contains(t, send(t, b, transferRequestXML("example.com", "pw-ex")), `code="1001"`)

			got := send(t, pollConn(t, sim), pollReqXML())
			require.Contains(t, got, `code="1301"`)
			assert.Equal(t, want, contains(got, "foa3Notify"), got)
			assert.Equal(t, want, contains(got, foa3NotifySample), got)
		})
	}
}

func TestPollFormat_GenericDefaultHasNoProfilePayload(t *testing.T) {
	sim, _ := caseSim(t, eppmock.WithPollEvents("suspend"))
	require.NoError(t, sim.SuspendDomain("reg-a", "example.com"))
	got := send(t, pollConn(t, sim), pollReqXML())
	require.Contains(t, got, `code="1301"`)
	for _, absent := range []string{"poll-1.2:pollData", "at-ext-message-1.0", "foa3Notify", "caseVerificationNotify"} {
		assert.NotContains(t, got, absent)
	}
}

func contains(s, sub string) bool { return strings.Contains(s, sub) }
