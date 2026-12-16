package record

import (
	"fmt"
	"time"

	"github.com/riftcell/epp-test/internal/eppsim/command"
)

type pairKind int

const (
	pairGreeting pairKind = iota
	pairLogin
	pairExchange
)

// pairItem is one pairing result: a greeting (req only), a dropped login or an exchange.
type pairItem struct {
	kind      pairKind
	req, resp Document
}

// when returns the capture time of the item's first document.
func (p pairItem) when() time.Time { return p.req.Time }

// pairOnly pairs commands with responses without touching any Writer.
func pairOnly(docs []Document) ([]pairItem, []Diagnostic) {
	var (
		items   []pairItem
		diags   []Diagnostic
		pending *Document
		login   bool
	)
	dropPending := func() {
		if pending != nil {
			diags = append(diags, pending.diag("command has no response"))
			pending = nil
		}
	}
	for i := range docs {
		d := docs[i]
		switch rootKind(d.Body) {
		case "hello":
			dropPending()
		case "greeting":
			items = append(items, pairItem{kind: pairGreeting, req: d})
		case "command":
			dropPending()
			pending = &docs[i]
			login = command.Parse(d.Body).Name == "login"
		case "response":
			if pending == nil {
				diags = append(diags, d.diag("response with no command"))
				continue
			}
			req := pending
			pending = nil
			if login {
				items = append(items, pairItem{kind: pairLogin, req: *req, resp: d})
				continue
			}
			if want, got := command.Parse(req.Body).ClTRID, responseClTRID(d.Body); want != "" && got != "" && want != got {
				diags = append(diags, d.diag(fmt.Sprintf("response clTRID differs from command clTRID (command at %s)", where(*req))))
			}
			items = append(items, pairItem{kind: pairExchange, req: *req, resp: d})
		default:
			diags = append(diags, d.diag("not an EPP command, response or greeting"))
		}
	}
	dropPending()
	return items, diags
}

// applyPairs performs the writer side effects for paired items.
func applyPairs(items []pairItem, w *Writer) {
	for _, it := range items {
		switch it.kind {
		case pairGreeting:
			w.ObserveGreeting(it.req.Body)
		case pairLogin:
			w.count("login")
		case pairExchange:
			_ = w.Record(it.req.Body, it.resp.Body) //nolint:errcheck // write failures are reported once through the writer warn hook
		}
	}
}

func pairDocs(docs []Document, w *Writer) []Diagnostic {
	items, diags := pairOnly(docs)
	applyPairs(items, w)
	return diags
}
