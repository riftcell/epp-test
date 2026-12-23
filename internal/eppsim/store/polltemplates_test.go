//go:build unit

package store

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPollTemplateValidate(t *testing.T) {
	require.NoError(t, ValidatePollTemplates(map[string]string{"purge": "Domain {name} purged on {date}."}))
	require.NoError(t, ValidatePollTemplates(nil))

	err := ValidatePollTemplates(map[string]string{"bogus": "x"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), `unknown poll template class "bogus"`)
	assert.Contains(t, err.Error(), "autorenew, contact_cleanup, contact_transfer, domain_transfer, expiry, pending_action, purge, quarantine_purge, registry_lock, registry_unlock, reinstate, restore, status, suspend")

	err = ValidatePollTemplates(map[string]string{"purge": "{nope}"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), `unknown placeholder {nope} in poll template "purge"`)

	assert.Error(t, ValidatePollTemplates(map[string]string{"purge": "{exdate}"}))
	assert.NoError(t, ValidatePollTemplates(map[string]string{"expiry": "{exdate}"}))

	for _, bad := range []string{"a { b", "a } b", "{{name}"} {
		err = ValidatePollTemplates(map[string]string{"purge": bad})
		require.Error(t, err, bad)
		assert.Contains(t, err.Error(), "unbalanced brace", bad)
	}
	assert.Error(t, ValidatePollTemplates(map[string]string{"purge": strings.Repeat("a", MaxPollTemplate+1)}))
	assert.NoError(t, ValidatePollTemplates(map[string]string{"purge": strings.Repeat("a", MaxPollTemplate)}))
	assert.Error(t, ValidatePollTemplates(map[string]string{"purge": "a\nb"}))
	assert.Error(t, ValidatePollTemplates(map[string]string{"purge": "a\x7fb"}))
	assert.Error(t, ValidatePollTemplates(map[string]string{"purge": ""}))
}

func TestPollTemplateText(t *testing.T) {
	r := exReg(t, ExDateOff, Options{PollTemplates: map[string]string{"purge": "X {name} {date} {registrar}"}})
	vars := map[string]string{"name": "a.com", "date": "2030-01-02", "registrar": "reg-a"}
	assert.Equal(t, "X a.com 2030-01-02 reg-a", r.pollText("purge", "generic", vars))
	assert.Equal(t, "generic", r.pollText("expiry", "generic", vars))
	n := exReg(t, ExDateOff, Options{})
	assert.Equal(t, "generic", n.pollText("purge", "generic", vars))
}

func TestPollTemplateOptionsCloned(t *testing.T) {
	m := map[string]string{"purge": "A"}
	r := exReg(t, ExDateOff, Options{PollTemplates: m})
	m["purge"] = "B"
	assert.Equal(t, "A", r.pollText("purge", "g", nil))
}

