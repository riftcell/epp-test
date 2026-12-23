package store

import (
	"slices"
	"strconv"
	"time"
)

// TransferView is the race-safe copy of a transfer record, rendered as domain:trnData (RFC 5731 §3.2.4).
type TransferView struct {
	Name, Status, ReID, AcID string
	ReDate, AcDate, ExDate   time.Time
	Contact                  bool // true: Name holds a contact id, rendered as contact:trnData; ExDate unused
}

// Message is one poll queue entry (D-19). ID and QDate are assigned by the registry.
type Message struct {
	ID       int
	QDate    time.Time
	Text     string
	Transfer *TransferView // rendered as domain:trnData when set
	Pan      *PanView      // rendered as domain:panData when set (purge/restore results)
	ResData  string        // trusted raw resData XML for Enqueue (tests, Phase 12 admin); ignored when Transfer is set
	Ext      string        // trusted raw extension XML, rendered inside <extension> after resData
}

// MsgID returns the wire msgID.
func (m Message) MsgID() string { return strconv.Itoa(m.ID) }

func cloneMessage(m Message) Message {
	if m.Transfer != nil {
		t := *m.Transfer
		m.Transfer = &t
	}
	if m.Pan != nil {
		p := *m.Pan
		m.Pan = &p
	}
	return m
}

// enqueueLocked appends m to clID's queue. A full queue drops m, logs it and returns false; registry state
// never depends on queue capacity (D-21). m.QDate zero means now. Caller holds r.mu (write).
func (r *Registry) enqueueLocked(clID string, m Message, now time.Time) bool {
	if r.maxQueue > 0 && len(r.queues[clID]) >= r.maxQueue {
		r.logf("mock-epp-server: poll queue for %s is full (max-queue %d); dropping message %q", clID, r.maxQueue, m.Text)
		return false
	}
	r.nextMsg++
	m = cloneMessage(m)
	m.ID = r.nextMsg
	if m.QDate.IsZero() {
		m.QDate = now
	}
	r.queues[clID] = append(r.queues[clID], m)
	return true
}

// Enqueue adds an arbitrary message to clID's queue (D-22, the in-process API like SetServerStatus). ID and
// QDate are assigned (QDate = virtual now). A full queue returns KindLimit and nothing changes.
func (r *Registry) Enqueue(clID string, m Message) (Message, error) {
	m.QDate = time.Time{}
	return r.EnqueueDated(clID, m)
}

// EnqueueDated is Enqueue honouring m.QDate when it is set (zero means virtual now); the ID is always assigned.
func (r *Registry) EnqueueDated(clID string, m Message) (Message, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.clock.Now()
	r.expireLocked(now)
	if clID == "" {
		return Message{}, errf(KindMissing, "clID", "clID is required")
	}
	m.ID = 0
	if !r.enqueueLocked(clID, m, now) {
		return Message{}, errf(KindLimit, strconv.Itoa(r.maxQueue), "poll queue is full (max-queue)")
	}
	q := r.queues[clID]
	return cloneMessage(q[len(q)-1]), nil
}

// PollReq returns the oldest message in clID's queue and the queue length; ok is false when empty (D-17).
func (r *Registry) PollReq(clID string) (head Message, count int, ok bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.clock.Now()
	r.expireLocked(now)
	q := r.queues[clID]
	if len(q) == 0 {
		return Message{}, 0, false
	}
	return cloneMessage(q[0]), len(q), true
}

// PollAck removes the head message when msgID equals its MsgID() and returns the remaining count.
// Any other msgID is KindNotFound (2303): ack is head-only (D-18). msgID is compared as a string.
func (r *Registry) PollAck(clID, msgID string) (remaining int, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.clock.Now()
	r.expireLocked(now)
	q := r.queues[clID]
	if len(q) == 0 {
		return 0, errf(KindNotFound, msgID, "no message with this msgID (queue is empty)")
	}
	if msgID != q[0].MsgID() {
		return len(q), errf(KindNotFound, msgID, "only the oldest message (msgID "+q[0].MsgID()+") can be acknowledged")
	}
	q = slices.Delete(slices.Clone(q), 0, 1)
	if len(q) == 0 {
		delete(r.queues, clID)
	} else {
		r.queues[clID] = q
	}
	return len(q), nil
}

// QueueHead reports clID's queue length and head msgID ("" when empty), for msgQ piggyback (D-24).
func (r *Registry) QueueHead(clID string) (count int, headID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.clock.Now()
	r.expireLocked(now)
	q := r.queues[clID]
	if len(q) == 0 {
		return 0, ""
	}
	return len(q), q[0].MsgID()
}
