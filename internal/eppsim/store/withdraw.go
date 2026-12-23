package store

import (
	"slices"
)

// WithdrawDomain moves a domain from its sponsor to the configured pseudo-registrar (nic.at withdraw). The
// domain keeps its data, contacts and nameservers; subordinate hosts move with it so a host's sponsor stays its
// parent's. The old sponsor can no longer see the domain (info answers not-sponsor). zd is stored and exported
// but has no effect. Refused (2304) while a transfer, scheduled delete, pendingDelete, RGP or quarantine applies.
func (r *Registry) WithdrawDomain(clID, name string, zd bool) (DomainView, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.clock.Now()
	r.expireLocked(now)
	n, err := NormalizeName(name)
	if err != nil {
		return DomainView{}, err
	}
	d, ok := r.domains[n]
	if !ok {
		return DomainView{}, errf(KindNotFound, n, "domain does not exist")
	}
	if d.ClID != clID {
		return DomainView{}, errf(KindNotSponsor, n, "only the sponsoring registrar may withdraw this domain")
	}
	switch {
	case d.Transfer != nil && d.Transfer.Status == TrPending:
		return DomainView{}, errf(KindProhibited, n, "domain has a pending transfer")
	case !d.DelDate.IsZero():
		return DomainView{}, errf(KindProhibited, n, "domain has a scheduled delete")
	case d.RGP != nil || d.Quarantine != nil || !d.DeleteAt.IsZero() || slices.Contains(d.Statuses, "pendingDelete"):
		return DomainView{}, errf(KindProhibited, n, "domain is being deleted")
	}
	if r.withdrawRegistrar == "" {
		return DomainView{}, errf(KindUnimplemented, n, "withdraw is not configured")
	}
	nd := cloneDomain(d)
	nd.ClID = r.withdrawRegistrar
	nd.Withdrawn = true
	nd.ZD = &zd
	nd.UpID, nd.UpDate = clID, now
	for _, hn := range r.subordinateHosts(d.Name) {
		r.hosts[hn].ClID = r.withdrawRegistrar
	}
	r.unlinkDomain(d)
	r.domains[nd.Name] = nd
	r.linkDomain(nd)
	return r.view(nd), nil
}
