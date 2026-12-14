package record

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"strings"

	"github.com/riftcell/epp-test/internal/eppsim/command"
)

// Record is the single entry point for every producer. It classifies the request, drops login
// frames and skips session/unclassifiable frames (fail closed), redacts both documents and appends
// the exchange. Nothing is stored unless both documents were redacted successfully.
func (w *Writer) Record(req, resp []byte) error {
	res := command.Parse(req)
	if res.Name == "login" {
		w.count("login")
		return nil
	}
	if res.Guard != command.GuardNone || res.Malformed || res.Name == "" || res.Name == "hello" ||
		res.Name == "logout" || !command.IsCommandName(res.Name) {
		w.count("skipped")
		return nil
	}
	if !isEPPResponse(resp) {
		w.count("skipped")
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	rq, err1 := w.red.Redact(req)
	var rs []byte
	var err2 error
	if err1 == nil {
		rs, err2 = w.red.Redact(resp)
	}
	if err1 != nil || err2 != nil {
		w.stats.RedactFailed++
		w.warn("record: " + res.Name + ": redaction failed, exchange dropped")
		return nil
	}
	id := res.ObjID
	if strings.HasSuffix(res.Name, ":check") && len(res.Names) > 0 {
		id = res.Names[0]
	}
	id, red := w.red.ID(res.Name, id)
	return w.appendLocked(Exchange{Command: res.Name, ID: id, IDRedacted: red, Request: string(rq), Response: string(rs)})
}

// isEPPResponse reports whether doc is epp/response in the EPP namespace.
func isEPPResponse(doc []byte) bool {
	dec := xml.NewDecoder(bytes.NewReader(doc))
	dec.Strict = true
	var names []xml.Name
	for len(names) < 2 {
		tok, err := dec.Token()
		if err != nil {
			return false
		}
		if se, ok := tok.(xml.StartElement); ok {
			names = append(names, se.Name)
		}
	}
	return names[0].Local == "epp" && names[0].Space == eppNS && names[1].Local == "response" && names[1].Space == eppNS
}

// ObserveGreeting collects svcMenu extURI values of a greeting into the header ext_uris.
// Assumption A-07: greeting/hello are never stored as exchanges; only extURIs go to the header.
func (w *Writer) ObserveGreeting(doc []byte) {
	dec := xml.NewDecoder(bytes.NewReader(doc))
	dec.Strict = true
	var (
		uris   []string
		depth  int
		inURI  bool
		buf    strings.Builder
		second string
	)
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			if depth == 1 && (t.Name.Local != "epp" || t.Name.Space != eppNS) {
				return
			}
			if depth == 2 {
				second = t.Name.Local
				if second != "greeting" || t.Name.Space != eppNS {
					return
				}
			}
			if t.Name.Local == "extURI" && t.Name.Space == eppNS {
				inURI = true
				buf.Reset()
			}
		case xml.CharData:
			if inURI {
				buf.Write(t)
			}
		case xml.EndElement:
			if inURI && t.Name.Local == "extURI" {
				inURI = false
				if u := strings.TrimSpace(buf.String()); u != "" {
					uris = append(uris, u)
				}
			}
			depth--
		}
	}
	if second == "greeting" {
		w.SetExtURIs(uris)
	}
}
