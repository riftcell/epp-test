// Package store is the simulator's in-memory registry of domains, contacts and hosts.
package store

import (
	"math/rand/v2"
	"net/netip"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/riftcell/epp-test/internal/eppsim/simtime"
)

const authAlphabet = "abcdefghijkmnpqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789"

// Options configures a Registry.
type Options struct {
	Clock       *simtime.Clock // required; shared with the Server
	Seed        uint64         // PRNG seed (--rand-seed, D-09)
	Stream      uint64         // PCG stream; the server derives it from the scope key
	MaxObjects  int            // domains+contacts+hosts; 0 = unlimited (D-12)
	ServedTLDs  []string       // zones whose host names need an existing parent domain (D-03)
	DeleteGrace time.Duration  // pendingDelete duration on the virtual clock; <= 0 = immediate delete (D-01)
	MaxQueue    int            // messages per registrar poll queue; <= 0 = unlimited (D-21)

	MaxDSRecords int // DS records per domain; <= 0 = unlimited (D-15)

	RGP               bool          // RFC 3915 redemption grace period on delete; wins over DeleteGrace (D-01, D-03)
	RGPRedemption     time.Duration // <= 0 = DefaultRGPRedemption
	RGPPendingDelete  time.Duration // <= 0 = DefaultRGPPendingDelete
	RGPPendingRestore time.Duration // <= 0 = DefaultRGPPendingRestore

	TransferWindow time.Duration // pending transfers auto-approve after this long on the virtual clock; <= 0 disables (D-03, D-04)

	// TransferImmediate completes a domain transfer request with the correct authInfo at once with trStatus
	// serverApproved (nicat profile, Phase 15 D-14). TransferWindow is then irrelevant.
	TransferImmediate bool
	// AuthInfoTTL is how long a domain authInfo stays valid after it was set, on the virtual clock (eurid profile,
	// D-18). <= 0 = never expires.
	AuthInfoTTL time.Duration
	// AuthInfoTTLReason is the extValue reason for an expired authInfo; "" = "authorization information has expired".
	AuthInfoTTLReason string
}

// Registry holds all stored objects for one scope.
type Registry struct {
	mu          sync.RWMutex
	opts        Options // as passed to init; Load failure and Reset re-initialise from it
	relaxedNS   bool    // set by Load when a seeded domain has a nameserver count outside the command policy (D-04)
	maxDS       int     // DS records per domain; <= 0 = unlimited (D-15)
	relaxedDS   bool    // set by Load when a seeded domain exceeds the DS cap (Research Pitfall 9)
	clock       *simtime.Clock
	rng         *rand.Rand
	maxObjects  int
	servedTLDs  []string
	deleteGrace time.Duration

	rgp                                                bool
	rgpRedemption, rgpPendingDelete, rgpPendingRestore time.Duration
	nextPurge                                          time.Time // earliest DeleteAt+grace among pendingDelete domains; zero = none (D-02)
	domains                                            map[string]*Domain
	contacts                                           map[string]*Contact
	hosts                                              map[string]*Host
	maxQueue                                           int                  // per-registrar queue cap; <= 0 = unlimited (D-21)
	queues                                             map[string][]Message // per-registrar FIFO poll queues (D-17)
	nextMsg                                            int                  // last assigned msgID (D-19)

	transferWindow    time.Duration
	transferImmediate bool
	authInfoTTL       time.Duration
	authInfoTTLReason string
	nextTransfer      time.Time // earliest ReDate+window among pending transfers; zero = none

	// Reverse reference indexes; only linkDomain/unlinkDomain mutate them.
	contactRefs map[string]map[string]struct{}
	hostRefs    map[*Host]map[string]struct{}

	nextDomain, nextContact, nextHost int
}

// DomainContact is a domain contact reference; Type is admin, billing or tech.
type DomainContact struct{ Type, ID string }

// Domain is a stored domain (RFC 5731). Contacts are referenced by ID (contact update swaps the
// *Contact) and hosts by pointer (UpdateHost mutates in place, so renames show through, D-16).
type Domain struct {
	Name, ROID, ClID, CrID, UpID string
	CrDate, UpDate, ExDate       time.Time
	AuthInfo                     string
	AuthInfoAt                   time.Time       // when AuthInfo was last set (create, chg, transfer, load); used by Options.AuthInfoTTL
	Statuses                     []string        // stored only: client*, server*, pendingDelete, pendingTransfer; never ok/inactive/linked
	Registrant                   string          // contact ID (D-08)
	Contacts                     []DomainContact // sorted by (Type, ID)
	NS                           []*Host         // delegated hosts (hostObj, D-09)
	DeleteAt                     time.Time       // zero unless pendingDelete (plan 04)
	Transfer                     *TransferRecord // last or pending transfer; replace-only, never mutated in place
	TrDate                       time.Time       // last completed transfer; zero if never
	DS                           []DSRecord      // secDNS-1.1 dsData, insertion order (D-17)
	MaxSigLife                   int             // 0 = unset; only with len(DS) > 0
	RGP                          *RGPState       // non-nil only in the RGP delete lifecycle (implies pendingDelete); replace-only
}

// DomainView is the race-safe copy of a domain returned to callers; names are resolved under the lock.
type DomainView struct {
	Name, ROID, ClID, CrID, UpID string
	CrDate, UpDate, ExDate       time.Time
	TrDate                       time.Time
	AuthInfo                     string
	Statuses                     []string // rendered: stored plus derived ok/inactive (D-21)
	Registrant                   string
	Contacts                     []DomainContact // sorted by (Type, ID)
	NS                           []string        // delegated host names, sorted
	Hosts                        []string        // subordinate host names, sorted (InfoDomain only)
	DS                           []DSRecord      // secDNS-1.1 dsData, insertion order
	MaxSigLife                   int             // 0 = unset
	RGPStatus                    string          // "" when no RGP state applies
}

