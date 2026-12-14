package store

import (
	"fmt"
	"net/netip"
	"slices"
	"strings"
)

// HostAddrInput is one host:addr element; IP is the ip attribute as sent ("" means v4).
type HostAddrInput struct{ IP, Value string }

// HostCreate is the input for CreateHost.
type HostCreate struct {
	Name  string
	Addrs []HostAddrInput
}

// HostUpdate is the input for UpdateHost.
type HostUpdate struct {
	Name                 string
	AddAddrs, RemAddrs   []HostAddrInput
	AddStatus, RemStatus []string
	NewName              *string // chg/name; nil = no rename
}

func parseHostAddr(a HostAddrInput) (netip.Addr, error) {
	ip, err := netip.ParseAddr(strings.TrimSpace(a.Value))
	if err != nil {
		return netip.Addr{}, errf(KindSyntax, a.Value, "invalid IP address")
	}
	if ip.Zone() != "" {
		return netip.Addr{}, errf(KindSyntax, a.Value, "IP address must not carry a zone")
	}
	if ip.Is4In6() {
		return netip.Addr{}, errf(KindSyntax, a.Value, "IPv4-mapped IPv6 address not allowed")
	}
	switch a.IP {
	case "", "v4":
		if !ip.Is4() {
			return netip.Addr{}, errf(KindSyntax, a.Value, `address does not match ip="v4"`)
		}
	case "v6":
		if !ip.Is6() {
			return netip.Addr{}, errf(KindSyntax, a.Value, `address does not match ip="v6"`)
		}
	default:
		return netip.Addr{}, errf(KindSyntax, a.IP, `ip must be "v4" or "v6"`)
	}
	return ip, nil
}

func parseHostAddrs(in []HostAddrInput) ([]netip.Addr, error) {
	var out []netip.Addr
	for _, a := range in {
		ip, err := parseHostAddr(a)
		if err != nil {
			return nil, err
		}
		out = append(out, ip)
	}
	return out, nil
}

func sortAddrs(a []netip.Addr) {
	slices.SortFunc(a, func(x, y netip.Addr) int {
		if x.Is4() != y.Is4() {
			if x.Is4() {
				return -1
			}
			return 1
		}
		return x.Compare(y)
	})
}

// glue applies the RFC 5732 subordinate-host rules (D-02..D-05). Caller holds r.mu.
func (r *Registry) glue(clID, name string, addrs []netip.Addr, update bool) error {
	parent := r.parentOf(name)
	if parent != "" {
		if contains(r.domains[parent].Statuses, "pendingDelete") {
			return errf(KindProhibited, parent, "parent domain "+parent+" is pending delete")
		}
		if r.domains[parent].ClID != clID {
			return errf(KindNotSponsor, parent, "only the sponsor of parent domain "+parent+" may create or update its subordinate hosts")
		}
		if len(addrs) == 0 {
			if update {
				return errf(KindAssociation, name, "internal host under "+parent+" must keep at least one address")
			}
			return errf(KindMissing, "host:addr", "subordinate host under "+parent+" needs at least one address")
		}
		return nil
	}
	if zone := r.servedZoneOf(name); zone != "" {
		cand := candidateParent(name, zone)
		return errf(KindNotFound, cand, "parent domain "+cand+" does not exist")
	}
	if len(addrs) > 0 {
		return errf(KindPolicy, name, "external host (parent domain not in this registry) cannot carry addresses")
	}
	return nil
}

// CreateHost stores a new host.
func (r *Registry) CreateHost(clID string, in HostCreate) (Host, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.clock.Now()
	r.expireLocked(now)
	if strings.TrimSpace(in.Name) == "" {
		return Host{}, errf(KindMissing, "host:name", "host name is required")
	}
	name, err := NormalizeName(in.Name)
	if err != nil {
		return Host{}, err
	}
	addrs, err := parseHostAddrs(in.Addrs)
	if err != nil {
		return Host{}, err
	}
	for i, a := range addrs {
		if slices.Contains(addrs[:i], a) {
			return Host{}, errf(KindPolicy, in.Addrs[i].Value, "duplicate address")
		}
	}
	if _, ok := r.hosts[name]; ok {
		return Host{}, errf(KindExists, name, "host already exists")
	}
	if err := r.glue(clID, name, addrs, false); err != nil {
		return Host{}, err
	}
	if err := r.checkLimit(); err != nil {
		return Host{}, err
	}
	r.nextHost++
	sortAddrs(addrs)
	h := &Host{Name: name, ROID: fmt.Sprintf("H%d-MOCK", r.nextHost), Addrs: addrs, ClID: clID, CrID: clID, CrDate: now}
	r.hosts[name] = h
	return cloneHost(h), nil
}

