package epp

import "time"

// SetClock overrides the adapter clock for tests.
func (a *GenericEPPAdapter) SetClock(f func() time.Time) { a.now = f }
