package eppsim

import (
	"fmt"
	"hash/fnv"
	"strconv"

	"github.com/riftcell/epp-test/internal/eppsim/store"
)

// StateScope selects how registries are shared between connections (D-11).
type StateScope string

// State scopes.
const (
	ScopeGlobal     StateScope = "global"
	ScopeRegistrar  StateScope = "registrar"
	ScopeConnection StateScope = "connection"
)

// ParseStateScope parses a scope name; "" is an error (callers resolve the default), like ParseMode.
func ParseStateScope(s string) (StateScope, error) {
	switch StateScope(s) {
	case ScopeGlobal, ScopeRegistrar, ScopeConnection:
		return StateScope(s), nil
	}
	return "", fmt.Errorf("invalid state scope %q: must be global, registrar or connection", s)
}

// newRegistry builds a registry seeded from the baseline snapshot (D-07). It may run under regMu; Load only takes
// the NEW registry's lock, which nobody else can hold yet, so the scope mutex is still never held with a live
// registry lock (Pitfall 7).
func (s *Server) newRegistry(key string) *store.Registry {
	r := store.New(s.registryOptions(key))
	s.baseMu.Lock()
	snap := s.baseSnap
	s.baseMu.Unlock()
	if err := r.Load(snap); err != nil {
		panic(fmt.Sprintf("eppsim: baseline seed failed to load into %s registry after validation: %v", key, err))
	}
	return r
}

func (s *Server) registryOptions(key string) store.Options {
	pe, _ := store.ParsePollEvents(s.cfg.PollEvents)         //nolint:errcheck // validated by NewServer
	rm, _ := store.ParseRestoreMode(s.cfg.RestoreMode)       //nolint:errcheck // validated by NewServer
	pf, _ := store.ParsePollFormat(s.cfg.PollFormat)         //nolint:errcheck // validated by NewServer
	pa, _ := store.ParsePendingActions(s.cfg.PendingActions) //nolint:errcheck // validated by NewServer
	return store.Options{
		Logf:  s.logf,
		Grace: s.cfg.Grace, AddGrace: s.cfg.AddGrace, RenewGrace: s.cfg.RenewGrace, AutoRenewGrace: s.cfg.AutoRenewGrace,
		TransferGrace: s.cfg.TransferGrace, ExDateMode: store.ExDateMode(s.cfg.ExDateMode), TransferLock: s.cfg.TransferLock,
		ContactTransfer: s.cfg.ContactTransfer, PollEvents: pe,
		Clock:       s.clock,
		Seed:        s.cfg.RandSeed,
		Stream:      streamFor(key),
		MaxObjects:  s.cfg.Limits.MaxObjects,
		ServedTLDs:  s.cfg.ServedTLDs,
		DeleteGrace: s.cfg.DeleteGrace,
		RGP:         s.cfg.RGP, RGPRedemption: s.cfg.RGPRedemption, RGPPendingDelete: s.cfg.RGPPendingDelete, RGPPendingRestore: s.cfg.RGPPendingRestore,
		MaxQueue:          s.cfg.Limits.MaxQueue,
		TransferWindow:    s.cfg.TransferWindow,
		TransferImmediate: s.transferImmediate, AuthInfoTTL: s.authInfoTTL, AuthInfoTTLReason: s.authInfoTTLReason,
		MaxDSRecords: s.cfg.Limits.MaxDSRecords,
		HostAttr:     s.cfg.HostAttr, RestoreMode: rm, PollFormat: pf,
		PollTemplates:    s.prof.PollTemplates(),
		PollEventPanData: s.cfg.PollEventPanData,
		PendingActions:   pa,
		Quarantine:       s.cfg.Quarantine, ScheduledDelete: s.prof.SupportsScheduledDelete(),
		ScheduledDeleteLocks: s.prof.ScheduledDeleteLocks(), WithdrawRegistrar: s.prof.WithdrawRegistrar(),
		AllowEmptyContactAuthInfo: s.prof.AllowEmptyContactAuthInfo(),
		ContactCleanupInterval:    s.cfg.ContactCleanupInterval, CleanupAnchor: s.clockStart,
		CaseDefaults: s.prof.CaseDefaults(), CasePayload: s.prof.CasePayload, PollFormatter: s.prof.PollFormatter(),
	}
}

func streamFor(key string) uint64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(key)) //nolint:errcheck // hash.Hash.Write never returns an error
	return h.Sum64()
}

// registryFor resolves the registry for a session at login. Never called per command, and the
// scope mutex is never held while a registry lock is taken (RESEARCH Pitfall 7).
func (s *Server) registryFor(clID string) *store.Registry {
	switch s.cfg.StateScope {
	case ScopeRegistrar:
		s.regMu.Lock()
		defer s.regMu.Unlock()
		r, ok := s.byClID[clID]
		if !ok {
			r = s.newRegistry("registrar:" + clID)
			s.byClID[clID] = r
		}
		return r
	case ScopeConnection:
		return s.newRegistry("connection:" + strconv.FormatInt(s.connSeq.Add(1), 10))
	default:
		return s.global
	}
}
