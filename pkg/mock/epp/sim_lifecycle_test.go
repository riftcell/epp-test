//go:build unit

package epp_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/riftcell/epp-test/pkg/mock/epp"
)

// fakeTB records Fatal instead of stopping the test; NewSimServer returns after a recorded Fatal only when the
// server could be built, so callers must tolerate a nil result.
type fakeTB struct {
	testing.TB
	fatal    bool
	cleanups []func()
}

func (f *fakeTB) Helper()          {}
func (f *fakeTB) Fatal(...any)     { f.fatal = true; panic(f) }
func (f *fakeTB) Cleanup(c func()) { f.cleanups = append(f.cleanups, c) }

// newSim runs NewSimServer against a fake TB and reports whether it called Fatal.
func newSim(t *testing.T, opts ...epp.SimOption) (failed bool) {
	t.Helper()
	f := &fakeTB{}
	defer func() {
		if r := recover(); r != nil {
			if r != any(f) {
				panic(r)
			}
			failed = true
		}
		for i := len(f.cleanups) - 1; i >= 0; i-- {
			f.cleanups[i]()
		}
	}()
	epp.NewSimServer(f, opts...)
	return false
}

func TestSimLifecycleOptions(t *testing.T) {
	assert.True(t, newSim(t, epp.WithGrace(0, 0, 0, 0)), "grace without rgp must fail")
	assert.False(t, newSim(t, epp.WithRGP(true), epp.WithGrace(time.Hour, 0, 0, 0)))
	assert.True(t, newSim(t, epp.WithPollEvents("bogus")))
	assert.True(t, newSim(t, epp.WithExpiryMode("bogus")))
	assert.False(t, newSim(t, epp.WithExpiryMode("autorenew"), epp.WithTransferLock(time.Hour),
		epp.WithContactTransfer(), epp.WithPollEvents("purge", "expiry")))
	assert.False(t, newSim(t), "defaults unchanged")
}
