package eppsim

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"

	"github.com/riftcell/epp-test/internal/eppsim/result"
	"github.com/riftcell/epp-test/internal/eppsim/seed"
	"github.com/riftcell/epp-test/internal/eppsim/store"
)

// MessageSpec describes a poll message to enqueue through EnqueueMessage. PanData and Transfer reuse the seed
// payload types; QDate accepts the seed date syntax (absolute or relative offset) and empty means now.
type MessageSpec struct {
	Registrar string             `json:"registrar,omitempty"`
	Msg       string             `json:"msg,omitempty"`
	ResData   string             `json:"resData,omitempty"`
	Ext       string             `json:"ext,omitempty"`
	PanData   *seed.PanData      `json:"panData,omitempty"`
	Transfer  *seed.TransferData `json:"transfer,omitempty"`
	QDate     string             `json:"qDate,omitempty"`
}

// validateMessage refuses a message whose rendered poll response is not well-formed XML with every prefix bound.
// encoding/xml's Token silently accepts unbound prefixes, so the check tracks xmlns scopes over RawToken.
func validateMessage(m store.Message) error {
	body := result.Build(result.Spec{
		Code: result.CodeAckToDequeue, SvTRID: "validate", MsgQ: msgQFull(m, 1),
		ResData: messageResData(m), Ext: m.Ext,
	})
	if err := checkNamespaces(body); err != nil {
		return &store.Error{Kind: store.KindSyntax, Value: "message", Reason: "invalid message XML: " + err.Error()}
	}
	return nil
}

// checkNamespaces parses b token by token and fails on malformed XML or an element/attribute prefix with no
// declaration in scope.
func checkNamespaces(b []byte) error {
	dec := xml.NewDecoder(bytes.NewReader(b))
	var scopes []map[string]bool
	var names []xml.Name
	bound := func(prefix string) bool {
		if prefix == "" || prefix == "xml" {
			return true
		}
		for i := len(scopes) - 1; i >= 0; i-- {
			if scopes[i][prefix] {
				return true
			}
		}
		return false
	}
	for {
		tok, err := dec.RawToken()
		if errors.Is(err, io.EOF) {
			if len(scopes) != 0 {
				return errors.New("unexpected EOF: unclosed element")
			}
			return nil
		}
		if err != nil {
			return err //nolint:wrapcheck // parser message is the user-facing reason
		}
		switch t := tok.(type) {
		case xml.StartElement:
			scope := map[string]bool{}
			for _, a := range t.Attr {
				if a.Name.Space == "xmlns" {
					scope[a.Name.Local] = true
				}
			}
			scopes = append(scopes, scope)
			names = append(names, t.Name)
			if !bound(t.Name.Space) {
				return errors.New("unbound namespace prefix " + t.Name.Space + " on element " + t.Name.Local)
			}
			for _, a := range t.Attr {
				if a.Name.Space != "xmlns" && a.Name.Local != "xmlns" && !bound(a.Name.Space) {
					return errors.New("unbound namespace prefix " + a.Name.Space + " on attribute " + a.Name.Local)
				}
			}
		case xml.EndElement:
			if len(names) == 0 || names[len(names)-1] != t.Name {
				return errors.New("unexpected end element " + t.Name.Local)
			}
			scopes, names = scopes[:len(scopes)-1], names[:len(names)-1]
		}
	}
}
