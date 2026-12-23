package rrisim

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/riftcell/epp-test/internal/rrisim/seed"
)

// QueueTypes lists the message types a RegAcc queue can hold (DENIC queue
// overview), lowercase. ContactVerificationRequired and DomainStatusUpdate
// are not readable and therefore not accepted.
var QueueTypes = []string{"authinfo2delete", "authinfo2notify", "authinfoexpire", "chprovauthinfo", "domaindelete", "expire", "expirewarning", "contactdelete"}

const queueIDFmt = "00000000-0000-4000-8000-%012x"

func validQueueType(t string) bool {
	t = strings.ToLower(t)
	for _, q := range QueueTypes {
		if q == t {
			return true
		}
	}
	return false
}

// enqueueLocked appends a message to the RegAcc queue; the caller holds mu.
// The id is derived deterministically from a sequence number, never from the
// wall clock.
func (r *Registry) enqueueLocked(regacc, typ string, t time.Time, domain, ace string, extra ...KV) QueueMsg {
	var id string
	for {
		r.queueSeq++
		id = fmt.Sprintf(queueIDFmt, r.queueSeq)
		if !r.queueIDExistsLocked(regacc, id) {
			break
		}
	}
	m := QueueMsg{ID: id, Type: strings.ToLower(typ), Time: t.UTC(), Domain: domain, ACE: ace,
		Fields: append([]KV(nil), extra...), Seq: r.queueSeq}
	r.queues[regacc] = append(r.queues[regacc], m)
	return m
}

func (r *Registry) queueIDExistsLocked(regacc, id string) bool {
	for _, m := range r.queues[regacc] {
		if m.ID == id {
			return true
		}
	}
	return false
}

func queueLess(a, b QueueMsg) bool {
	if !a.Time.Equal(b.Time) {
		return a.Time.Before(b.Time)
	}
	return a.Seq < b.Seq
}

// loadQueues builds the queue store from a seed section.
func loadQueues(in map[string][]seed.QueueMsg) (map[string][]QueueMsg, int64) {
	out := map[string][]QueueMsg{}
	var seq int64
	regaccs := make([]string, 0, len(in))
	for k := range in {
		regaccs = append(regaccs, k)
	}
	sort.Strings(regaccs)
	for _, ra := range regaccs {
		src := append([]seed.QueueMsg(nil), in[ra]...)
		sort.SliceStable(src, func(i, j int) bool {
			if !src[i].Time.Equal(src[j].Time) {
				return src[i].Time.Before(src[j].Time)
			}
			return src[i].ID < src[j].ID
		})
		for _, m := range src {
			seq++
			qm := QueueMsg{ID: m.ID, Type: strings.ToLower(m.Type), Time: m.Time.UTC(),
				Domain: m.Domain, ACE: m.ACE, Seq: seq}
			for _, f := range m.Fields {
				qm.Fields = append(qm.Fields, KV{Key: f.K, Value: f.V})
			}
			out[ra] = append(out[ra], qm)
			// Keep generated ids from colliding with seeded ones.
			var n int64
			if len(m.ID) == 36 && strings.HasPrefix(m.ID, "00000000-0000-4000-8000-") {
				if v, err := strconv.ParseInt(m.ID[24:], 16, 64); err == nil {
					n = v
				}
			}
			if n > seq {
				seq = n
			}
		}
	}
	return out, seq
}

// exportQueuesLocked renders the queues for State; caller holds mu.
func (r *Registry) exportQueuesLocked() map[string][]seed.QueueMsg {
	var out map[string][]seed.QueueMsg
	for ra, msgs := range r.queues {
		if len(msgs) == 0 {
			continue
		}
		sorted := append([]QueueMsg(nil), msgs...)
		sort.SliceStable(sorted, func(i, j int) bool { return queueLess(sorted[i], sorted[j]) })
		if out == nil {
			out = map[string][]seed.QueueMsg{}
		}
		for _, m := range sorted {
			sm := seed.QueueMsg{ID: m.ID, Type: m.Type, Time: m.Time.UTC(), Domain: m.Domain, ACE: m.ACE}
			for _, f := range m.Fields {
				sm.Fields = append(sm.Fields, seed.QueueField{K: f.Key, V: f.Value})
			}
			out[ra] = append(out[ra], sm)
		}
	}
	return out
}

// queueView returns the caller's messages (optionally of one type) sorted by
// (Time, Seq). A non-nil Failure means the msgtype was inadmissible.
func (r *Registry) queueView(q Request) ([]QueueMsg, *Response) {
	typ := strings.ToLower(q.first("msgtype"))
	if typ != "" && !validQueueType(typ) {
		f := withCTID(q, Failure(CodeQueueTypeBad))
		return nil, &f
	}
	var out []QueueMsg
	for _, m := range r.queues[q.RegAcc] {
		if typ == "" || m.Type == typ {
			out = append(out, m)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return queueLess(out[i], out[j]) })
	return out, nil
}

// QueueRead returns the oldest message of the caller without removing it.
func (r *Registry) QueueRead(q Request) Response {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.settleLocked(r.Now())
	msgs, f := r.queueView(q)
	if f != nil {
		return *f
	}
	if len(msgs) == 0 {
		return withCTID(q, Response{Result: "success", Fields: []KV{{"Msgcnt", "0"}}})
	}
	m := msgs[0]
	fields := []KV{{"Msgcnt", strconv.Itoa(len(msgs))}, {"Msgtime", ts(m.Time)},
		{"Msgid", m.ID}, {"Msgtype", m.Type}}
	if m.Domain != "" {
		fields = append(fields, KV{"Domain", m.Domain})
	}
	if m.ACE != "" {
		fields = append(fields, KV{"Domain-ace", m.ACE})
	}
	fields = append(fields, m.Fields...)
	return withCTID(q, Response{Result: "success", Fields: fields})
}

// QueueDelete removes the oldest message; any other id is refused.
func (r *Registry) QueueDelete(q Request) Response {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.settleLocked(r.Now())
	id := q.first("msgid")
	if id == "" {
		return withCTID(q, Failure(CodeQueueMsgIDMissing))
	}
	msgs, f := r.queueView(q)
	if f != nil {
		return *f
	}
	if len(msgs) == 0 {
		return withCTID(q, Failure(CodeQueueMsgIDUnknown))
	}
	if msgs[0].ID != id {
		for _, m := range msgs[1:] {
			if m.ID == id {
				return withCTID(q, Failure(CodeQueueNotOldest))
			}
		}
		return withCTID(q, Failure(CodeQueueMsgIDUnknown))
	}
	all := r.queues[q.RegAcc]
	for i, m := range all {
		if m.ID == id {
			r.queues[q.RegAcc] = append(all[:i:i], all[i+1:]...)
			break
		}
	}
	return withCTID(q, Response{Result: "success"})
}
