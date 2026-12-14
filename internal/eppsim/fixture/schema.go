package fixture

import (
	"fmt"
	"text/template"
	"time"

	"github.com/riftcell/epp-test/internal/eppsim/result"
)

// Version is the only accepted fixture file version.
const Version = 1

// EffectCore is the only accepted effect: run the core handler for its side effects, then serve the fixture response.
const EffectCore = "core"

// File is the YAML document root.
type File struct {
	Version  int       `yaml:"version"`
	Fixtures []Fixture `yaml:"fixtures"`
}

// Fixture is one named match plus canned response(s).
type Fixture struct {
	Name      string     `yaml:"name"`
	Match     Match      `yaml:"match"`
	Effect    string     `yaml:"effect"`
	Respond   *Response  `yaml:"respond"`   // single response, served on every match (repeat)
	Responses []Response `yaml:"responses"` // sequence: step N on the N-th match, then falls through
}

// Match holds the matching keys; all set keys must hold (AND).
type Match struct {
	Command    string   `yaml:"command"`    // command name or path.Match glob such as "domain:*"
	Object     string   `yaml:"object"`     // domain | contact | host
	ID         string   `yaml:"id"`         // path.Match glob on the primary id
	Login      string   `yaml:"login"`      // exact session clID
	Occurrence *int     `yaml:"occurrence"` // 1-based; nil means any
	Extensions []string `yaml:"extensions"` // all must be present in the request's extension namespaces
}

// Response is one canned response, in shorthand (code) or raw (xml or file) form.
type Response struct {
	Code      int    `yaml:"code"`      // shorthand form
	Msg       string `yaml:"msg"`       // shorthand only; template
	ResData   string `yaml:"resData"`   // shorthand only; template, fragment placed inside resData
	Extension string `yaml:"extension"` // shorthand only; template, fragment placed inside extension
	XML       string `yaml:"xml"`       // raw form: full epp document; template; never rewritten
	File      string `yaml:"file"`      // raw form loaded from a file relative to the fixture file
	Delay     string `yaml:"delay"`     // Go duration string
}

// Set is a compiled, immutable fixture set.
type Set struct {
	source   string
	fixtures []compiled
}

type compiled struct {
	name       string
	command    string // "" = any
	object     string
	id         string
	login      string
	occurrence int // 0 = any
	extensions []string
	effect     bool
	sequence   bool // true for responses:, false for respond:
	steps      []step
	line       int
}

type step struct {
	code    result.Code // 0 means raw form
	msg     *template.Template
	resData *template.Template
	ext     *template.Template
	raw     *template.Template
	delay   time.Duration
}

// Len returns the number of fixtures.
func (s *Set) Len() int { return len(s.fixtures) }

// HasEffect reports whether any fixture runs the core handler first.
func (s *Set) HasEffect() bool {
	for _, f := range s.fixtures {
		if f.effect {
			return true
		}
	}
	return false
}

// UsesLogin reports whether any fixture matches on the session login.
func (s *Set) UsesLogin() bool {
	for _, f := range s.fixtures {
		if f.login != "" {
			return true
		}
	}
	return false
}

// Summary returns one description line per fixture in file order.
func (s *Set) Summary() []string {
	dash := func(v string) string {
		if v == "" {
			return "-"
		}
		return v
	}
	out := make([]string, 0, len(s.fixtures))
	for _, f := range s.fixtures {
		occ := "-"
		if f.occurrence > 0 {
			occ = fmt.Sprint(f.occurrence)
		}
		kind := "repeat"
		if f.sequence {
			kind = "sequence"
		}
		eff := "none"
		if f.effect {
			eff = EffectCore
		}
		out = append(out, fmt.Sprintf("fixture %q: command=%s object=%s id=%s login=%s occurrence=%s extensions=%d responses=%d (%s) effect=%s",
			f.name, dash(f.command), dash(f.object), dash(f.id), dash(f.login), occ, len(f.extensions), len(f.steps), kind, eff))
	}
	return out
}

// RequestFields returns a fresh copy of the field names accepted by {{req "field"}}.
func RequestFields() []string {
	return []string{"id", "name", "clID", "clTRID", "command", "object", "transferOp", "pollOp", "msgID"}
}
