package eppsim

import (
	"strings"

	"github.com/riftcell/epp-test/internal/eppsim/command"
	"github.com/riftcell/epp-test/internal/eppsim/profile"
	"github.com/riftcell/epp-test/internal/eppsim/result"
	"github.com/riftcell/epp-test/internal/eppsim/store"
)

// profileEnv is the per-command context for registry-profile hooks (Phase 15).
func (s *Server) profileEnv(sess *session) profile.Env {
	return profile.Env{Now: s.clock.Now(), ClID: sess.clID, Emit: func(uri string) bool {
		return !s.cfg.StrictServices || sess.hasExtURI(uri)
	}}
}

func phoneIn(e *command.E164) *store.Phone {
	if e == nil {
		return nil
	}
	return &store.Phone{Number: e.Number, Ext: e.X}
}

func phoneChange(e *command.E164) *store.PhoneChange {
	if e == nil {
		return nil
	}
	if e.Number == "" {
		return &store.PhoneChange{Clear: true}
	}
	return &store.PhoneChange{Phone: store.Phone{Number: e.Number, Ext: e.X}}
}

func authPW(a *command.ContactAuthInfo) *string {
	if a == nil {
		return nil
	}
	return a.PW
}

func discloseIn(d *command.ContactDisclose) *store.DiscloseInput {
	if d == nil {
		return nil
	}
	out := &store.DiscloseInput{Flag: d.Flag}
	for _, e := range d.Elements {
		out.Elements = append(out.Elements, store.DiscloseElement{Local: e.XMLName.Local, Type: e.Type})
	}
	return out
}

func postalIn(ps []command.ContactPostalInfo) []store.PostalInfoInput {
	var out []store.PostalInfoInput
	for _, p := range ps {
		in := store.PostalInfoInput{Type: p.Type, Name: p.Name, Org: p.Org}
		if p.Addr != nil {
			in.Addr = &store.AddrInput{Street: p.Addr.Street, City: p.Addr.City, SP: p.Addr.SP, PC: p.Addr.PC, CC: p.Addr.CC}
		}
		out = append(out, in)
	}
	return out
}

func statusList(sv []command.StatusValue) []string {
	var out []string
	for _, v := range sv {
		out = append(out, v.S)
	}
	return out
}

func (s *Server) contactCreate(sess *session, frame []byte) result.Spec {
	var p command.ContactCreate
	if err := command.DecodeObject(frame, "create", command.NSContact, &p); err != nil {
		return decodeErrSpec("contact:create", err)
	}
	in := store.ContactCreate{
		ID:       p.ID,
		Postal:   postalIn(p.PostalInfo),
		Voice:    phoneIn(p.Voice),
		Fax:      phoneIn(p.Fax),
		Email:    p.Email,
		AuthInfo: authPW(p.AuthInfo),
		Disclose: discloseIn(p.Disclose),
	}
	if rej := s.prof.PreContactCreate(s.profileEnv(sess), frame, &in); rej != nil {
		return *rej
	}
	c, err := sess.reg.CreateContact(sess.clID, in)
	if err != nil {
		return storeErrSpec(err)
	}
	return result.Spec{Code: result.CodeSuccess, ResData: contactCreData(c)}
}

func (s *Server) contactInfo(sess *session, frame []byte) result.Spec {
	var p command.ContactInfo
	if err := command.DecodeObject(frame, "info", command.NSContact, &p); err != nil {
		return decodeErrSpec("contact:info", err)
	}
	c, withAuth, err := sess.reg.InfoContact(sess.clID, p.ID, authPW(p.AuthInfo))
	if err != nil {
		return storeErrSpec(err)
	}
	return result.Spec{Code: result.CodeSuccess, ResData: contactInfData(c, withAuth), Ext: s.prof.ContactInfoExt(s.profileEnv(sess), c)}
}

func (s *Server) contactUpdate(sess *session, frame []byte) result.Spec {
	var p command.ContactUpdate
	if err := command.DecodeObject(frame, "update", command.NSContact, &p); err != nil {
		return decodeErrSpec("contact:update", err)
	}
	in := store.ContactUpdate{ID: p.ID}
	if p.Add != nil {
		in.AddStatus = statusList(p.Add.Status)
	}
	if p.Rem != nil {
		in.RemStatus = statusList(p.Rem.Status)
	}
	if g := p.Chg; g != nil {
		in.Chg = &store.ContactChange{
			Postal:   postalIn(g.PostalInfo),
			Voice:    phoneChange(g.Voice),
			Fax:      phoneChange(g.Fax),
			Email:    g.Email,
			AuthInfo: authPW(g.AuthInfo),
			Disclose: discloseIn(g.Disclose),
		}
	}
	if rej := s.prof.PreContactUpdate(s.profileEnv(sess), frame, &in); rej != nil {
		return *rej
	}
	if _, err := sess.reg.UpdateContact(sess.clID, in); err != nil {
		return storeErrSpec(err)
	}
	return result.Spec{Code: result.CodeSuccess}
}

