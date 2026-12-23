package store

import (
	"slices"
	"strings"
)

// lockStatuses are the server statuses a registry lock owns (Phase 31 D-03).
var lockStatuses = []string{"serverDeleteProhibited", "serverTransferProhibited", "serverUpdateProhibited"}

// LockDomain applies a registry lock: it adds whichever of the three lock statuses are missing, records which it
// added and queues one registry_lock message to the sponsor.
func (r *Registry) LockDomain(domain string) error {
	return r.registryChange(domain, true, true)
}

// UnlockDomain lifts a registry lock, removing only the statuses the lock added, and queues one registry_unlock message.
func (r *Registry) UnlockDomain(domain string) error {
	return r.registryChange(domain, true, false)
}

// SuspendDomain suspends a domain with serverHold and queues one suspend message.
func (r *Registry) SuspendDomain(domain string) error {
	return r.registryChange(domain, false, true)
}

// ReinstateDomain lifts a suspension and queues one reinstate message.
func (r *Registry) ReinstateDomain(domain string) error {
	return r.registryChange(domain, false, false)
}

func (r *Registry) registryChange(domain string, lock, apply bool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.clock.Now()
	r.expireLocked(now)
	n, err := NormalizeName(domain)
	if err != nil {
		return err
	}
	d, ok := r.domains[n]
	if !ok {
		return errf(KindNotFound, n, "domain does not exist")
	}
	nd := cloneDomain(d)
	var class PollEvents
	var key, text string
	var changed []string
	switch {
	case lock && apply:
		if d.RegistryLock {
			return errf(KindPolicy, n, "domain is already registry locked")
		}
		if contains(d.Statuses, "pendingDelete") {
			return errf(KindProhibited, "pendingDelete", "serverDeleteProhibited cannot be combined with pendingDelete (RFC 5731 §2.3)")
		}
		for _, s := range lockStatuses {
			if !contains(nd.Statuses, s) {
				nd.Statuses = append(nd.Statuses, s)
				changed = append(changed, s)
			}
		}
		nd.RegistryLock, nd.LockAdded = true, changed
		class, key, text = PollRegistryLock, "registry_lock", "Registry lock applied to domain "+n+"."
	case lock:
		if !d.RegistryLock {
			return errf(KindPolicy, n, "domain is not registry locked")
		}
		changed = slices.Clone(d.LockAdded)
		nd.Statuses = slices.DeleteFunc(nd.Statuses, func(s string) bool { return contains(changed, s) })
		nd.RegistryLock, nd.LockAdded = false, nil
		class, key, text = PollRegistryUnlock, "registry_unlock", "Registry lock lifted from domain "+n+"."
	case apply:
		if d.Suspended {
			return errf(KindPolicy, n, "domain is already suspended")
		}
		if !contains(nd.Statuses, "serverHold") {
			nd.Statuses = append(nd.Statuses, "serverHold")
			nd.HoldAdded = true
		}
		nd.Suspended = true
		class, key, text = PollSuspend, "suspend", "Domain "+n+" suspended by the registry."
	default:
		if !d.Suspended {
			return errf(KindPolicy, n, "domain is not suspended")
		}
		if d.HoldAdded && d.Case != nil && d.Case.Held {
			// the verification case keeps the hold and now owns it
			c := *d.Case
			c.HoldAdded = true
			nd.Case = &c
		} else if d.HoldAdded {
			nd.Statuses = slices.DeleteFunc(nd.Statuses, func(s string) bool { return s == "serverHold" })
		}
		nd.Suspended, nd.HoldAdded = false, false
		class, key, text = PollReinstate, "reinstate", "Domain "+n+" reinstated by the registry."
	}
	slices.Sort(nd.Statuses)
	slices.Sort(nd.LockAdded)
	r.unlinkDomain(d)
	r.domains[nd.Name] = nd
	r.linkDomain(nd)
	if r.hasPollTemplate(key) {
		vars := map[string]string{"name": nd.Name, "date": ymd(now), "registrar": nd.ClID}
		if lock {
			vars["status"] = strings.Join(changed, ",")
		}
		text = r.pollText(key, text, vars)
	}
	var pan *PanView
	if r.pollEventPanData {
		pan = &PanView{Name: nd.Name, Result: true, Date: now}
	}
	r.pollTo(class, PollEventData{Class: key, Domain: nd.Name, Statuses: changed}, nd.ClID, text, pan, now)
	return nil
}
