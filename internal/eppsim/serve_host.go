package eppsim

import (
	"strings"

	"github.com/riftcell/epp-test/internal/eppsim/command"
	"github.com/riftcell/epp-test/internal/eppsim/result"
	"github.com/riftcell/epp-test/internal/eppsim/store"
)

func hostAddrsIn(as []command.HostAddr) []store.HostAddrInput {
	var out []store.HostAddrInput
	for _, a := range as {
		out = append(out, store.HostAddrInput{IP: a.IP, Value: a.Value})
	}
	return out
}

func (s *Server) hostCreate(sess *session, frame []byte) result.Spec {
	var p command.HostCreate
	if err := command.DecodeObject(frame, "create", command.NSHost, &p); err != nil {
		return decodeErrSpec("host:create", err)
	}
	h, err := sess.reg.CreateHost(sess.clID, store.HostCreate{Name: p.Name, Addrs: hostAddrsIn(p.Addr)})
	if err != nil {
		return storeErrSpec(err)
	}
	return result.Spec{Code: result.CodeSuccess, ResData: hostCreData(h)}
}

func (s *Server) hostInfo(sess *session, frame []byte) result.Spec {
	var p command.HostInfo
	if err := command.DecodeObject(frame, "info", command.NSHost, &p); err != nil {
		return decodeErrSpec("host:info", err)
	}
	h, err := sess.reg.InfoHost(p.Name)
	if err != nil {
		return storeErrSpec(err)
	}
	return result.Spec{Code: result.CodeSuccess, ResData: hostInfData(h)}
}

func (s *Server) hostUpdate(sess *session, frame []byte) result.Spec {
	var p command.HostUpdate
	if err := command.DecodeObject(frame, "update", command.NSHost, &p); err != nil {
		return decodeErrSpec("host:update", err)
	}
	in := store.HostUpdate{Name: p.Name}
	if p.Add != nil {
		in.AddAddrs = hostAddrsIn(p.Add.Addr)
		in.AddStatus = statusList(p.Add.Status)
	}
	if p.Rem != nil {
		in.RemAddrs = hostAddrsIn(p.Rem.Addr)
		in.RemStatus = statusList(p.Rem.Status)
	}
	if p.Chg != nil {
		in.NewName = p.Chg.Name
	}
	if _, err := sess.reg.UpdateHost(sess.clID, in); err != nil {
		return storeErrSpec(err)
	}
	return result.Spec{Code: result.CodeSuccess}
}

func (s *Server) hostDelete(sess *session, frame []byte) result.Spec {
	var p command.HostDelete
	if err := command.DecodeObject(frame, "delete", command.NSHost, &p); err != nil {
		return decodeErrSpec("host:delete", err)
	}
	if err := sess.reg.DeleteHost(sess.clID, p.Name); err != nil {
		return storeErrSpec(err)
	}
	return result.Spec{Code: result.CodeSuccess}
}

func hostCreData(h store.Host) string {
	return `<host:creData xmlns:host="` + command.NSHost + `">` +
		`<host:name>` + esc(h.Name) + `</host:name>` +
		`<host:crDate>` + fmtDate(h.CrDate) + `</host:crDate>` +
		`</host:creData>`
}

func hostInfData(h store.Host) string {
	var b strings.Builder
	b.WriteString(`<host:infData xmlns:host="` + command.NSHost + `">`)
	b.WriteString(`<host:name>` + esc(h.Name) + `</host:name>`)
	b.WriteString(`<host:roid>` + esc(h.ROID) + `</host:roid>`)
	for _, st := range store.ObjectStatuses(h.Statuses, h.Linked) {
		b.WriteString(`<host:status s="` + esc(st) + `"/>`)
	}
	for _, a := range h.Addrs {
		ip := "v6"
		if a.Is4() {
			ip = "v4"
		}
		b.WriteString(`<host:addr ip="` + ip + `">` + esc(a.String()) + `</host:addr>`)
	}
	b.WriteString(`<host:clID>` + esc(h.ClID) + `</host:clID>`)
	b.WriteString(`<host:crID>` + esc(h.CrID) + `</host:crID>`)
	b.WriteString(`<host:crDate>` + fmtDate(h.CrDate) + `</host:crDate>`)
	if !h.UpDate.IsZero() {
		if h.UpID != "" { // upID has a 3-character minimum; system updates (clock-driven) have no updater
			b.WriteString(`<host:upID>` + esc(h.UpID) + `</host:upID>`)
		}
		b.WriteString(`<host:upDate>` + fmtDate(h.UpDate) + `</host:upDate>`)
	}
	b.WriteString(`</host:infData>`)
	return b.String()
}
