package store

import "slices"

// SetServerStatus adds a server* status to a domain (D-18). It is the in-process API used by Go tests
// now and by Phase 12 seed/admin; clients cannot set server* statuses over EPP (2306).
func (r *Registry) SetServerStatus(domain, status string) error {
	return r.changeServerStatus(domain, status, true)
}

// ClearServerStatus removes a server* status from a domain (D-18).
func (r *Registry) ClearServerStatus(domain, status string) error {
	return r.changeServerStatus(domain, status, false)
}

func (r *Registry) changeServerStatus(domain, status string, set bool) error {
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
	if !contains(ServerStatuses, status) {
		return errf(KindPolicy, status, "only server statuses can be set through this API")
	}
	nd := cloneDomain(d)
	if set {
		if contains(d.Statuses, status) {
			return errf(KindPolicy, status, "status is already set")
		}
		if status == "serverDeleteProhibited" && contains(d.Statuses, "pendingDelete") {
			return errf(KindProhibited, "pendingDelete", "serverDeleteProhibited cannot be combined with pendingDelete (RFC 5731 §2.3)")
		}
		nd.Statuses = append(nd.Statuses, status)
		slices.Sort(nd.Statuses)
	} else {
		if !contains(d.Statuses, status) {
			return errf(KindPolicy, status, "status is not set")
		}
		if d.RegistryLock && contains(d.LockAdded, status) {
			return errf(KindPolicy, status, "status is held by registry lock, use unlock")
		}
		if d.Case != nil && d.Case.HoldAdded && status == "serverHold" {
			return errf(KindPolicy, status, "status is held by verification case")
		}
		if d.Suspended && d.HoldAdded && status == "serverHold" {
			return errf(KindPolicy, status, "status is held by suspension, use reinstate")
		}
		nd.Statuses = slices.DeleteFunc(nd.Statuses, func(s string) bool { return s == status })
	}
	r.unlinkDomain(d)
	r.domains[nd.Name] = nd
	r.linkDomain(nd)
	verb := " removed."
	if set {
		verb = " added."
	}
	text := "Status " + status + verb
	if r.hasPollTemplate("status") {
		action := "removed"
		if set {
			action = "added"
		}
		text = r.pollText("status", text, map[string]string{"name": nd.Name, "date": ymd(now), "registrar": nd.ClID, "status": status, "action": action})
	}
	r.pollTo(PollStatus, PollEventData{Class: "status", Domain: nd.Name, Statuses: []string{status}}, nd.ClID, text, nil, now)
	return nil
}
