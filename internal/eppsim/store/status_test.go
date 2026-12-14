//go:build unit

package store

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestCheckProhibited(t *testing.T) {
	for _, op := range []string{OpUpdate, OpRenew, OpDelete} {
		assert.Equal(t, "pendingDelete", kindOf(t, checkProhibited([]string{"pendingDelete"}, op, nil)).Value)
	}
	e := kindOf(t, checkProhibited([]string{"serverUpdateProhibited"}, OpUpdate, []string{"serverUpdateProhibited"}))
	assert.Equal(t, KindProhibited, e.Kind)
	assert.Equal(t, "serverUpdateProhibited", e.Value)
	assert.Equal(t, "clientUpdateProhibited", kindOf(t, checkProhibited([]string{"clientUpdateProhibited"}, OpUpdate, nil)).Value)
	assert.NoError(t, checkProhibited([]string{"clientUpdateProhibited"}, OpUpdate, []string{"clientUpdateProhibited"}))
	assert.Equal(t, KindProhibited, kindOf(t, checkProhibited([]string{"clientUpdateProhibited"}, OpUpdate, []string{"clientHold"})).Kind)
	assert.Equal(t, KindProhibited, kindOf(t, checkProhibited([]string{"clientDeleteProhibited"}, OpDelete, []string{"clientDeleteProhibited"})).Kind)
	assert.NoError(t, checkProhibited([]string{"clientRenewProhibited"}, OpUpdate, nil))
	assert.NoError(t, checkProhibited([]string{"clientHold", "serverHold"}, OpDelete, nil))
}

func TestDomainStatuses(t *testing.T) {
	assert.Equal(t, []string{"ok"}, DomainStatuses(nil, 2))
	assert.Equal(t, []string{"inactive"}, DomainStatuses(nil, 0))
	assert.Equal(t, []string{"clientHold"}, DomainStatuses([]string{"clientHold"}, 2))
	assert.Equal(t, []string{"clientHold", "inactive"}, DomainStatuses([]string{"clientHold"}, 0))
	in := []string{"pendingDelete", "serverHold"}
	assert.Equal(t, in, DomainStatuses(in, 3))
	in2 := []string{"clientHold"}
	DomainStatuses(in2, 0)
	assert.Equal(t, []string{"clientHold"}, in2)
}

func TestObjectStatuses(t *testing.T) {
	assert.Equal(t, []string{"ok"}, ObjectStatuses(nil, false))
	assert.Equal(t, []string{"ok", "linked"}, ObjectStatuses(nil, true))
	assert.Equal(t, []string{"clientUpdateProhibited", "linked"}, ObjectStatuses([]string{"clientUpdateProhibited"}, true))
	assert.Equal(t, []string{"clientUpdateProhibited"}, ObjectStatuses([]string{"clientUpdateProhibited"}, false))
}

func TestCheckProhibitedPendingTransfer(t *testing.T) {
	for _, op := range []string{OpUpdate, OpRenew, OpDelete} {
		e := kindOf(t, checkProhibited([]string{"pendingTransfer"}, op, nil))
		assert.Equal(t, KindProhibited, e.Kind)
		assert.Equal(t, "pendingTransfer", e.Value)
		assert.Equal(t, "object is pending transfer", e.Reason)
	}
	assert.NoError(t, checkProhibited([]string{"pendingTransfer"}, OpTransfer, nil))
	assert.Equal(t, []string{"pendingTransfer"}, DomainStatuses([]string{"pendingTransfer"}, 2))
}

func TestCloneDomainCopiesTransfer(t *testing.T) {
	d := &Domain{Name: "a.com", Transfer: &TransferRecord{Status: TrPending, ReID: "x"}}
	c := cloneDomain(d)
	c.Transfer.Status = TrClientApproved
	c.Transfer.ReID = "y"
	assert.Equal(t, TrPending, d.Transfer.Status)
	assert.Equal(t, "x", d.Transfer.ReID)
}