// CheckHosts reports availability for each distinct name, in first-seen order.
func (r *Registry) CheckHosts(names []string) []CheckResult {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.clock.Now()
	r.expireLocked(now)
	var out []CheckResult
	seen := map[string]bool{}
	for _, raw := range names {
		if raw == "" || seen[raw] {
			continue
		}
		seen[raw] = true
		n, err := NormalizeName(raw)
		switch {
		case err != nil:
			out = append(out, CheckResult{Name: raw, Reason: "invalid name"})
		case r.hosts[n] != nil:
			out = append(out, CheckResult{Name: raw, Reason: "In use"})
		default:
			out = append(out, CheckResult{Name: raw, Avail: true})
		}
	}
	return out
}

// InfoHost returns a copy of a host; any registrar may query any host.
func (r *Registry) InfoHost(name string) (Host, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.clock.Now()
	r.expireLocked(now)
	n, err := NormalizeName(name)
	if err != nil {
		return Host{}, err
	}
	h, ok := r.hosts[n]
	if !ok {
		return Host{}, errf(KindNotFound, n, "host does not exist")
	}
	out := cloneHost(h)
	out.Linked = r.hostLinked(h)
	return out, nil
}

// UpdateHost applies add/rem/chg to a host; nothing is mutated on error.
func (r *Registry) UpdateHost(clID string, in HostUpdate) (Host, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.clock.Now()
	r.expireLocked(now)
	name, err := NormalizeName(in.Name)
	if err != nil {
		return Host{}, err
	}
	h, ok := r.hosts[name]
	if !ok {
		return Host{}, errf(KindNotFound, name, "host does not exist")
	}
	if h.ClID != clID {
		return Host{}, errf(KindNotSponsor, name, "only the sponsoring registrar may update this host")
	}
	if err := checkProhibited(h.Statuses, OpUpdate, in.RemStatus); err != nil {
		return Host{}, err
	}
	if len(in.AddAddrs) == 0 && len(in.RemAddrs) == 0 && len(in.AddStatus) == 0 && len(in.RemStatus) == 0 && in.NewName == nil {
		return Host{}, errf(KindMissing, "host:chg", "update needs at least one of add, rem or chg")
	}
	add, err := parseHostAddrs(in.AddAddrs)
	if err != nil {
		return Host{}, err
	}
	rem, err := parseHostAddrs(in.RemAddrs)
	if err != nil {
		return Host{}, err
	}
	for i, a := range rem {
		if !slices.Contains(h.Addrs, a) {
			return Host{}, errf(KindPolicy, in.RemAddrs[i].Value, "address is not set on this host")
		}
	}
	for i, a := range add {
		if slices.Contains(h.Addrs, a) && !slices.Contains(rem, a) {
			return Host{}, errf(KindPolicy, in.AddAddrs[i].Value, "address is already set on this host")
		}
	}
	statuses, err := applyStatusChange(h.Statuses, in.AddStatus, in.RemStatus, HostClientStatuses)
	if err != nil {
		return Host{}, err
	}
	finalName := name
	if in.NewName != nil {
		nn, err := NormalizeName(*in.NewName)
		if err != nil {
			return Host{}, err
		}
		if nn != name {
			if _, exists := r.hosts[nn]; exists {
				return Host{}, errf(KindExists, nn, "host already exists")
			}
			finalName = nn
		}
	}
	var final []netip.Addr
	for _, a := range h.Addrs {
		if !slices.Contains(rem, a) {
			final = append(final, a)
		}
	}
	for _, a := range add {
		if !slices.Contains(final, a) {
			final = append(final, a)
		}
	}
	sortAddrs(final)
	if err := r.glue(clID, finalName, final, true); err != nil {
		return Host{}, err
	}
	h.Statuses = statuses
	h.Addrs = final
	h.UpID = clID
	h.UpDate = now
	if finalName != name {
		delete(r.hosts, name)
		h.Name = finalName
		r.hosts[finalName] = h
	}
	out := cloneHost(h)
	out.Linked = r.hostLinked(h)
	return out, nil
}

// DeleteHost removes a host. Hosts used as nameservers cannot be deleted (2305, D-14).
func (r *Registry) DeleteHost(clID, name string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.clock.Now()
	r.expireLocked(now)
	n, err := NormalizeName(name)
	if err != nil {
		return err
	}
	h, ok := r.hosts[n]
	if !ok {
		return errf(KindNotFound, n, "host does not exist")
	}
	if h.ClID != clID {
		return errf(KindNotSponsor, n, "only the sponsoring registrar may delete this host")
	}
	if err := checkProhibited(h.Statuses, OpDelete, nil); err != nil {
		return err
	}
	if d := firstRef(r.hostRefs[h]); d != "" {
		return errf(KindAssociation, d, "host is a nameserver of domain "+d)
	}
	delete(r.hosts, n)
	return nil
}
