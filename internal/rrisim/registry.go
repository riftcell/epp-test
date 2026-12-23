package rrisim

import (
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/riftcell/epp-test/internal/rrisim/seed"
)

// DenicSponsor is the reserved sponsor of TRANSIT (DENIC-administered)
// domains; no session may log in as it.
const DenicSponsor = "DENIC"

// Registry is the in-memory stateful RRI registry. Command methods take a
// parsed Request and return a Response; no sockets are involved.
type Registry struct {
	mu       sync.RWMutex
	cfg      Config
	policy   Policy
	domains  map[string]*Domain  // key normName(Name)
	contacts map[string]*Contact // key handle as given, case-sensitive
	stid     atomic.Int64

	queues   map[string][]QueueMsg // per RegAcc, guarded by mu
	queueSeq int64

	baseline *seed.Seed // seed restored by Reset (nil = empty)
	startNow time.Time  // clock value captured by New
}

// New creates a registry. A nil Clock panics.
func New(cfg Config) *Registry {
	if cfg.Clock == nil {
		panic("rrisim.New: Config.Clock is required")
	}
	if cfg.Redemption == 0 {
		cfg.Redemption = DefaultRedemption
	}
	if cfg.FailedWindow == 0 {
		cfg.FailedWindow = DefaultFailedWindow
	}
	cfg.Policy = cfg.Policy.clone()
	if cfg.Users != nil {
		u := make(map[string]string, len(cfg.Users))
		for k, v := range cfg.Users {
			u[k] = v
		}
		cfg.Users = u
	}
	return &Registry{
		cfg:      cfg,
		policy:   cfg.Policy,
		domains:  map[string]*Domain{},
		contacts: map[string]*Contact{},
		queues:   map[string][]QueueMsg{},
		startNow: cfg.Clock.Now(),
	}
}

// Now returns the virtual time.
func (r *Registry) Now() time.Time { return r.cfg.Clock.Now() }

// NextSTID returns the next server transaction id (decimal, from 1).
func (r *Registry) NextSTID() string { return strconv.FormatInt(r.stid.Add(1), 10) }

// Config returns a copy of the configuration.
func (r *Registry) Config() Config {
	c := r.cfg
	c.Policy = r.cfg.Policy.clone()
	if r.cfg.Users != nil {
		c.Users = make(map[string]string, len(r.cfg.Users))
		for k, v := range r.cfg.Users {
			c.Users[k] = v
		}
	}
	return c
}
