package eppsim

import (
	"strconv"

	"github.com/riftcell/epp-test/internal/eppsim/command"
	"github.com/riftcell/epp-test/internal/eppsim/store"
)

// msgQFull renders the poll req msgQ (RFC 5730 §2.9.2.3): count, head id, qDate and msg.
func msgQFull(m store.Message, count int) string {
	return `<msgQ count="` + strconv.Itoa(count) + `" id="` + esc(m.MsgID()) + `"><qDate>` + fmtDate(m.QDate) +
		`</qDate><msg>` + esc(m.Text) + `</msg></msgQ>`
}

// msgQCount renders the count-only msgQ used by poll ack and piggyback (D-24).
func msgQCount(count int, id string) string {
	return `<msgQ count="` + strconv.Itoa(count) + `" id="` + esc(id) + `"/>`
}

// messageResData returns the resData body of a poll message (result.Spec wraps it in <resData>): trnData for
// transfers, panData for purge/restore results, else the trusted raw ResData. It returns "" when the message has neither.
func messageResData(m store.Message) string {
	switch {
	case m.Transfer != nil && m.Transfer.Contact:
		return contactTrnData(*m.Transfer)
	case m.Transfer != nil:
		return domainTrnData(*m.Transfer)
	case m.Pan != nil:
		return domainPanData(*m.Pan, m.MsgID())
	case m.ResData != "":
		return m.ResData
	default:
		return ""
	}
}

// domainTrnData renders RFC 5731 §3.2.4 trnData: name, trStatus, reID, reDate, acID, acDate, exDate.
func domainTrnData(v store.TransferView) string {
	return `<domain:trnData xmlns:domain="` + command.NSDomain + `">` +
		`<domain:name>` + esc(v.Name) + `</domain:name>` +
		`<domain:trStatus>` + esc(v.Status) + `</domain:trStatus>` +
		`<domain:reID>` + esc(v.ReID) + `</domain:reID>` +
		`<domain:reDate>` + fmtDate(v.ReDate) + `</domain:reDate>` +
		`<domain:acID>` + esc(v.AcID) + `</domain:acID>` +
		`<domain:acDate>` + fmtDate(v.AcDate) + `</domain:acDate>` +
		`<domain:exDate>` + fmtDate(v.ExDate) + `</domain:exDate>` +
		`</domain:trnData>`
}

// domainPanData renders RFC 5731 §3.3 panData. paTRID is an epp:trIDType, so its children are unprefixed and
// inherit the EPP default namespace from <epp>. A PanView without TRIDs gets a synthetic svTRID derived from the
// msgID and no clTRID.
func domainPanData(p store.PanView, msgID string) string {
	res := "0"
	if p.Result {
		res = "1"
	}
	sv := p.SvTRID
	if sv == "" {
		sv = "MOCK-EVT-" + msgID
	}
	tr := ""
	if p.ClTRID != "" {
		tr = "<clTRID>" + esc(p.ClTRID) + "</clTRID>"
	}
	tr += "<svTRID>" + esc(sv) + "</svTRID>"
	return `<domain:panData xmlns:domain="` + command.NSDomain + `">` +
		`<domain:name paResult="` + res + `">` + esc(p.Name) + `</domain:name>` +
		`<domain:paTRID>` + tr + `</domain:paTRID>` +
		`<domain:paDate>` + fmtDate(p.Date) + `</domain:paDate>` +
		`</domain:panData>`
}
