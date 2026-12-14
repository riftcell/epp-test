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
// transfers, else the trusted raw ResData. It returns "" when the message has neither.
func messageResData(m store.Message) string {
	switch {
	case m.Transfer != nil:
		return domainTrnData(*m.Transfer)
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
