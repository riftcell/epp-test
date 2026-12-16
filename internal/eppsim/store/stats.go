package store

// Stats are object and queue counts for observability.
type Stats struct{ Domains, Contacts, Hosts, PollDepth int }

// Stats returns object counts under the read lock only. It never settles or expires anything, so a scrape cannot
// change registry state, consume message IDs or advance the PRNG.
func (r *Registry) Stats() Stats {
	r.mu.RLock()
	defer r.mu.RUnlock()
	st := Stats{Domains: len(r.domains), Contacts: len(r.contacts), Hosts: len(r.hosts)}
	for _, q := range r.queues {
		st.PollDepth += len(q)
	}
	return st
}
