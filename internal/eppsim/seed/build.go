package seed

import (
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/riftcell/epp-test/internal/eppsim/simtime"
	"github.com/riftcell/epp-test/internal/eppsim/store"
)

var periodRe = regexp.MustCompile(`^(\d+)([ym])$`)

type buildErrs []error

func (e *buildErrs) add(kind, key, field string, cause error) {
	*e = append(*e, fmt.Errorf("%s %q: %s: %w", kind, key, field, cause))
}

func (e *buildErrs) addf(kind, key, field, format string, args ...any) {
	e.add(kind, key, field, fmt.Errorf(format, args...))
}

func normName(s string) string { return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(s)), ".") }

// date resolves d, recording an error and returning the fallback on failure; an empty spec returns def.
func (e *buildErrs) date(kind, key, field string, d DateSpec, start, def time.Time) time.Time {
	t, err := d.Resolve(start)
	if err != nil {
		e.add(kind, key, field, err)
		return def
	}
	if t.IsZero() {
		return def
	}
	return t
}

func authOrGenerate(s string) string {
	if s == MaskedAuthInfo {
		return ""
	}
	return s
}

func phone(number, ext string) *store.Phone {
	if number == "" && ext == "" {
		return nil
	}
	return &store.Phone{Number: number, Ext: ext}
}

