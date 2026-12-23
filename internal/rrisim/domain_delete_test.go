//go:build unit

package rrisim

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDeleteRestore(t *testing.T) {
	r := setupDom(t, Policy{})
	r.domains["example.de"].AuthInfo2 = &AuthInfo2{Code: "x"}
	assert.Equal(t, CodeDomainNotExist.ID, firstCode(r.DomainDelete(upd("free.de"))))
	foreign := upd("example.de")
	foreign.RegAcc = "DENIC-9"
	assert.Equal(t, CodeOtherProvider.ID, firstCode(r.DomainDelete(foreign)))
	assert.Equal(t, CodeMockHolderMismatch.ID, firstCode(r.DomainDelete(upd("example.de", "holder", "X-P9"))))
	require.Equal(t, "success", r.DomainDelete(upd("example.de", "holder", acc+"-P1")).Result)
	d := r.domains["example.de"]
	assert.Equal(t, StatusRedemption, d.Status)
	assert.Equal(t, acc, d.DeletedBy)
	assert.Equal(t, r.Now().Add(DefaultRedemption), d.RedemptionEnd)
	assert.Nil(t, d.AuthInfo2)
	assert.Equal(t, CodeInRedemption.ID, firstCode(r.DomainDelete(upd("example.de"))))
	assert.Equal(t, CodeInRedemption.ID, firstCode(r.DomainCreate(create("example.de"))))

	assert.Equal(t, CodeOtherProvider.ID, firstCode(r.DomainRestore(foreign)))
	_ = d
}

func TestRestoreStates(t *testing.T) {
	r := setupDom(t, Policy{})
	assert.Equal(t, CodeNotInRGP.ID, firstCode(r.DomainRestore(upd("example.de"))))
	assert.Equal(t, CodeDomainNotExist.ID, firstCode(r.DomainRestore(upd("free.de"))))
	r.DomainDelete(upd("example.de"))
	require.Equal(t, "success", r.DomainRestore(upd("example.de")).Result)
	d := r.domains["example.de"]
	assert.Equal(t, StatusConnect, d.Status)
	assert.True(t, d.RedemptionEnd.IsZero())
	assert.Empty(t, d.DeletedBy)
}

func TestRestoreFailedDomain(t *testing.T) {
	r := setupDom(t, Policy{FailingDomains: []string{"example.de"}})
	require.Equal(t, StatusFailed, r.domains["example.de"].Status)
	r.DomainDelete(upd("example.de"))
	assert.True(t, r.domains["example.de"].FailedDeadline.IsZero())
	r.cfg.Clock.Advance(100 * time.Hour)
	require.Equal(t, "success", r.DomainRestore(upd("example.de")).Result)
	d := r.domains["example.de"]
	assert.Equal(t, StatusFailed, d.Status)
	assert.Equal(t, r.Now().Add(DefaultFailedWindow), d.FailedDeadline)
}
