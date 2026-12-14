package record

import (
	"encoding/xml"
	"fmt"
	"regexp"
	"strings"

	"github.com/riftcell/epp-test/internal/eppsim/command"
)

// Finding is one leak-lint result. It never carries the offending value.
type Finding struct {
	Seq               int
	Field, Rule, Path string
}

// String renders "seq 3 response: pw-not-redacted at epp/response/..." or "header: rule".
func (f Finding) String() string {
	if f.Field == "header" {
		return "header: " + f.Rule
	}
	return fmt.Sprintf("seq %d %s: %s at %s", f.Seq, f.Field, f.Rule, f.Path)
}

// Lint rule identifiers.
const (
	ruleHeaderUnredacted = "header-unredacted"
	ruleLoginFrame       = "login-frame"
	rulePWNotRedacted    = "pw-not-redacted"
	ruleEmail            = "email-not-synthetic"
	rulePhone            = "phone-not-synthetic"
	ruleUnknownNS        = "unknown-ns-text"
	ruleNameNotMapped    = "name-not-mapped"
	rulePEM              = "pem-block"
	ruleBearer           = "bearer-token"
	ruleUnparseable      = "unparseable"
)

var (
	pwRedactedRe = regexp.MustCompile(`^REDACTED-\d+$`)
	exampleDomRe = regexp.MustCompile(`(?i)^example\.[a-z0-9-]+$`)
	examplePfxRe = regexp.MustCompile(`(?i)(^|\.)example\.[a-z0-9-]+$`)
	phoneRe      = regexp.MustCompile(`^\+1\.555\d{4,}(x\d+)?$`)
	bearerRe     = regexp.MustCompile(`Bearer [A-Za-z0-9._~+/=-]{20,}`)
)

// Lint checks a recording for leaks (D-17). It is used by `recording lint` and at replay startup.
func Lint(rec *Recording) []Finding {
	var out []Finding
	if !rec.Redacted || rec.Redaction == LevelNone {
		out = append(out, Finding{Field: "header", Rule: ruleHeaderUnredacted})
	}
	for _, ex := range rec.Exchanges {
		out = append(out, lintDoc(ex.Seq, "request", ex.Request, rec.Redaction, true)...)
		out = append(out, lintDoc(ex.Seq, "response", ex.Response, rec.Redaction, false)...)
	}
	return out
}

func pathString(path []xml.Name) string {
	parts := make([]string, len(path))
	for i, n := range path {
		parts[i] = n.Local
	}
	return strings.Join(parts, "/")
}

func lintDoc(seq int, field, doc string, level Level, isReq bool) []Finding {
	var out []Finding
	add := func(rule, path string) { out = append(out, Finding{Seq: seq, Field: field, Rule: rule, Path: path}) }
	if strings.Contains(doc, "-----BEGIN ") {
		add(rulePEM, "(document)")
	}
	if bearerRe.MatchString(doc) {
		add(ruleBearer, "(document)")
	}
	if isReq && command.Parse([]byte(doc)).Name == "login" {
		add(ruleLoginFrame, "epp/command/login")
	}
	rw := Rewriter{
		Text: func(path []xml.Name, v string) (string, bool) {
			if rule := textRule(path, strings.TrimSpace(v), level); rule != "" {
				add(rule, pathString(path))
			}
			return "", false
		},
		Attr: func(path []xml.Name, a xml.Name, v string) (string, bool) {
			if a.Space == "xmlns" || (a.Space == "" && a.Local == "xmlns") || a.Space == nsXSI || a.Space == nsXMLURL || a.Space == "xml" {
				return "", false
			}
			el := path[len(path)-1]
			ns := a.Space
			if ns == "" {
				ns = el.Space
			}
			if r := rulesByURI[ns]; (r == nil || r.unmodelled) && v != redactedText {
				add(ruleUnknownNS, pathString(path)+"@"+a.Local)
			}
			return "", false
		},
	}
	if _, err := rw.Apply([]byte(doc)); err != nil {
		add(ruleUnparseable, "(document)")
	}
	return out
}

// textRule returns the violated rule for one element text, or "".
func textRule(path []xml.Name, v string, level Level) string {
	n := path[len(path)-1]
	isPW := n.Local == "pw" || n.Local == "newPW"
	if r := rulesByURI[n.Space]; r == nil || r.unmodelled {
		if v == redactedText {
			return ""
		}
		if isPW {
			return rulePWNotRedacted
		}
		return ruleUnknownNS
	}
	switch n.Local {
	case "pw", "newPW":
		if !pwRedactedRe.MatchString(v) {
			return rulePWNotRedacted
		}
	case "email":
		i := strings.LastIndexByte(v, '@')
		if i < 0 {
			return ruleEmail
		}
		dom := strings.ToLower(v[i+1:])
		if !exampleDomRe.MatchString(dom) && !strings.HasSuffix(dom, ".invalid") {
			return ruleEmail
		}
	case "voice", "fax":
		if !phoneRe.MatchString(v) {
			return rulePhone
		}
	}
	if level == LevelNames && namesElement(n) && !examplePfxRe.MatchString(strings.TrimSuffix(strings.ToLower(v), ".")) {
		return ruleNameNotMapped
	}
	return ""
}

func namesElement(n xml.Name) bool {
	switch n.Space {
	case command.NSDomain:
		return n.Local == "name" || n.Local == "hostObj" || n.Local == "hostName"
	case command.NSHost:
		return n.Local == "name"
	}
	return false
}