// Build resolves dates against start (the virtual clock START, never "now"), applies defaults and converts to a
// store.Snapshot. All problems are returned together via errors.Join, each prefixed `<kind> "<key>": <field>: `.
func (s *Seed) Build(start time.Time) (store.Snapshot, error) {
	start = start.UTC()
	var errs buildErrs
	var out store.Snapshot
	contactIDs := map[string]bool{}
	hostNames := map[string]bool{}
	for _, c := range s.Contacts {
		contactIDs[c.ID] = true
	}
	for _, h := range s.Hosts {
		hostNames[normName(h.Name)] = true
	}
	for _, c := range s.Contacts {
		sc := store.SnapContact{
			ID: c.ID, ClID: c.ClID, CrID: c.CrID, UpID: c.UpID,
			CrDate:   errs.date("contact", c.ID, "crDate", c.CrDate, start, start),
			UpDate:   errs.date("contact", c.ID, "upDate", c.UpDate, start, time.Time{}),
			AuthInfo: authOrGenerate(c.AuthInfo), Statuses: c.Statuses, Email: c.Email,
			Voice: phone(c.Voice, c.VoiceExt), Fax: phone(c.Fax, c.FaxExt),
			TrDate: errs.date("contact", c.ID, "trDate", c.TrDate, start, time.Time{}),
		}
		for _, p := range c.PostalInfo {
			sc.Postal = append(sc.Postal, store.PostalInfo{
				Type: p.Type, Name: p.Name, Org: p.Org,
				Addr: store.Addr{Street: p.Addr.Street, City: p.Addr.City, SP: p.Addr.SP, PC: p.Addr.PC, CC: p.Addr.CC},
			})
		}
		if c.Disclose != nil {
			d := &store.Disclose{Flag: c.Disclose.Flag}
			for _, el := range c.Disclose.Elements {
				d.Elements = append(d.Elements, store.DiscloseElement{Local: el.Name, Type: el.Type})
			}
			sc.Disclose = d
		}
		out.Contacts = append(out.Contacts, sc)
	}
	for _, h := range s.Hosts {
		sh := store.SnapHost{
			Name: h.Name, ClID: h.ClID, CrID: h.CrID, UpID: h.UpID,
			CrDate:   errs.date("host", h.Name, "crDate", h.CrDate, start, start),
			UpDate:   errs.date("host", h.Name, "upDate", h.UpDate, start, time.Time{}),
			Statuses: h.Statuses,
		}
		for _, a := range h.Addrs {
			ip, err := netip.ParseAddr(a)
			if err != nil {
				errs.addf("host", h.Name, "addrs", "invalid IP %q", a)
				continue
			}
			sh.Addrs = append(sh.Addrs, ip)
		}
		out.Hosts = append(out.Hosts, sh)
	}
	for _, d := range s.Domains {
		cr := errs.date("domain", d.Name, "crDate", d.CrDate, start, start)
		sd := store.SnapDomain{
			Name: d.Name, ClID: d.ClID, CrID: d.CrID, UpID: d.UpID, CrDate: cr,
			UpDate:   errs.date("domain", d.Name, "upDate", d.UpDate, start, time.Time{}),
			ExDate:   errs.date("domain", d.Name, "exDate", d.ExDate, start, store.AddMonths(cr, 12)),
			TrDate:   errs.date("domain", d.Name, "trDate", d.TrDate, start, time.Time{}),
			DeleteAt: errs.date("domain", d.Name, "deleteAt", d.DeleteAt, start, time.Time{}),
			AuthInfo: authOrGenerate(d.AuthInfo), Statuses: d.Statuses, Registrant: d.Registrant, NS: d.NS,
		}
		for _, e := range d.DSData {
			sd.DS = append(sd.DS, store.DSRecord{KeyTag: e.KeyTag, Alg: e.Alg, DigestType: e.DigestType, Digest: e.Digest})
		}
		sd.MaxSigLife = d.MaxSigLife
		for _, a := range d.NSAttr {
			sd.NSAttr = append(sd.NSAttr, store.SnapHostAttr{Name: a.Name, Addrs: a.Addrs})
		}
		sd.Withdrawn, sd.ZD = d.Withdrawn, d.ZD
		sd.RegistryLock, sd.LockAdded = d.RegistryLock, d.RegistryLockOwned
		sd.Suspended, sd.HoldAdded = d.Suspended, d.Suspended && !d.HoldPreset
		if d.RGP != nil {
			sd.RGP = &store.RGPState{
				Status:  d.RGP.Status,
				ResTime: errs.date("domain", d.Name, "rgp.resTime", d.RGP.ResTime, start, time.Time{}),
				PDStart: errs.date("domain", d.Name, "rgp.pendingDeleteStart", d.RGP.PendingDeleteStart, start, time.Time{}),
			}
		}
		sd.ScheduledDelete = errs.date("domain", d.Name, "scheduledDelete", d.ScheduledDelete, start, time.Time{})
		if d.Quarantine != nil {
			sd.Quarantine = &store.QuarantineState{
				Start: errs.date("domain", d.Name, "quarantine.start", d.Quarantine.Start, start, time.Time{}),
				End:   errs.date("domain", d.Name, "quarantine.end", d.Quarantine.End, start, time.Time{}),
			}
		}
		if d.Case != nil {
			sd.Case = &store.SnapCase{
				Opened:     errs.date("domain", d.Name, "case.opened", d.Case.Opened, start, time.Time{}),
				Deactivate: errs.date("domain", d.Name, "case.deactivation", d.Case.Deactivation, start, time.Time{}),
				Delete:     errs.date("domain", d.Name, "case.deletion", d.Case.Deletion, start, time.Time{}),
				Held:       d.Case.Held, HoldAdded: d.Case.HoldAdded,
			}
		}
		for i, w := range d.Grace {
			field := "grace[" + strconv.Itoa(i) + "]"
			switch w.Type {
			case store.RGPAddPeriod, store.RGPRenewPeriod, store.RGPAutoRenewPeriod, store.RGPTransferPeriod:
			default:
				errs.addf("domain", d.Name, field+".type", "%q must be addPeriod, renewPeriod, autoRenewPeriod or transferPeriod", w.Type)
			}
			if w.End == "" {
				errs.addf("domain", d.Name, field+".end", "required")
			}
			sd.Grace = append(sd.Grace, store.GraceWindow{
				Kind: w.Type, End: errs.date("domain", d.Name, field+".end", w.End, start, time.Time{}),
			})
		}
		for _, c := range d.Contacts {
			sd.Contacts = append(sd.Contacts, store.DomainContact{Type: c.Type, ID: c.ID})
			if !contactIDs[c.ID] {
				errs.addf("domain", d.Name, "contacts", "contact %q does not exist", c.ID)
			}
		}
		if d.Registrant == "" || !contactIDs[d.Registrant] {
			errs.addf("domain", d.Name, "registrant", "contact %q does not exist", d.Registrant)
		}
		for _, n := range d.NS {
			if !hostNames[normName(n)] {
				errs.addf("domain", d.Name, "ns", "host %q does not exist", n)
			}
		}
		out.Domains = append(out.Domains, sd)
	}
	for _, t := range s.Transfers {
		months := 12
		if t.Period != "" {
			m := periodRe.FindStringSubmatch(t.Period)
			n, convErr := 0, error(nil)
			if m != nil {
				n, convErr = strconv.Atoi(m[1])
			}
			if m == nil || convErr != nil {
				errs.addf("transfer", t.Domain, "period", "invalid period %q: use 1y..10y or 12m..120m", t.Period)
			} else {
				months = n
				if m[2] == "y" {
					months *= 12
				}
			}
		}
		out.Transfers = append(out.Transfers, store.SnapTransfer{
			Domain: t.Domain, ReID: t.To, Months: months, Ext: snapExt(t.Ext), NackReason: t.NackReason,
			ReDate: errs.date("transfer", t.Domain, "reDate", t.ReDate, start, start),
		})
	}
	for _, t := range s.ContactTransfers {
		out.ContactTransfers = append(out.ContactTransfers, store.SnapContactTransfer{
			Contact: t.Contact, ReID: t.To,
			ReDate: errs.date("contactTransfer", t.Contact, "reDate", t.ReDate, start, start),
		})
	}
	for i, m := range s.Messages {
		out.Messages = append(out.Messages, messageToSnap(m, "messages["+strconv.Itoa(i)+"]", start, &errs))
	}
	if len(errs) > 0 {
		return store.Snapshot{}, errors.Join(errs...)
	}
	return out, nil
}

