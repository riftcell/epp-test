// Package store is the simulator's in-memory registry of domains, contacts and hosts.
package store

import (
	"log"
	"maps"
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
	Logf        func(format string, args ...any) // log sink; nil means the global log.Printf
	Clock       *simtime.Clock                   // required; shared with the Server
	Seed        uint64                           // PRNG seed (--rand-seed, D-09)
	Stream      uint64                           // PCG stream; the server derives it from the scope key
	MaxObjects  int                              // domains+contacts+hosts; 0 = unlimited (D-12)
	ServedTLDs  []string                         // zones whose host names need an existing parent domain (D-03)
	DeleteGrace time.Duration                    // pendingDelete duration on the virtual clock; <= 0 = immediate delete (D-01)
	MaxQueue    int                              // messages per registrar poll queue; <= 0 = unlimited (D-21)

	MaxDSRecords int // DS records per domain; <= 0 = unlimited (D-15)

	// HostAttr accepts inline nameservers (domain:hostAttr, RFC 5731) on create and update. Off answers 2102.
	HostAttr bool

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

	// Phase 21 lifecycle settings. Every zero value reproduces v1.3 behaviour (D-01).

	// Grace enables the create/renew/auto-renew/transfer grace windows (requires RGP, D-07).
	Grace bool
	// AddGrace, RenewGrace, AutoRenewGrace and TransferGrace are the grace durations; <= 0 = Default*Grace (only
	// consulted when Grace is on).
	AddGrace, RenewGrace, AutoRenewGrace, TransferGrace time.Duration
	// ExDateMode is what happens at expiry; "" = off.
	ExDateMode ExDateMode
	// PollFormat selects generic (default) or profile-specific poll message payloads; it never changes which
	// messages are queued. PollFormatter renders the profile payload and is consulted only in profile mode.
	PollFormat    PollFormat
	PollFormatter func(PollEventData) (PollPayload, bool)
	// RestoreMode is how rgp:restore completes; "" = report (two-step).
	RestoreMode RestoreMode
	// TransferLock blocks transfer requests this long after create or transfer; <= 0 = no lock.
	TransferLock time.Duration
	// ContactTransfer allows contact transfer commands; false = v1.3 behaviour.
	ContactTransfer bool
	// PollEvents selects server-initiated poll message classes; 0 = none.
	PollEvents PollEvents
	// PollTemplates overrides poll message text per class (Phase 23 D-20..D-23); set from user profile files only.
	// nil = generic text. Validate with ValidatePollTemplates.
	PollTemplates map[string]string
	// PollEventPanData attaches domain:panData to the four domain registry event classes (not contact_cleanup); default off.
	PollEventPanData bool
	// PendingActions selects the commands that become pending actions awaiting approval; 0 = none.
	PendingActions PendingOps
	// ContactCleanupInterval runs one contact cleanup each time the virtual clock crosses a multiple of this
	// interval after CleanupAnchor; <= 0 (or DurationNone) = off.
	ContactCleanupInterval time.Duration
	// CleanupAnchor is the instant interval boundaries are counted from (the server sets the clock start).
	CleanupAnchor time.Time
	// Quarantine is how long a deleted or expired domain stays restorable by renew before it is purged (EURid,
	// Phase 32); <= 0 (including DurationNone) = off.
	Quarantine time.Duration
	// CaseDefaults are the verification case deadlines used when a case is opened without any; the zero value
	// means a case needs explicit deadlines.
	CaseDefaults CaseDefaults
	// CasePayload renders the payload of verification case poll messages (class verification_*); nil keeps
	// them generic.
	CasePayload func(PollEventData) (PollPayload, bool)
	// ScheduledDelete enables the EURid scheduled delete state (domain-ext delete schedule/cancel).
	ScheduledDelete bool
	// ScheduledDeleteLocks makes a scheduled delete show pendingDelete, refuse renew and transfer (2304) and
	// win over expiry-date autorenew (nic.at style). Off keeps the EURid behaviour.
	ScheduledDeleteLocks bool
	// WithdrawRegistrar is the pseudo-registrar clID a withdrawn domain moves to (nic.at withdraw).
	WithdrawRegistrar string
	// AllowEmptyContactAuthInfo keeps a seeded contact without authInfo empty instead of generating one
	// (nic.at: contact pw is optional).
	AllowEmptyContactAuthInfo bool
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

	quarantine            time.Duration // <= 0 = off
	scheduledDelete       bool
	scheduledDeleteLocks  bool // scheduled delete shows pendingDelete and refuses renew/transfer
	allowEmptyContactAuth bool
	withdrawRegistrar     string // pseudo-registrar for withdraw; "" = withdraw unavailable
	restoreMode           RestoreMode
	caseDefaults          CaseDefaults
	casePayload           func(PollEventData) (PollPayload, bool)
	pollFormat            PollFormat
	pollFormatter         func(PollEventData) (PollPayload, bool)
	hostAttr              bool // inline nameservers (hostAttr) accepted; off answers 2102

	rgp                                                bool
	rgpRedemption, rgpPendingDelete, rgpPendingRestore time.Duration
	nextPurge                                          time.Time // earliest DeleteAt+grace among pendingDelete domains; zero = none (D-02)
	domains                                            map[string]*Domain
	contacts                                           map[string]*Contact
	hosts                                              map[string]*Host
	logf                                               func(format string, args ...any)
	maxQueue                                           int                  // per-registrar queue cap; <= 0 = unlimited (D-21)
	queues                                             map[string][]Message // per-registrar FIFO poll queues (D-17)
	nextMsg                                            int                  // last assigned msgID (D-19)

	transferWindow    time.Duration
	transferImmediate bool
	authInfoTTL       time.Duration
	authInfoTTLReason string
	nextTransfer      time.Time // earliest ReDate+window among pending transfers; zero = none
	nextEvent         time.Time // earliest of nextTransfer and nextPurge; zero = none

	grace                                               bool
	addGrace, renewGrace, autoRenewGrace, transferGrace time.Duration
	exMode                                              ExDateMode
	transferLock                                        time.Duration
	contactTransfer                                     bool
	pollEvents                                          PollEvents
	pollTemplates                                       map[string]string
	pollEventPanData                                    bool
	pending                                             PendingOps
	pendingActions                                      map[string]*PendingAction
	cleanupInterval                                     time.Duration
	cleanupAnchor                                       time.Time
	lastCleanupIdx                                      int64 // last interval boundary index checked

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
	AuthInfoAt                   time.Time         // when AuthInfo was last set (create, chg, transfer, load); used by Options.AuthInfoTTL
	Statuses                     []string          // stored only: client*, server*, pendingDelete, pendingTransfer; never ok/inactive/linked
	Registrant                   string            // contact ID (D-08)
	Contacts                     []DomainContact   // sorted by (Type, ID)
	NS                           []*Host           // delegated hosts (hostObj, D-09)
	NSAttr                       []HostAttr        // inline nameservers (hostAttr); sorted by name; replace-only; excludes NS
	DeleteAt                     time.Time         // zero unless pendingDelete (plan 04)
	DelDate                      time.Time         // scheduled delete date (EURid schedule); zero = none; excludes pendingDelete
	Quarantine                   *QuarantineState  // non-nil only in quarantine (implies pendingDelete); replace-only
	Transfer                     *TransferRecord   // last or pending transfer; replace-only, never mutated in place
	TrDate                       time.Time         // last completed transfer; zero if never
	DS                           []DSRecord        // secDNS-1.1 dsData, insertion order (D-17)
	MaxSigLife                   int               // 0 = unset; only with len(DS) > 0
	RGP                          *RGPState         // non-nil only in the RGP delete lifecycle (implies pendingDelete); replace-only
	Grace                        []GraceWindow     // active grace windows (Phase 21), fixed order; replace-only
	RegistryLock                 bool              // registry lock applied (Phase 31); LockAdded lists the statuses the lock owns
	LockAdded                    []string          // server statuses added by the lock, sorted; unlock removes only these
	Suspended                    bool              // suspended by the registry (serverHold)
	HoldAdded                    bool              // suspend added serverHold (false: serverHold pre-existed and suspend owns nothing)
	Withdrawn                    bool              // withdrawn to the pseudo-registrar (nic.at); replace-only
	ZD                           *bool             // zd flag given with the withdraw (stored, no effect); nil = none
	Case                         *VerificationCase // open verification case; replace-only, dropped when the domain enters pendingDelete
	serverDelete                 bool              // set when expiry (not a client) started the delete; purge then applies host policy
}

