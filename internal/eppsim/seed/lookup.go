package seed

import "github.com/riftcell/epp-test/internal/eppsim/store"

// lookupKey normalises a domain or host name the way the store does:
// case-folded, IDN converted to ACE, trailing dot ignored.
func lookupKey(name string) string {
	if k, err := store.NormalizeName(name); err == nil {
		return k
	}
	k := normName(name)
	if k2, err := store.NormalizeName(k); err == nil {
		return k2
	}
	return k
}

// Domain returns the domain with the given name. Names are matched
// case-insensitively and ignoring a trailing dot. A missing domain, or a nil
// receiver, returns the zero value and false. The State(registrar) authInfo
// masking is unchanged.
func (s *Seed) Domain(name string) (Domain, bool) {
	if s == nil {
		return Domain{}, false
	}
	want := lookupKey(name)
	for _, d := range s.Domains {
		if lookupKey(d.Name) == want {
			return d, true
		}
	}
	return Domain{}, false
}

// Contact returns the contact with the given id. Contact IDs are matched
// exactly (no case folding), as the store keys contacts by raw id. A missing
// contact, or a nil receiver, returns the zero value and false.
func (s *Seed) Contact(id string) (Contact, bool) {
	if s == nil {
		return Contact{}, false
	}
	for _, c := range s.Contacts {
		if c.ID == id {
			return c, true
		}
	}
	return Contact{}, false
}

// Host returns the host with the given name. Names are matched
// case-insensitively and ignoring a trailing dot. A missing host, or a nil
// receiver, returns the zero value and false.
func (s *Seed) Host(name string) (Host, bool) {
	if s == nil {
		return Host{}, false
	}
	want := lookupKey(name)
	for _, h := range s.Hosts {
		if lookupKey(h.Name) == want {
			return h, true
		}
	}
	return Host{}, false
}
