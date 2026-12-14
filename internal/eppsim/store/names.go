package store

import (
	"slices"
	"strings"

	"github.com/riftcell/epp-test/pkg/registrar"
)

// NormalizeName returns the stored A-label form of a domain or host name (D-13, STATE-06).
func NormalizeName(raw string) (string, error) {
	n := strings.TrimSpace(raw)
	if n == "" {
		return "", errf(KindSyntax, raw, "empty name")
	}
	ace, err := registrar.NormalizeToACE(n)
	if err != nil {
		return "", errf(KindSyntax, raw, "invalid name: IDN/ACE conversion failed")
	}
	ace = strings.ToLower(ace)
	if strings.HasSuffix(ace, ".") {
		return "", errf(KindSyntax, raw, "invalid name: trailing dot")
	}
	if len(ace) > 253 {
		return "", errf(KindSyntax, raw, "invalid name: longer than 253 characters")
	}
	for _, l := range strings.Split(ace, ".") {
		if l == "" {
			return "", errf(KindSyntax, raw, "invalid name: empty label")
		}
		if len(l) > 63 {
			return "", errf(KindSyntax, raw, "invalid name: label longer than 63 characters")
		}
	}
	return ace, nil
}

// parentOf returns the longest proper suffix of name that is a stored domain, or "". Caller holds r.mu.
func (r *Registry) parentOf(name string) string {
	for rest := name; ; {
		_, after, ok := strings.Cut(rest, ".")
		if !ok {
			return ""
		}
		if _, found := r.domains[after]; found {
			return after
		}
		rest = after
	}
}

// zones returns served TLDs unioned with the zones of stored domains. Caller holds r.mu.
func (r *Registry) zones() []string {
	z := slices.Clone(r.servedTLDs)
	for n := range r.domains {
		if _, after, ok := strings.Cut(n, "."); ok {
			z = append(z, after)
		}
	}
	slices.Sort(z)
	return slices.Compact(z)
}

// servedZoneOf returns the longest zone that is a proper suffix of name, or "". Caller holds r.mu.
func (r *Registry) servedZoneOf(name string) string {
	best := ""
	for _, z := range r.zones() {
		if strings.HasSuffix(name, "."+z) && len(z) > len(best) {
			best = z
		}
	}
	return best
}

// candidateParent returns the label immediately left of zone plus zone.
func candidateParent(name, zone string) string {
	rest := strings.TrimSuffix(name, "."+zone)
	if i := strings.LastIndex(rest, "."); i >= 0 {
		rest = rest[i+1:]
	}
	return rest + "." + zone
}