// Contact is a stored contact (RFC 5733).
type Contact struct {
	ID, ROID         string
	Statuses         []string
	Postal           []PostalInfo
	Voice, Fax       *Phone
	Email            string
	AuthInfo         string
	Disclose         *Disclose
	ClID, CrID, UpID string
	CrDate, UpDate   time.Time
	Linked           bool                // derived on returned copies (D-15); never set on stored objects
	Verification     *VerificationReport // nil = no report; never seeded, so nil after Load/Reset
}

// VerificationReport is a nic.at at-ext-verification-1.0 report stored on a contact (nicat profile, Phase 15 D-13).
// The store keeps it as sent plus the server-set fields; the status mapping lives in the profile.
type VerificationReport struct {
	Result           string // "success" | "failure"
	VerificationDate time.Time
	Method           string    // optional; "" = absent
	Reference        string    // optional; "" = absent
	Agent            string    // optional; "" = absent
	ReceivedDate     time.Time // server-set when stored
	ClID             string    // server-set: registrar that submitted the report
}

// PostalInfo is a contact postal block.
type PostalInfo struct {
	Type, Name, Org string
	Addr            Addr
}

// Addr is a postal address.
type Addr struct {
	Street           []string
	City, SP, PC, CC string
}

// Phone is a telephone number with optional extension.
type Phone struct{ Number, Ext string }

// Disclose is a contact disclosure policy.
type Disclose struct {
	Flag     bool
	Elements []DiscloseElement
}

// DiscloseElement is one disclose child element.
type DiscloseElement struct{ Local, Type string }

// Host is a stored host (RFC 5732).
type Host struct {
	Name, ROID       string
	Statuses         []string
	Addrs            []netip.Addr
	ClID, CrID, UpID string
	CrDate, UpDate   time.Time
	Linked           bool // derived on returned copies (D-15); never set on stored objects
}

// New builds an empty Registry.
func New(o Options) *Registry {
	r := &Registry{}
	r.init(o)
	return r
}

// init (re)initialises every field except mu, so New and Reset share one path (Phase 12 D-08). Caller holds
// r.mu (write) unless the registry is not yet shared.
func (r *Registry) init(o Options) {
	r.opts = o
	r.clock = o.Clock
	r.rng = rand.New(rand.NewPCG(o.Seed, o.Stream))
	r.maxObjects = o.MaxObjects
	r.deleteGrace = o.DeleteGrace
	r.rgp = o.RGP
	r.rgpRedemption = durOr(o.RGPRedemption, DefaultRGPRedemption)
	r.rgpPendingDelete = durOr(o.RGPPendingDelete, DefaultRGPPendingDelete)
	r.rgpPendingRestore = durOr(o.RGPPendingRestore, DefaultRGPPendingRestore)
	r.domains = map[string]*Domain{}
	r.contacts = map[string]*Contact{}
	r.hosts = map[string]*Host{}
	r.maxQueue = o.MaxQueue
	r.transferWindow = o.TransferWindow
	r.transferImmediate = o.TransferImmediate
	r.authInfoTTL = o.AuthInfoTTL
	r.authInfoTTLReason = o.AuthInfoTTLReason
	r.queues = map[string][]Message{}
	r.contactRefs = map[string]map[string]struct{}{}
	r.hostRefs = map[*Host]map[string]struct{}{}
	r.servedTLDs = nil
	r.nextDomain, r.nextContact, r.nextHost, r.nextMsg = 0, 0, 0, 0
	r.nextPurge, r.nextTransfer = time.Time{}, time.Time{}
	r.relaxedNS = false
	r.maxDS = o.MaxDSRecords
	r.relaxedDS = false
	for _, z := range o.ServedTLDs {
		if n, err := NormalizeName(z); err == nil {
			r.servedTLDs = append(r.servedTLDs, n)
		}
	}
	slices.Sort(r.servedTLDs)
	r.servedTLDs = slices.Compact(r.servedTLDs)
}

// Now returns the virtual clock time.
func (r *Registry) Now() time.Time { return r.clock.Now() }

func (r *Registry) count() int { return len(r.domains) + len(r.contacts) + len(r.hosts) }

func (r *Registry) checkLimit() error {
	if r.maxObjects > 0 && r.count() >= r.maxObjects {
		return errf(KindLimit, strconv.Itoa(r.maxObjects), "registry object limit reached (max-objects)")
	}
	return nil
}

func (r *Registry) newAuthInfo() string {
	b := make([]byte, 16)
	for i := range b {
		b[i] = authAlphabet[r.rng.IntN(len(authAlphabet))]
	}
	return string(b)
}

func cloneContact(c *Contact) Contact {
	out := *c
	if c.Verification != nil {
		v := *c.Verification
		out.Verification = &v
	}
	out.Statuses = slices.Clone(c.Statuses)
	out.Postal = slices.Clone(c.Postal)
	for i := range out.Postal {
		out.Postal[i].Addr.Street = slices.Clone(c.Postal[i].Addr.Street)
	}
	if c.Voice != nil {
		v := *c.Voice
		out.Voice = &v
	}
	if c.Fax != nil {
		f := *c.Fax
		out.Fax = &f
	}
	if c.Disclose != nil {
		d := *c.Disclose
		d.Elements = slices.Clone(c.Disclose.Elements)
		out.Disclose = &d
	}
	return out
}

func cloneHost(h *Host) Host {
	out := *h
	out.Statuses = slices.Clone(h.Statuses)
	out.Addrs = slices.Clone(h.Addrs)
	return out
}

func durOr(d, def time.Duration) time.Duration {
	if d <= 0 {
		return def
	}
	return d
}
