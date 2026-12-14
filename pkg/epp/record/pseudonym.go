package record

import (
	"fmt"
	"net/netip"
	"sort"
	"strings"
)

// idTable hands out stable pseudonyms in first-seen order.
type idTable struct {
	m      map[string]string
	issued map[string]bool
	n      int
}

func newIDTable() *idTable { return &idTable{m: map[string]string{}, issued: map[string]bool{}} }

// get returns the pseudonym of o. Candidates already used for a different original are
// skipped (collision bump); an original equal to its own next candidate maps to itself,
// which keeps redaction idempotent.
func (t *idTable) get(o string, format func(n int) string) string {
	if p, ok := t.m[o]; ok {
		return p
	}
	for {
		t.n++
		cand := format(t.n)
		if cand != o {
			if _, isKey := t.m[cand]; isKey || t.issued[cand] {
				continue
			}
		} else if t.issued[cand] {
			continue
		}
		t.m[o] = cand
		t.issued[cand] = true
		return cand
	}
}

// pseudonyms holds every in-memory map of one recording. Nothing here is ever serialised.
type pseudonyms struct {
	pws, cids, clids, domains, hosts, labels, ips *idTable
	pii                                           map[class]*idTable
	seen                                          map[string]string // original -> pseudonym, for SCRUB
}

func newPseudonyms() *pseudonyms {
	return &pseudonyms{
		pws: newIDTable(), cids: newIDTable(), clids: newIDTable(), domains: newIDTable(),
		hosts: newIDTable(), labels: newIDTable(), ips: newIDTable(),
		pii:  map[class]*idTable{},
		seen: map[string]string{},
	}
}

func (p *pseudonyms) pw(v string) string {
	return p.pws.get(v, func(n int) string { return fmt.Sprintf("REDACTED-%d", n) })
}

func (p *pseudonyms) cid(v string) string {
	out := p.cids.get(v, func(n int) string { return fmt.Sprintf("c-%d", n) })
	p.seen[v] = out
	return out
}

func (p *pseudonyms) clid(v string) string {
	out := p.clids.get(v, func(n int) string { return fmt.Sprintf("r-%d", n) })
	p.seen[v] = out
	return out
}

func (p *pseudonyms) piiTable(c class) *idTable {
	t, ok := p.pii[c]
	if !ok {
		t = newIDTable()
		p.pii[c] = t
	}
	return t
}

// piiOf returns the synthetic replacement for contact personal data.
func (p *pseudonyms) piiOf(c class, v string) string {
	switch c { //nolint:exhaustive // only PII classes reach here
	case clPIISP:
		return "ST"
	case clPIIPC:
		return "00000"
	case clPIIExt:
		return "1"
	}
	var f func(n int) string
	switch c { //nolint:exhaustive // only PII classes reach here
	case clPIIName:
		f = func(n int) string { return fmt.Sprintf("Person %d", n) }
	case clPIIOrg:
		f = func(n int) string { return fmt.Sprintf("Org %d", n) }
	case clPIIStreet:
		f = func(n int) string { return fmt.Sprintf("Street %d", n) }
	case clPIICity:
		f = func(n int) string { return fmt.Sprintf("City %d", n) }
	case clPIIVoice, clPIIFax:
		f = func(n int) string { return fmt.Sprintf("+1.555%07d", n) }
	case clPIIEmail:
		f = func(n int) string { return fmt.Sprintf("user%d@example.invalid", n) }
	default:
		return "REDACTED"
	}
	return p.piiTable(c).get(v, f)
}

// registrableKey returns the mapping key of a name.
// Decision UD-03 (user-confirmed, RESEARCH open question 5): last two labels, no public-suffix
// list, so foo.co.uk and bar.co.uk both key on co.uk; isolated so it is cheap to replace.
func registrableKey(name string) string {
	name = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(name)), ".")
	labels := strings.Split(name, ".")
	if len(labels) <= 2 {
		return name
	}
	return strings.Join(labels[len(labels)-2:], ".")
}

func (p *pseudonyms) domainKey(key string) string {
	return p.domains.get(key, func(n int) string {
		tld := key
		if i := strings.LastIndexByte(key, '.'); i >= 0 {
			tld = key[i+1:]
		}
		if tld == "" {
			tld = "invalid"
		}
		return fmt.Sprintf("d%d.example.%s", n, tld)
	})
}

func (p *pseudonyms) domain(v string) string {
	out := p.domainKey(registrableKey(v))
	p.seen[strings.TrimSpace(v)] = out
	return out
}

func (p *pseudonyms) host(v string) string {
	name := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(v)), ".")
	key := registrableKey(name)
	dom := p.domainKey(key)
	out := dom
	if name != key {
		var labels []string
		for _, l := range strings.Split(strings.TrimSuffix(name, "."+key), ".") {
			if strings.HasPrefix(l, "ns") || strings.HasPrefix(l, "dns") || l == "www" {
				labels = append(labels, l)
				continue
			}
			labels = append(labels, p.labels.get(l, func(n int) string { return fmt.Sprintf("h%d", n) }))
		}
		out = strings.Join(labels, ".") + "." + dom
	}
	p.seen[strings.TrimSpace(v)] = out
	return out
}

func (p *pseudonyms) ip(v string) string {
	a, err := netip.ParseAddr(strings.TrimSpace(v))
	if err != nil {
		return "REDACTED"
	}
	a = a.Unmap()
	return p.ips.get(a.String(), func(n int) string {
		if a.Is4() {
			return fmt.Sprintf("192.0.2.%d", (n-1)%254+1)
		}
		return fmt.Sprintf("2001:db8::%x", n)
	})
}

// scrub replaces known originals (contact ids, clIDs, names) in free text by their pseudonyms,
// whole-token and longest first.
func (p *pseudonyms) scrub(s string) string {
	if len(p.seen) == 0 {
		return s
	}
	keys := make([]string, 0, len(p.seen))
	for k := range p.seen {
		if k != "" {
			keys = append(keys, k)
		}
	}
	sort.Slice(keys, func(i, j int) bool {
		if len(keys[i]) != len(keys[j]) {
			return len(keys[i]) > len(keys[j])
		}
		return keys[i] < keys[j]
	})
	// Replace in one pass via placeholders is overkill; replace longest first on token boundaries.
	var b strings.Builder
	i := 0
	for i < len(s) {
		matched := false
		if i == 0 || !tokenByte(s[i-1]) {
			for _, k := range keys {
				if strings.HasPrefix(s[i:], k) && tokenEnd(s, i+len(k)) {
					b.WriteString(p.seen[k])
					i += len(k)
					matched = true
					break
				}
			}
		}
		if !matched {
			b.WriteByte(s[i])
			i++
		}
	}
	return b.String()
}

func tokenByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.'
}

func tokenEnd(s string, j int) bool {
	if j >= len(s) {
		return true
	}
	c := s[j]
	if c == '.' {
		return j+1 >= len(s) || !tokenByte(s[j+1])
	}
	return !tokenByte(c)
}
