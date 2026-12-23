package rrisim

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/riftcell/epp-test/internal/rrisim/seed"
)

// LoadSeed replaces the registry content with the seed and makes it the
// baseline for Reset. On error the registry is unchanged.
func (r *Registry) LoadSeed(sd *seed.Seed) error {
	if sd == nil {
		return errors.New("nil seed")
	}
	if err := sd.Validate(); err != nil {
		return err //nolint:wrapcheck // Validate already reports all problems with seed context
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.applyLocked(sd); err != nil {
		return err
	}
	b := cloneSeed(sd)
	r.baseline = &b
	return nil
}

// ResetWithSeed replaces everything and the Reset baseline.
func (r *Registry) ResetWithSeed(sd *seed.Seed) error { return r.LoadSeed(sd) }

// Reset restores the baseline (empty when none) including the clock. The
// configuration is kept.
func (r *Registry) Reset() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.baseline == nil {
		r.domains = map[string]*Domain{}
		r.contacts = map[string]*Contact{}
		r.queues, r.queueSeq = map[string][]QueueMsg{}, 0
		r.policy = r.cfg.Policy.clone()
		r.cfg.Clock.Set(r.startNow)
		return nil
	}
	return r.applyLocked(r.baseline)
}

// applyLocked builds the new state from sd and swaps it in; caller holds mu.
func (r *Registry) applyLocked(sd *seed.Seed) error {
	// A seed without now uses the clock value captured at construction.
	now := r.startNow
	if !sd.Now.IsZero() {
		now = sd.Now.UTC()
	}
	contacts := map[string]*Contact{}
	var errs []error
	for _, c := range sd.Contacts {
		if _, dup := contacts[c.Handle]; dup {
			errs = append(errs, fmt.Errorf("duplicate contact %q", c.Handle))
			continue
		}
		ch := c.Changed
		if ch.IsZero() {
			ch = now
		}
		contacts[c.Handle] = &Contact{
			Handle: c.Handle, Owner: c.RegAcc, Type: strings.ToUpper(c.Type),
			Name: c.Name, Organisation: c.Organisation,
			Address: append([]string(nil), c.Address...), PostalCode: c.PostalCode,
			City: c.City, CountryCode: c.CountryCode, Email: append([]string(nil), c.Email...),
			Phone: c.Phone, URITemplate: c.URITemplate, Changed: ch.UTC(),
		}
		for _, v := range c.Verification {
			contacts[c.Handle].Verification = append(contacts[c.Handle].Verification, Verification{
				Claims: append([]string(nil), v.VerifiedClaim...), Result: v.VerificationResult,
				Reference: v.VerificationReference, Timestamp: v.VerificationTimestamp.UTC(),
				Evidence: v.VerificationEvidence, Method: v.VerificationMethod, TrustFramework: v.TrustFramework,
			})
		}
	}
	domains := map[string]*Domain{}
	for _, d := range sd.Domains {
		key := normName(d.Name)
		if _, dup := domains[key]; dup {
			errs = append(errs, fmt.Errorf("duplicate domain %q", d.Name))
			continue
		}
		refs := append(append([]string(nil), d.Holders...), d.GeneralRequest, d.AbuseContact)
		for _, h := range refs {
			if h == "" {
				continue
			}
			if _, ok := contacts[h]; !ok {
				errs = append(errs, fmt.Errorf("domain %q references unknown contact %q", d.Name, h))
			}
		}
		dom := &Domain{
			Name: key, ACE: key, Sponsor: d.RegAcc,
			Holders: append([]string(nil), d.Holders...), GeneralRequest: d.GeneralRequest,
			AbuseContact: d.AbuseContact, Status: d.Status, Created: d.Created, Changed: d.Changed,
			FailedDeadline: d.FailedDeadline, RedemptionEnd: d.RedemptionEnd,
			DeletedBy: d.DeletedBy, WasFailed: d.WasFailed,
			Dnskeys: append([]string(nil), d.Dnskey...), Transit: d.Transit,
		}
		if keys, c := ParseDnskeys(d.Dnskey); c != nil {
			errs = append(errs, fmt.Errorf("domain %q: dnskey invalid (%s)", d.Name, c.ID))
		} else {
			dom.Dnskeys = keys
		}
		if dom.Status == "" {
			dom.Status = StatusConnect
		}
		if dom.Created.IsZero() {
			dom.Created = now
		}
		if dom.Changed.IsZero() {
			dom.Changed = dom.Created
		}
		for _, n := range d.Nservers {
			dom.Nservers = append(dom.Nservers, Nserver{Host: normName(n.Host), Addrs: append([]string(nil), n.Addrs...)})
		}
		if d.AuthInfo1 != nil {
			dom.AuthInfo1 = &AuthInfo1{Hash: d.AuthInfo1.Hash, Expires: d.AuthInfo1.Expires}
		}
		if d.AuthInfo2 != nil {
			dom.AuthInfo2 = &AuthInfo2{Code: d.AuthInfo2.Code, Expires: d.AuthInfo2.Expires}
		}
		domains[key] = dom
	}
	if err := errors.Join(errs...); err != nil {
		return err
	}
	pol := r.cfg.Policy.clone()
	if sd.Policy != nil {
		pol = Policy{
			FailingNameservers: append([]string(nil), sd.Policy.FailingNameservers...),
			FailingDomains:     append([]string(nil), sd.Policy.FailingDomains...),
		}
	}
	queues, qseq := loadQueues(sd.Queues)
	r.cfg.Clock.Set(now)
	r.domains, r.contacts, r.policy = domains, contacts, pol
	r.queues, r.queueSeq = queues, qseq
	r.settleLocked(r.Now())
	return nil
}

