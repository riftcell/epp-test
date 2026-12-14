package fixture

import (
	"encoding/xml"
	"errors"
	"fmt"
	"strings"
	"text/template"
	"time"

	"github.com/riftcell/epp-test/internal/eppsim/result"
)

// Env is the per-request template input.
type Env struct {
	ClTRID string        // decoded clTRID from the request
	SvTRID func() string // allocates the next server transaction id; called at most once per Render
	Now    time.Time     // virtual clock (simtime), formatted as UTC RFC 3339
	Req    Request
}

// Rendered is a rendered fixture response. Raw != nil means a raw xml:/file: body, written verbatim (D-07). Otherwise
// the shorthand fields go through result.Build (the server sets ClTRID and SvTRID).
type Rendered struct {
	Raw     []byte
	Code    result.Code
	Msg     string
	ResData string
	Ext     string
	Delay   time.Duration
}

func esc(s string) string {
	var b strings.Builder
	if err := xml.EscapeText(&b, []byte(s)); err != nil {
		return ""
	}
	return b.String()
}

// Render expands the selected step. Every function's output is escaped with xml.EscapeText (D-06); request-derived
// values are untrusted. Templates are cloned per call, so concurrent renders are safe.
func (s Selection) Render(env Env) (Rendered, error) {
	st := s.fx.steps[s.step]
	var sv string
	var svDone bool
	funcs := template.FuncMap{
		"clTRID": func() string { return esc(env.ClTRID) },
		"svTRID": func() (string, error) {
			if !svDone {
				if env.SvTRID == nil {
					return "", errors.New("svTRID is not available")
				}
				sv, svDone = env.SvTRID(), true
			}
			return esc(sv), nil
		},
		"now": func() string { return esc(env.Now.UTC().Format(time.RFC3339)) },
		"req": func(name string) (string, error) {
			v, ok := env.Req.Field(name)
			if !ok {
				return "", fmt.Errorf("unknown request field %q", name)
			}
			return esc(v), nil
		},
	}
	exec := func(t *template.Template) (string, error) {
		if t == nil {
			return "", nil
		}
		c, err := t.Clone()
		if err != nil {
			return "", fmt.Errorf("fixture %q step %d: %w", s.fx.name, s.step+1, err)
		}
		var buf strings.Builder
		if err := c.Funcs(funcs).Execute(&buf, nil); err != nil {
			return "", fmt.Errorf("fixture %q step %d: %w", s.fx.name, s.step+1, err)
		}
		return buf.String(), nil
	}

	out := Rendered{Delay: st.delay}
	if st.raw != nil {
		body, err := exec(st.raw)
		if err != nil {
			return Rendered{}, err
		}
		out.Raw = []byte(body)
		return out, nil
	}
	var err error
	out.Code = st.code
	if out.Msg, err = exec(st.msg); err != nil {
		return Rendered{}, err
	}
	if out.ResData, err = exec(st.resData); err != nil {
		return Rendered{}, err
	}
	if out.Ext, err = exec(st.ext); err != nil {
		return Rendered{}, err
	}
	return out, nil
}