func (s *Server) contactDelete(sess *session, frame []byte) result.Spec {
	var p command.ContactDelete
	if err := command.DecodeObject(frame, "delete", command.NSContact, &p); err != nil {
		return decodeErrSpec("contact:delete", err)
	}
	if err := sess.reg.DeleteContact(sess.clID, p.ID); err != nil {
		return storeErrSpec(err)
	}
	return result.Spec{Code: result.CodeSuccess}
}

func contactCreData(c store.Contact) string {
	return `<contact:creData xmlns:contact="` + command.NSContact + `">` +
		`<contact:id>` + esc(c.ID) + `</contact:id>` +
		`<contact:crDate>` + fmtDate(c.CrDate) + `</contact:crDate>` +
		`</contact:creData>`
}

func phoneXML(tag string, p *store.Phone) string {
	if p == nil {
		return ""
	}
	open := "<contact:" + tag
	if p.Ext != "" {
		open += ` x="` + esc(p.Ext) + `"`
	}
	return open + ">" + esc(p.Number) + "</contact:" + tag + ">"
}

func contactInfData(c store.Contact, withAuth bool) string {
	var b strings.Builder
	b.WriteString(`<contact:infData xmlns:contact="` + command.NSContact + `">`)
	b.WriteString(`<contact:id>` + esc(c.ID) + `</contact:id>`)
	b.WriteString(`<contact:roid>` + esc(c.ROID) + `</contact:roid>`)
	for _, st := range store.ObjectStatuses(c.Statuses, c.Linked) {
		b.WriteString(`<contact:status s="` + esc(st) + `"/>`)
	}
	for _, p := range c.Postal {
		b.WriteString(`<contact:postalInfo type="` + esc(p.Type) + `">`)
		b.WriteString(`<contact:name>` + esc(p.Name) + `</contact:name>`)
		if p.Org != "" {
			b.WriteString(`<contact:org>` + esc(p.Org) + `</contact:org>`)
		}
		b.WriteString(`<contact:addr>`)
		for _, st := range p.Addr.Street {
			b.WriteString(`<contact:street>` + esc(st) + `</contact:street>`)
		}
		b.WriteString(`<contact:city>` + esc(p.Addr.City) + `</contact:city>`)
		if p.Addr.SP != "" {
			b.WriteString(`<contact:sp>` + esc(p.Addr.SP) + `</contact:sp>`)
		}
		if p.Addr.PC != "" {
			b.WriteString(`<contact:pc>` + esc(p.Addr.PC) + `</contact:pc>`)
		}
		b.WriteString(`<contact:cc>` + esc(p.Addr.CC) + `</contact:cc>`)
		b.WriteString(`</contact:addr></contact:postalInfo>`)
	}
	b.WriteString(phoneXML("voice", c.Voice))
	b.WriteString(phoneXML("fax", c.Fax))
	b.WriteString(`<contact:email>` + esc(c.Email) + `</contact:email>`)
	b.WriteString(`<contact:clID>` + esc(c.ClID) + `</contact:clID>`)
	b.WriteString(`<contact:crID>` + esc(c.CrID) + `</contact:crID>`)
	b.WriteString(`<contact:crDate>` + fmtDate(c.CrDate) + `</contact:crDate>`)
	if !c.UpDate.IsZero() {
		b.WriteString(`<contact:upID>` + esc(c.UpID) + `</contact:upID>`)
		b.WriteString(`<contact:upDate>` + fmtDate(c.UpDate) + `</contact:upDate>`)
	}
	if withAuth {
		b.WriteString(`<contact:authInfo><contact:pw>` + esc(c.AuthInfo) + `</contact:pw></contact:authInfo>`)
	}
	if c.Disclose != nil {
		flag := "0"
		if c.Disclose.Flag {
			flag = "1"
		}
		b.WriteString(`<contact:disclose flag="` + flag + `">`)
		for _, e := range c.Disclose.Elements {
			if e.Type != "" {
				b.WriteString(`<contact:` + esc(e.Local) + ` type="` + esc(e.Type) + `"/>`)
			} else {
				b.WriteString(`<contact:` + esc(e.Local) + `/>`)
			}
		}
		b.WriteString(`</contact:disclose>`)
	}
	b.WriteString(`</contact:infData>`)
	return b.String()
}
