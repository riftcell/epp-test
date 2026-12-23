//go:build unit

package store

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func drain(r *Registry, clID string) []Message {
	var out []Message
	for {
		m, _, ok := r.PollReq(clID)
		if !ok {
			return out
		}
		out = append(out, m)
		if _, err := r.PollAck(clID, m.MsgID()); err != nil {
			return out
		}
	}
}

func TestCaseMessagesQueueAlways(t *testing.T) {
	r := caseReg(t, Options{PollEvents: 0})
	t0 := r.clock.Now()
	c, err := r.OpenCase("example.com", dur(10*day), dur(5*day))
	require.NoError(t, err)
	ms := drain(r, "reg-a")
	require.Len(t, ms, 1)
	assert.Equal(t, t0, ms[0].QDate)
	assert.Contains(t, ms[0].Text, "example.com")

	settle(r, 20*day)
	ms = drain(r, "reg-a")
	require.Len(t, ms, 2)
	assert.True(t, ms[0].QDate.Equal(c.Deactivate))
	assert.True(t, ms[1].QDate.Equal(c.Delete))
	assert.Contains(t, ms[0].Text, "serverHold")
	assert.Contains(t, ms[1].Text, "deleted")
}

func TestCaseCloseMessage(t *testing.T) {
	r := caseReg(t, Options{})
	_, err := r.OpenCase("example.com", dur(day), dur(day))
	require.NoError(t, err)
	drain(r, "reg-a")
	require.NoError(t, r.ReportCase("example.com"))
	ms := drain(r, "reg-a")
	require.Len(t, ms, 1)
	assert.Contains(t, ms[0].Text, "closed")
}

func TestCaseMessageTemplate(t *testing.T) {
	r := caseReg(t, Options{PollTemplates: map[string]string{
		"verification_hold": "H {domain} {registrar} {deactivation} {deletion}",
	}})
	c, err := r.OpenCase("example.com", dur(day), dur(day))
	require.NoError(t, err)
	drain(r, "reg-a")
	settle(r, day)
	ms := drain(r, "reg-a")
	require.Len(t, ms, 1)
	assert.Equal(t, "H example.com reg-a "+c.Deactivate.UTC().Format(time.RFC3339)+" "+c.Delete.UTC().Format(time.RFC3339), ms[0].Text)
	require.NoError(t, ValidatePollTemplates(map[string]string{"verification_open": "{domain} {opened}"}))
}

func TestCaseMessageToNewSponsor(t *testing.T) {
	r := caseReg(t, Options{})
	_, err := r.OpenCase("example.com", dur(10*day), dur(5*day))
	require.NoError(t, err)
	drain(r, "reg-a")
	_, err = xreq(r, "reg-b", "pw-ex", "", "")
	require.NoError(t, err)
	_, err = r.TransferApprove("reg-a", "example.com")
	require.NoError(t, err)
	drain(r, "reg-a")
	drain(r, "reg-b")
	settle(r, 10*day)
	assert.Empty(t, drain(r, "reg-a"))
	ms := drain(r, "reg-b")
	require.Len(t, ms, 1)
	assert.Contains(t, ms[0].Text, "serverHold")
}

func TestCaseClosedByRegistrantSuccess(t *testing.T) {
	r := caseReg(t, Options{})
	mustRegistrant(t, r, "admin1")
	_, err := r.CreateDomain("reg-a", DomainCreate{Name: "other.com", Registrant: "regc1", AuthInfo: "pw",
		Contacts: []DomainContact{{Type: "admin", ID: "admin1"}}})
	require.NoError(t, err)
	_, err = r.OpenCase("other.com", dur(day), dur(day))
	require.NoError(t, err)
	_, err = r.OpenCase("example.com", dur(day), dur(day))
	require.NoError(t, err)
	settle(r, day)
	drain(r, "reg-a")
	ok := &VerificationReport{Result: "success", VerificationDate: r.clock.Now()}
	bad := &VerificationReport{Result: "failure", VerificationDate: r.clock.Now()}

	_, err = r.UpdateContact("reg-a", ContactUpdate{ID: "admin1", Verification: ok})
	require.NoError(t, err)
	assert.NotNil(t, r.domains["other.com"].Case)
	_, err = r.UpdateContact("reg-a", ContactUpdate{ID: "regc1", Verification: bad})
	require.NoError(t, err)
	assert.NotNil(t, r.domains["example.com"].Case)

	_, err = r.UpdateContact("reg-a", ContactUpdate{ID: "regc1", Verification: ok})
	require.NoError(t, err)
	for _, n := range []string{"example.com", "other.com"} {
		assert.Nil(t, r.domains[n].Case, n)
		assert.NotContains(t, r.domains[n].Statuses, "serverHold", n)
	}
	assert.Len(t, drain(r, "reg-a"), 2)
	require.NoError(t, r.CheckInvariants())
}

func TestCasePayloadHook(t *testing.T) {
	r := caseReg(t, Options{CasePayload: func(d PollEventData) (PollPayload, bool) {
		return PollPayload{Ext: "<x>" + d.Class + "</x>"}, true
	}})
	_, err := r.OpenCase("example.com", dur(day), dur(day))
	require.NoError(t, err)
	ms := drain(r, "reg-a")
	require.Len(t, ms, 1)
	assert.Equal(t, "<x>verification_open</x>", ms[0].Ext)

	r2 := caseReg(t, Options{})
	_, err = r2.OpenCase("example.com", dur(day), dur(day))
	require.NoError(t, err)
	assert.Empty(t, drain(r2, "reg-a")[0].Ext)
}