// DomainView is the race-safe copy of a domain returned to callers; names are resolved under the lock.
type DomainView struct {
	RGPStatuses                  []string // rgpStatus values to render: delete-side status, or active grace kinds
	Name, ROID, ClID, CrID, UpID string
	CrDate, UpDate, ExDate       time.Time
	TrDate                       time.Time
	AuthInfo                     string
	Statuses                     []string // rendered: stored plus derived ok/inactive (D-21)
	Registrant                   string
	Contacts                     []DomainContact // sorted by (Type, ID)
	NS                           []string        // delegated host names, sorted
	NSAttr                       []HostAttrView  // inline nameservers, sorted by name
	Hosts                        []string        // subordinate host names, sorted (InfoDomain only)
	DS                           []DSRecord      // secDNS-1.1 dsData, insertion order
	MaxSigLife                   int             // 0 = unset
	RGPStatus                    string          // "" when no RGP state applies
	ScheduledDelete              time.Time       // scheduled delete date; zero = none
	Withdrawn                    bool            // withdrawn to the pseudo-registrar (nic.at)
	ZD                           *bool           // zd flag given with the withdraw; nil = none
	Quarantined                  bool            // domain is in quarantine
	Case                         *CaseView       // open verification case; nil = none
	QuarantineStart              time.Time       // quarantine start (zero unless Quarantined)
	QuarantineEnd                time.Time       // quarantine end (zero unless Quarantined)
	Pending                      bool            // the command became a pending action awaiting approval (handler answers 1001)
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
	Case             *ContactCaseView    // derived on InfoContact copies from the domains it is registrant of; never stored
	Verification     *VerificationReport // nil = no report; never seeded, so nil after Load/Reset
	Transfer         *TransferRecord     // pending or last contact transfer (opt-in contact transfer); replace-only
	TrDate           time.Time           // last transfer completion; zero = never transferred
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
	r.deleteGrace = noneToZero(o.DeleteGrace)
	r.rgp = o.RGP
	r.quarantine = max(o.Quarantine, 0)
	r.scheduledDelete = o.ScheduledDelete
	r.scheduledDeleteLocks = o.ScheduledDeleteLocks
	r.withdrawRegistrar = o.WithdrawRegistrar
	r.allowEmptyContactAuth = o.AllowEmptyContactAuthInfo
	r.hostAttr = o.HostAttr
	r.caseDefaults = o.CaseDefaults
	r.casePayload = o.CasePayload
	r.pollFormat = o.PollFormat
	r.pollFormatter = o.PollFormatter
	r.restoreMode = o.RestoreMode
	r.rgpRedemption = durOr(o.RGPRedemption, DefaultRGPRedemption)
	r.rgpPendingDelete = durOr(o.RGPPendingDelete, DefaultRGPPendingDelete)
	r.rgpPendingRestore = durOr(o.RGPPendingRestore, DefaultRGPPendingRestore)
	r.domains = map[string]*Domain{}
	r.contacts = map[string]*Contact{}
	r.hosts = map[string]*Host{}
	r.maxQueue = o.MaxQueue
	r.logf = o.Logf
	if r.logf == nil {
		r.logf = log.Printf
	}
	r.transferWindow = o.TransferWindow
	r.transferImmediate = o.TransferImmediate
	r.authInfoTTL = o.AuthInfoTTL
	r.authInfoTTLReason = o.AuthInfoTTLReason
	r.grace = o.Grace
	r.addGrace, r.renewGrace, r.autoRenewGrace, r.transferGrace = 0, 0, 0, 0
	if o.Grace {
		r.addGrace = durOr(o.AddGrace, DefaultAddGrace)
		r.renewGrace = durOr(o.RenewGrace, DefaultRenewGrace)
		r.autoRenewGrace = durOr(o.AutoRenewGrace, DefaultAutoRenewGrace)
		r.transferGrace = durOr(o.TransferGrace, DefaultTransferGrace)
	}
	r.exMode = o.ExDateMode
	if r.exMode == "" {
		r.exMode = ExDateOff
	}
	r.transferLock = noneToZero(o.TransferLock)
	r.contactTransfer = o.ContactTransfer
	r.pollEvents = o.PollEvents
	r.pollTemplates = maps.Clone(o.PollTemplates)
	r.pollEventPanData = o.PollEventPanData
	r.pending = o.PendingActions
	r.pendingActions = map[string]*PendingAction{}
	r.cleanupInterval = noneToZero(o.ContactCleanupInterval)
	r.cleanupAnchor = o.CleanupAnchor
	r.lastCleanupIdx = 0
	if r.cleanupInterval > 0 {
		if r.cleanupAnchor.IsZero() {
			r.cleanupAnchor = o.Clock.Now()
		}
		r.lastCleanupIdx = floorIdx(o.Clock.Now(), r.cleanupAnchor, r.cleanupInterval)
	}
	r.queues = map[string][]Message{}
	r.contactRefs = map[string]map[string]struct{}{}
	r.hostRefs = map[*Host]map[string]struct{}{}
	r.servedTLDs = nil
	r.nextDomain, r.nextContact, r.nextHost, r.nextMsg = 0, 0, 0, 0
	r.nextPurge, r.nextTransfer, r.nextEvent = time.Time{}, time.Time{}, time.Time{}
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
	if c.Transfer != nil {
		t := *c.Transfer
		out.Transfer = &t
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
	switch {
	case d == DurationNone:
		return 0 // explicit none: no window (A7)
	case d <= 0:
		return def // 0 and stray negatives keep the v1.4 default
	}
	return d
}

// GraceEnabled reports whether the Phase 21 grace windows are on.
func (r *Registry) GraceEnabled() bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.grace
}

// ContactTransferEnabled reports whether contact transfer commands are enabled.
func (r *Registry) ContactTransferEnabled() bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.contactTransfer
}

// lifecycleActive reports whether any lifecycle option or a transfer window is on (the CLI default
// transfer window counts). Caller holds r.mu.
func (r *Registry) lifecycleActive() bool {
	return r.grace || r.exMode == ExDateAutoRenew || r.exMode == ExDateExpire || r.transferLock > 0 ||
		r.contactTransfer || r.pollEvents != 0 || r.transferWindow > 0 || r.rgp || r.deleteGrace > 0 ||
		r.cleanupInterval > 0 || r.quarantine > 0 || r.scheduledDelete || r.caseOpen()
}

// Settle applies every due lifecycle event at the current clock time. It is a no-op unless a Phase 21
// lifecycle option is active, so default (v1.3) behaviour is unchanged. Called by the control plane after clock moves.
func (r *Registry) Settle() {
	r.mu.RLock()
	active := r.lifecycleActive()
	r.mu.RUnlock()
	if !active {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.expireLocked(r.clock.Now())
}
