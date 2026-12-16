package seed

import (
	"strconv"
	"time"

	"github.com/riftcell/epp-test/internal/eppsim/store"
)

func dateStr(t time.Time) DateSpec {
	if t.IsZero() {
		return ""
	}
	return DateSpec(t.UTC().Format(time.RFC3339))
}

func maskAuth(s string, mask bool) string {
	if mask {
		return MaskedAuthInfo
	}
	return s
}

// FromSnapshot converts a snapshot to the seed schema with absolute RFC 3339 UTC dates. mask replaces every
// authInfo with MaskedAuthInfo (GET /state, D-15). Ordering is the snapshot's (already stable, Phase 9 D-10).
func FromSnapshot(snap store.Snapshot, mask bool) *Seed {
	out := &Seed{}
	for _, c := range snap.Contacts {
		sc := Contact{
			ID: c.ID, ClID: c.ClID, CrID: c.CrID, UpID: c.UpID,
			CrDate: dateStr(c.CrDate), UpDate: dateStr(c.UpDate),
			AuthInfo: maskAuth(c.AuthInfo, mask), Statuses: c.Statuses, Email: c.Email, TrDate: dateStr(c.TrDate),
		}
		for _, p := range c.Postal {
			sc.PostalInfo = append(sc.PostalInfo, PostalInfo{
				Type: p.Type, Name: p.Name, Org: p.Org,
				Addr: Addr{Street: p.Addr.Street, City: p.Addr.City, SP: p.Addr.SP, PC: p.Addr.PC, CC: p.Addr.CC},
			})
		}
		if c.Voice != nil {
			sc.Voice, sc.VoiceExt = c.Voice.Number, c.Voice.Ext
		}
		if c.Fax != nil {
			sc.Fax, sc.FaxExt = c.Fax.Number, c.Fax.Ext
		}
		if c.Disclose != nil {
			d := &Disclose{Flag: c.Disclose.Flag}
			for _, el := range c.Disclose.Elements {
				d.Elements = append(d.Elements, DiscloseElement{Name: el.Local, Type: el.Type})
			}
			sc.Disclose = d
		}
		out.Contacts = append(out.Contacts, sc)
	}
	for _, h := range snap.Hosts {
		sh := Host{
			Name: h.Name, ClID: h.ClID, CrID: h.CrID, UpID: h.UpID,
			CrDate: dateStr(h.CrDate), UpDate: dateStr(h.UpDate), Statuses: h.Statuses,
		}
		for _, a := range h.Addrs {
			sh.Addrs = append(sh.Addrs, a.String())
		}
		out.Hosts = append(out.Hosts, sh)
	}
	for _, d := range snap.Domains {
		sd := Domain{
			Name: d.Name, ClID: d.ClID, CrID: d.CrID, UpID: d.UpID,
			CrDate: dateStr(d.CrDate), UpDate: dateStr(d.UpDate), ExDate: dateStr(d.ExDate),
			TrDate: dateStr(d.TrDate), DeleteAt: dateStr(d.DeleteAt),
			AuthInfo: maskAuth(d.AuthInfo, mask), Statuses: d.Statuses, Registrant: d.Registrant, NS: d.NS,
		}
		for _, r := range d.DS {
			sd.DSData = append(sd.DSData, DSData{KeyTag: r.KeyTag, Alg: r.Alg, DigestType: r.DigestType, Digest: r.Digest})
		}
		sd.MaxSigLife = d.MaxSigLife
		if d.RGP != nil {
			sd.RGP = &RGP{Status: d.RGP.Status, ResTime: dateStr(d.RGP.ResTime), PendingDeleteStart: dateStr(d.RGP.PDStart)}
		}
		for _, w := range d.Grace {
			sd.Grace = append(sd.Grace, GraceWindow{Type: w.Kind, End: dateStr(w.End)})
		}
		for _, c := range d.Contacts {
			sd.Contacts = append(sd.Contacts, DomainContact{Type: c.Type, ID: c.ID})
		}
		out.Domains = append(out.Domains, sd)
	}
	for _, t := range snap.Transfers {
		months := t.Months
		if months == 0 {
			months = 12
		}
		period := strconv.Itoa(months) + "m"
		if months%12 == 0 {
			period = strconv.Itoa(months/12) + "y"
		}
		out.Transfers = append(out.Transfers, Transfer{Domain: t.Domain, To: t.ReID, ReDate: dateStr(t.ReDate), Period: period})
	}
	for _, t := range snap.ContactTransfers {
		out.ContactTransfers = append(out.ContactTransfers, ContactTransfer{Contact: t.Contact, To: t.ReID, ReDate: dateStr(t.ReDate)})
	}
	for _, m := range snap.Messages {
		sm := Message{ClID: m.ClID, QDate: dateStr(m.QDate), Msg: m.Text, ResData: m.ResData}
		if m.ID != 0 {
			sm.ID = strconv.Itoa(m.ID)
		}
		if tr := m.Transfer; tr != nil {
			sm.Transfer = &TransferData{
				Name: tr.Name, TrStatus: tr.Status, ReID: tr.ReID, AcID: tr.AcID,
				ReDate: dateStr(tr.ReDate), AcDate: dateStr(tr.AcDate), ExDate: dateStr(tr.ExDate),
			}
		}
		if tr := m.Transfer; tr != nil && tr.Contact {
			sm.Transfer.Object = "contact"
		}
		if p := m.Pan; p != nil {
			sm.Pan = &PanData{Name: p.Name, Result: p.Result, Date: dateStr(p.Date)}
		}
		out.Messages = append(out.Messages, sm)
	}
	return out
}
