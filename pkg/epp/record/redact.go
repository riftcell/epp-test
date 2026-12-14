package record

import (
	"bytes"
	"encoding/xml"
	"log"
	"strings"
	"sync"
)

const (
	redactedText = "REDACTED"
	nsXSI        = "http://www.w3.org/2001/XMLSchema-instance"
	nsXMLURL     = "http://www.w3.org/XML/1998/namespace"
)

// Redactor applies the allow-list to documents. One Redactor serves one recording so that
// pseudonyms are stable across all its documents.
type Redactor struct {
	mu     sync.Mutex
	level  Level
	ps     *pseudonyms
	warned map[string]bool
	warn   func(string)
}

// NewRedactor returns a Redactor for level. A nil warn logs via the standard logger.
func NewRedactor(level Level, warn func(string)) *Redactor {
	if warn == nil {
		warn = func(s string) { log.Print(s) }
	}
	return &Redactor{level: level, ps: newPseudonyms(), warned: map[string]bool{}, warn: warn}
}

func (r *Redactor) warnOnce(key, msg string) {
	if r.warned[key] {
		return
	}
	r.warned[key] = true
	r.warn("record: " + msg)
}

// Redact returns a redacted copy of doc. LevelNone returns an unchanged copy.
func (r *Redactor) Redact(doc []byte) ([]byte, error) {
	if r.level == LevelNone {
		return bytes.Clone(doc), nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	rw := Rewriter{DropComments: true, Text: r.text, Attr: r.attr}
	// First pass only learns originals (ids, clIDs, names) so that free text appearing
	// before the element that carries them, such as result/msg, can still be scrubbed.
	if _, err := rw.Apply(doc); err != nil {
		return nil, err
	}
	return rw.Apply(doc)
}

// ID returns the exchange id for command through the same maps as the bodies.
func (r *Redactor) ID(command, id string) (string, bool) {
	if id == "" || r.level == LevelNone {
		return id, false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	switch {
	case strings.HasPrefix(command, "contact:"):
		return r.ps.cid(id), true
	case strings.HasPrefix(command, "domain:") && r.level == LevelNames:
		return r.ps.domain(id), true
	case strings.HasPrefix(command, "host:") && r.level == LevelNames:
		return r.ps.host(id), true
	}
	return id, false
}

func (r *Redactor) unknownNS(ns string, rules *nsRules) {
	if rules != nil && rules.unmodelled {
		r.warnOnce("ns:"+ns, "extension namespace "+ns+" is known but not modelled: values redacted")
		return
	}
	r.warnOnce("ns:"+ns, "unknown extension namespace "+ns+": values redacted")
}

func (r *Redactor) text(path []xml.Name, v string) (string, bool) {
	n := path[len(path)-1]
	rules := rulesByURI[n.Space]
	if rules == nil || rules.unmodelled {
		r.unknownNS(n.Space, rules)
		return redactedText, true
	}
	c, ok := rules.elemClass(n.Local)
	if !ok {
		r.warnOnce("el:"+n.Space+" "+n.Local, "unlisted element "+n.Space+" "+n.Local)
		return redactedText, true
	}
	return r.apply(c, v)
}

func (r *Redactor) attr(path []xml.Name, a xml.Name, v string) (string, bool) {
	if a.Space == "xmlns" || (a.Space == "" && a.Local == "xmlns") || a.Space == nsXSI || a.Space == nsXMLURL || a.Space == "xml" {
		return "", false
	}
	el := path[len(path)-1]
	ns := a.Space
	if ns == "" {
		ns = el.Space
	}
	rules := rulesByURI[ns]
	if rules == nil || rules.unmodelled {
		r.unknownNS(ns, rules)
		return redactedText, true
	}
	c, ok := rules.attrClass(el.Local, a.Local)
	if !ok {
		r.warnOnce("at:"+ns+" "+el.Local+"@"+a.Local, "unlisted attribute "+ns+" "+el.Local+"@"+a.Local)
		return redactedText, true
	}
	return r.apply(c, v)
}

// apply returns the replacement for v and whether it differs from keeping v.
func (r *Redactor) apply(c class, v string) (string, bool) {
	t := strings.TrimSpace(v)
	names := r.level == LevelNames
	switch c {
	case clKeep, clDate:
		return "", false
	case clPW:
		return r.ps.pw(t), true
	case clCID:
		return r.ps.cid(t), true
	case clCLID:
		return r.ps.clid(t), true
	case clName:
		if names {
			return r.ps.domain(t), true
		}
		return "", false
	case clHostName:
		if names {
			return r.ps.host(t), true
		}
		return "", false
	case clIP:
		if names {
			return r.ps.ip(t), true
		}
		return "", false
	case clPIIName, clPIIOrg, clPIIStreet, clPIICity, clPIISP, clPIIPC, clPIIVoice, clPIIFax, clPIIEmail, clPIIExt:
		return r.ps.piiOf(c, t), true
	case clScrub:
		out := r.ps.scrub(v)
		return out, out != v
	case clMoney:
		return "0.00", true
	case clRed:
		return redactedText, true
	}
	return redactedText, true
}