func TestPollTemplateAppliedPerClass(t *testing.T) {
	tpl := func(class, body string) map[string]string { return map[string]string{class: body} }

	t.Run("purge", func(t *testing.T) {
		r := exReg(t, ExDateExpire, Options{PollEvents: PollPurge, PollTemplates: tpl("purge", "P {name} {date} {registrar}")})
		e := r.domains["example.com"].ExDate
		settle(r, 366*day)
		q := queued(r, "reg-a")
		require.Len(t, q, 1)
		assert.Equal(t, "P example.com "+ymd(e)+" reg-a", q[0].Text)
		require.NotNil(t, q[0].Pan)
		assert.True(t, q[0].Pan.Result)
	})
	t.Run("expiry", func(t *testing.T) {
		r := exReg(t, ExDateExpire, Options{PollEvents: PollExpiry, PollTemplates: tpl("expiry", "E {name} {date} {exdate} {registrar}")})
		e := r.domains["example.com"].ExDate
		settle(r, 366*day)
		q := queued(r, "reg-a")
		require.Len(t, q, 1)
		assert.Equal(t, "E example.com "+ymd(e)+" "+ymd(e)+" reg-a", q[0].Text)
	})
	t.Run("autorenew", func(t *testing.T) {
		r := exReg(t, ExDateAutoRenew, Options{PollEvents: PollAutoRenew, PollTemplates: tpl("autorenew", "A {name} {date} {exdate} {registrar}")})
		e := r.domains["example.com"].ExDate
		settle(r, 366*day)
		q := queued(r, "reg-a")
		require.Len(t, q, 1)
		assert.Equal(t, "A example.com "+ymd(e)+" "+ymd(AddMonths(e, 12))+" reg-a", q[0].Text)
	})
	t.Run("restore", func(t *testing.T) {
		o := Options{RGP: true, PollEvents: PollRestore, PollTemplates: tpl("restore", "R {name} {result} {registrar} {date}")}
		r := exReg(t, ExDateOff, o)
		require.NoError(t, r.DeleteHost("reg-a", "ns1.example.com"))
		_, err := r.DeleteDomain("reg-a", "example.com")
		require.NoError(t, err)
		_, err = r.RestoreRequest("reg-a", "example.com")
		require.NoError(t, err)
		r.clock.Advance(time.Hour)
		_, err = r.RestoreReport("reg-a", "example.com")
		require.NoError(t, err)
		q := queued(r, "reg-a")
		require.Len(t, q, 1)
		assert.Equal(t, "R example.com restored reg-a "+ymd(r.clock.Now()), q[0].Text)
		assert.True(t, q[0].Pan.Result)

		l := exReg(t, ExDateOff, o)
		require.NoError(t, l.DeleteHost("reg-a", "ns1.example.com"))
		_, err = l.DeleteDomain("reg-a", "example.com")
		require.NoError(t, err)
		_, err = l.RestoreRequest("reg-a", "example.com")
		require.NoError(t, err)
		settle(l, 30*day)
		q = queued(l, "reg-a")
		require.Len(t, q, 1)
		assert.Equal(t, "R example.com failed reg-a "+ymd(q[0].QDate), q[0].Text)
		assert.False(t, q[0].Pan.Result)
	})
	t.Run("status", func(t *testing.T) {
		r := exReg(t, ExDateOff, Options{PollEvents: PollStatus, PollTemplates: tpl("status", "S {name} {status} {action} {registrar}")})
		require.NoError(t, r.SetServerStatus("example.com", "serverHold"))
		require.NoError(t, r.ClearServerStatus("example.com", "serverHold"))
		q := queued(r, "reg-a")
		require.Len(t, q, 2)
		assert.Equal(t, "S example.com serverHold added reg-a", q[0].Text)
		assert.Equal(t, "S example.com serverHold removed reg-a", q[1].Text)
	})
	t.Run("domain_transfer", func(t *testing.T) {
		r := xferFixture(t, Options{PollTemplates: tpl("domain_transfer", "T {name} {registrar} {status}")})
		_, err := xreq(r, "reg-b", "pw-ex", "", "")
		require.NoError(t, err)
		for _, cl := range []string{"reg-a", "reg-b"} {
			assert.Equal(t, []string{"T example.com reg-b pending"}, texts(r, cl))
		}
	})
	t.Run("contact_transfer", func(t *testing.T) {
		r := ctFixture(t, Options{PollTemplates: tpl("contact_transfer", "C {name} {registrar} {status} {date}")})
		_, err := r.ContactTransferRequest("reg-b", "regc1", "pw-regc1")
		require.NoError(t, err)
		_, err = r.ContactTransferApprove("reg-a", "regc1")
		require.NoError(t, err)
		d := ymd(r.clock.Now())
		for _, cl := range []string{"reg-a", "reg-b"} {
			assert.Equal(t, []string{"C regc1 reg-b pending " + d, "C regc1 reg-b clientApproved " + d}, texts(r, cl))
		}
	})
}

func TestPollTemplateDoesNotEnableClass(t *testing.T) {
	r := exReg(t, ExDateExpire, Options{PollEvents: PollExpiry, PollTemplates: map[string]string{"purge": "P {name}"}})
	settle(r, 366*day)
	q := queued(r, "reg-a")
	require.Len(t, q, 1)
	assert.Equal(t, "Domain example.com expired.", q[0].Text)
}

func TestPollTemplateGenericUnchanged(t *testing.T) {
	r := exReg(t, ExDateExpire, Options{PollEvents: PollExpiry | PollPurge, PollTemplates: map[string]string{"status": "S {name}"}})
	settle(r, 366*day)
	q := queued(r, "reg-a")
	require.Len(t, q, 2)
	assert.Equal(t, "Domain example.com expired.", q[0].Text)
	assert.Equal(t, "Domain example.com purged.", q[1].Text)

	x := xferFixture(t, Options{PollTemplates: map[string]string{"purge": "P"}})
	_, err := xreq(x, "reg-b", "pw-ex", "", "")
	require.NoError(t, err)
	assert.Equal(t, []string{MsgTransferRequested}, texts(x, "reg-a"))
}
