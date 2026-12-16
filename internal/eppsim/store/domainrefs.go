package store

import (
	"maps"
	"slices"
	"strings"
)

func cloneDomain(d *Domain) *Domain {
	out := *d
	out.Statuses = slices.Clone(d.Statuses)
	out.Contacts = slices.Clone(d.Contacts)
	out.NS = slices.Clone(d.NS)
	out.DS = slices.Clone(d.DS)
	out.Grace = slices.Clone(d.Grace)
	if d.Transfer != nil {
		t := *d.Transfer
		out.Transfer = &t
	}
	if d.RGP != nil {
		g := *d.RGP
		out.RGP = &g
	}
	return &out
}

func addRef[K comparable](m map[K]map[string]struct{}, key K, name string) {
	set := m[key]
	if set == nil {
		set = map[string]struct{}{}
		m[key] = set
	}
	set[name] = struct{}{}
}

func delRef[K comparable](m map[K]map[string]struct{}, key K, name string) {
	set := m[key]
	delete(set, name)
	if len(set) == 0 {
		delete(m, key)
	}
}

// linkDomain records d in the reverse indexes for its registrant, contacts and nameservers.
func (r *Registry) linkDomain(d *Domain) {
	addRef(r.contactRefs, d.Registrant, d.Name)
	for _, c := range d.Contacts {
		addRef(r.contactRefs, c.ID, d.Name)
	}
	for _, h := range d.NS {
		addRef(r.hostRefs, h, d.Name)
	}
}

// unlinkDomain removes d from the reverse indexes.
func (r *Registry) unlinkDomain(d *Domain) {
	delRef(r.contactRefs, d.Registrant, d.Name)
	for _, c := range d.Contacts {
		delRef(r.contactRefs, c.ID, d.Name)
	}
	for _, h := range d.NS {
		delRef(r.hostRefs, h, d.Name)
	}
}

// firstRef returns the lexicographically first key of set, or "" when empty.
func firstRef(set map[string]struct{}) string {
	s := slices.Sorted(maps.Keys(set))
	if len(s) == 0 {
		return ""
	}
	return s[0]
}

func (r *Registry) contactLinked(id string) bool { return len(r.contactRefs[id]) > 0 }

func (r *Registry) hostLinked(h *Host) bool { return len(r.hostRefs[h]) > 0 }

// subordinateHosts returns the sorted names of hosts whose nearest stored parent domain is domain.
func (r *Registry) subordinateHosts(domain string) []string {
	var out []string
	for name := range r.hosts {
		if r.parentOf(name) == domain {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

// view copies d into a DomainView with rendered statuses. Caller holds r.mu.
func (r *Registry) view(d *Domain) DomainView {
	ns := make([]string, 0, len(d.NS))
	for _, h := range d.NS {
		ns = append(ns, h.Name)
	}
	slices.Sort(ns)
	rgpStatus := ""
	if d.RGP != nil {
		rgpStatus = d.RGP.Status
	}
	var rgpStatuses []string
	if rgpStatus != "" {
		rgpStatuses = []string{rgpStatus}
	} else if len(d.Grace) > 0 {
		rgpStatuses = graceStatuses(d, r.clock.Now())
	}
	return DomainView{
		RGPStatus: rgpStatus, RGPStatuses: rgpStatuses,
		Name: d.Name, ROID: d.ROID, ClID: d.ClID, CrID: d.CrID, UpID: d.UpID,
		CrDate: d.CrDate, UpDate: d.UpDate, ExDate: d.ExDate, TrDate: d.TrDate,
		AuthInfo:   d.AuthInfo,
		Statuses:   DomainStatuses(d.Statuses, len(d.NS)),
		Registrant: d.Registrant,
		Contacts:   slices.Clone(d.Contacts),
		NS:         ns,
		DS:         slices.Clone(d.DS), MaxSigLife: d.MaxSigLife,
	}
}

func sortContacts(cs []DomainContact) {
	slices.SortFunc(cs, func(a, b DomainContact) int {
		if c := strings.Compare(a.Type, b.Type); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
}
