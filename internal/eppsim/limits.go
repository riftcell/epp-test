package eppsim

import (
	"errors"
	"fmt"
	"time"
)

// Default limits for a long-running shared server.
const (
	DefaultIdleTimeout   = 5 * time.Minute
	DefaultMaxSessions   = 256
	DefaultMaxObjects    = 100000
	DefaultMaxQueue      = 10000
	DefaultMaxCheckNames = 100
	DefaultMaxDSRecords  = 8 // (D-15)
)

// Limits bounds what one server accepts. A zero field means "no limit" (IdleTimeout 0
// disables the idle timeout); the CLI validates with Validate so only IdleTimeout can be 0 there.
type Limits struct {
	IdleTimeout   time.Duration // close after this long without a complete inbound frame
	MaxSessions   int           // concurrent connections
	MaxObjects    int           // stored objects per registry instance (domains + contacts + hosts); 0 = no limit
	MaxQueue      int           // messages per poll queue; new messages are dropped and logged when full
	MaxCheckNames int           // targets per <check> (domain/host names, contact ids)
	MaxDSRecords  int           // DS records per domain (secDNS); more get 2306 (D-15)
}

// DefaultLimits returns the production defaults.
func DefaultLimits() Limits {
	return Limits{
		IdleTimeout:   DefaultIdleTimeout,
		MaxSessions:   DefaultMaxSessions,
		MaxObjects:    DefaultMaxObjects,
		MaxQueue:      DefaultMaxQueue,
		MaxCheckNames: DefaultMaxCheckNames,
		MaxDSRecords:  DefaultMaxDSRecords,
	}
}

// Validate reports every invalid field.
func (l Limits) Validate() error {
	var errs []error
	if l.IdleTimeout < 0 {
		errs = append(errs, fmt.Errorf("idle timeout must be >= 0, got %s", l.IdleTimeout))
	}
	for _, f := range []struct {
		name string
		v    int
	}{
		{"max sessions", l.MaxSessions},
		{"max objects", l.MaxObjects},
		{"max queue", l.MaxQueue},
		{"max check names", l.MaxCheckNames},
		{"max ds records", l.MaxDSRecords},
	} {
		if f.v < 1 {
			errs = append(errs, fmt.Errorf("%s must be >= 1, got %d", f.name, f.v))
		}
	}
	return errors.Join(errs...)
}