// State exports the registry as a seed. AuthInfo2 codes are not exported.
func (r *Registry) State() (*seed.Seed, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.Now()
	r.settleLocked(now)
	out := &seed.Seed{Version: seed.Version, Now: now.UTC()}
	if len(r.policy.FailingNameservers)+len(r.policy.FailingDomains) > 0 {
		p := r.policy.clone()
		out.Policy = &seed.Policy{FailingNameservers: p.FailingNameservers, FailingDomains: p.FailingDomains}
	}
	for _, c := range r.contacts {
		out.Contacts = append(out.Contacts, seed.Contact{
			Handle: c.Handle, RegAcc: c.Owner, Type: c.Type, Name: c.Name,
			Organisation: c.Organisation, Address: append([]string(nil), c.Address...),
			PostalCode: c.PostalCode, City: c.City, CountryCode: c.CountryCode,
			Email: append([]string(nil), c.Email...), Phone: c.Phone,
			URITemplate: c.URITemplate, Changed: c.Changed.UTC(),
			Verification: exportVerification(c.Verification),
		})
	}
	sort.Slice(out.Contacts, func(i, j int) bool { return out.Contacts[i].Handle < out.Contacts[j].Handle })
	for _, d := range r.domains {
		c := d.clone()
		sd := seed.Domain{
			Name: c.Name, RegAcc: c.Sponsor, Holders: c.Holders, GeneralRequest: c.GeneralRequest,
			AbuseContact: c.AbuseContact, Status: c.Status, Created: c.Created.UTC(),
			Changed: c.Changed.UTC(), FailedDeadline: utc(c.FailedDeadline),
			RedemptionEnd: utc(c.RedemptionEnd), DeletedBy: c.DeletedBy, WasFailed: c.WasFailed,
			Dnskey: c.Dnskeys, Transit: c.Transit,
		}
		for _, n := range c.Nservers {
			sd.Nservers = append(sd.Nservers, seed.Nserver{Host: n.Host, Addrs: n.Addrs})
		}
		if c.AuthInfo1 != nil {
			sd.AuthInfo1 = &seed.AuthInfo1{Hash: c.AuthInfo1.Hash, Expires: utc(c.AuthInfo1.Expires)}
		}
		if c.AuthInfo2 != nil {
			sd.AuthInfo2 = &seed.AuthInfo2{Expires: utc(c.AuthInfo2.Expires)}
		}
		out.Domains = append(out.Domains, sd)
	}
	sort.Slice(out.Domains, func(i, j int) bool { return out.Domains[i].Name < out.Domains[j].Name })
	out.Queues = r.exportQueuesLocked()
	return out, nil
}

func exportVerification(in []Verification) []seed.Verification {
	var out []seed.Verification
	for _, v := range in {
		out = append(out, seed.Verification{
			VerifiedClaim: append([]string(nil), v.Claims...), VerificationResult: v.Result,
			VerificationReference: v.Reference, VerificationTimestamp: v.Timestamp.UTC(),
			VerificationEvidence: v.Evidence, VerificationMethod: v.Method, TrustFramework: v.TrustFramework,
		})
	}
	return out
}

func utc(t time.Time) time.Time {
	if t.IsZero() {
		return t
	}
	return t.UTC()
}

// Policy returns a copy of the failing lists.
func (r *Registry) Policy() Policy {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.policy.clone()
}

// SetPolicy replaces both lists; it affects subsequent CREATE/UPDATE only.
func (r *Registry) SetPolicy(p Policy) error {
	norm := func(in []string) []string {
		var out []string
		for _, s := range in {
			if n := normName(s); n != "" {
				out = append(out, n)
			}
		}
		return out
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.policy = Policy{FailingNameservers: norm(p.FailingNameservers), FailingDomains: norm(p.FailingDomains)}
	return nil
}

func cloneSeed(s *seed.Seed) seed.Seed {
	c := *s
	if s.Policy != nil {
		p := *s.Policy
		p.FailingNameservers = append([]string(nil), p.FailingNameservers...)
		p.FailingDomains = append([]string(nil), p.FailingDomains...)
		c.Policy = &p
	}
	c.Contacts = append([]seed.Contact(nil), s.Contacts...)
	c.Domains = append([]seed.Domain(nil), s.Domains...)
	if s.Queues != nil {
		c.Queues = make(map[string][]seed.QueueMsg, len(s.Queues))
		for k, v := range s.Queues {
			ms := make([]seed.QueueMsg, len(v))
			for i, m := range v {
				m.Fields = append([]seed.QueueField(nil), m.Fields...)
				ms[i] = m
			}
			c.Queues[k] = ms
		}
	}
	return c
}