// Check is Build plus a dry-run Load into store.New(o) (the caller passes the same Options a real registry gets,
// with o.Clock replaced by a frozen clock at start), so invariant violations surface before anything is committed.
func (s *Seed) Check(start time.Time, o store.Options) (store.Snapshot, error) {
	snap, err := s.Build(start)
	if err != nil {
		return store.Snapshot{}, err
	}
	o.Clock = simtime.New(start.UTC())
	if err := store.New(o).Load(snap); err != nil {
		return store.Snapshot{}, fmt.Errorf("dry-run load: %w", err)
	}
	return snap, nil
}

// Counts returns a short summary for the startup log.
func (s *Seed) Counts() string {
	return fmt.Sprintf("contacts=%d hosts=%d domains=%d transfers=%d messages=%d",
		len(s.Contacts), len(s.Hosts), len(s.Domains), len(s.Transfers), len(s.Messages))
}

// messageToSnap converts one seed message; dates resolve against start and default to it.
func messageToSnap(m Message, key string, start time.Time, errs *buildErrs) store.SnapMessage {
	sm := store.SnapMessage{
		ClID: m.ClID, Text: m.Msg, ResData: m.ResData, Ext: m.Ext,
		QDate: errs.date("message", key, "qDate", m.QDate, start, start),
	}
	if m.Transfer != nil {
		tr := m.Transfer
		sm.Transfer = &store.TransferView{
			Name: tr.Name, Status: tr.TrStatus, ReID: tr.ReID, AcID: tr.AcID, Contact: tr.Object == "contact",
			ReDate: errs.date("message", key, "transfer.reDate", tr.ReDate, start, time.Time{}),
			AcDate: errs.date("message", key, "transfer.acDate", tr.AcDate, start, time.Time{}),
			ExDate: errs.date("message", key, "transfer.exDate", tr.ExDate, start, time.Time{}),
		}
	}
	if p := m.Pan; p != nil {
		sm.Pan = &store.PanView{
			Name: p.Name, Result: p.Result, ClTRID: p.ClTRID, SvTRID: p.SvTRID,
			Date: errs.date("message", key, "panData.date", p.Date, start, start),
		}
	}
	return sm
}

// MessageToStore converts a seed-shaped message to a store.Message; relative dates resolve against now. The payload
// XML (resData, ext) is not validated here.
func MessageToStore(m Message, now time.Time) (store.Message, error) {
	var errs buildErrs
	sm := messageToSnap(m, "message", now.UTC(), &errs)
	if len(errs) > 0 {
		return store.Message{}, errors.Join(errs...)
	}
	return store.Message{QDate: sm.QDate, Text: sm.Text, Transfer: sm.Transfer, Pan: sm.Pan, ResData: sm.ResData, Ext: sm.Ext}, nil
}

func snapExt(e *TransferExt) *store.SnapTransferExt {
	if e == nil {
		return nil
	}
	out := &store.SnapTransferExt{NS: e.NS, Registrant: e.Registrant, NSEntry: e.NSEntry}
	for _, a := range e.NSAttr {
		out.NSAttr = append(out.NSAttr, store.SnapHostAttr{Name: a.Name, Addrs: a.Addrs})
	}
	for _, c := range e.Contacts {
		out.Contacts = append(out.Contacts, store.DomainContact{Type: c.Type, ID: c.ID})
	}
	return out
}
