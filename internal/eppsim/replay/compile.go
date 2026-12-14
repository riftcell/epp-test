package replay

import (
	"encoding/xml"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/riftcell/epp-test/internal/eppsim/command"
	"github.com/riftcell/epp-test/internal/eppsim/fixture"
	"github.com/riftcell/epp-test/pkg/epp/record"
)

const (
	nsEPP       = "urn:ietf:params:xml:ns:epp-1.0"
	markClTRID  = "@@EPP-REPLAY-CLTRID@@"
	markSvTRID  = "@@EPP-REPLAY-SVTRID@@"
	manyFixture = 2000
)

// Options configures Compile.
type Options struct {
	ClockStart time.Time    // the server's resolved virtual clock start
	Warn       func(string) // nil = log.Printf
}

// Result is the outcome of Compile.
type Result struct {
	Set         *fixture.Set
	Exchanges   int           // compiled exchanges
	Keys        int           // fixtures produced
	CommandOnly int           // fixtures keyed by command only (UD-01/UD-02)
	Skipped     int           // exchanges skipped
	Shift       time.Duration // applied date shift
}

// Summary renders the one-line startup summary.
func (r Result) Summary(source string, strict bool) string {
	return fmt.Sprintf("replay=%s (%d exchanges, %d keys, %d keyed by command only, shift=%s, strict=%t)",
		source, r.Exchanges, r.Keys, r.CommandOnly, r.Shift, strict)
}

type group struct {
	command, id string
	steps       []string
	idLabel     string
}

// Compile turns a recording into an effect-free fixture Set.
func Compile(rec *record.Recording, opts Options) (Result, error) {
	var res Result
	if rec == nil {
		return res, errors.New("replay: nil recording")
	}
	warn := opts.Warn
	if warn == nil {
		warn = func(s string) { log.Print(s) }
	}
	clock := opts.ClockStart.UTC()
	start := recordingStart(rec)
	var delta time.Duration
	if start.IsZero() {
		warn("replay: no recording start found; dates are not shifted")
	} else {
		delta = clock.Sub(start)
		if !start.Add(delta).Equal(clock) {
			return res, fmt.Errorf("replay: clock start %s is too far from recording start %s",
				clock.Format(time.RFC3339), start.Format(time.RFC3339))
		}
	}
	res.Shift = delta

	var order []string
	groups := map[string]*group{}
	for _, ex := range rec.Exchanges {
		if !command.IsCommandName(ex.Command) {
			warn(fmt.Sprintf("replay: exchange seq %d (%s) skipped: not a replayable command", ex.Seq, ex.Command))
			res.Skipped++
			continue
		}
		if !isResponse(ex.Response) {
			warn(fmt.Sprintf("replay: exchange seq %d (%s) skipped: response is not an epp-1.0 response", ex.Seq, ex.Command))
			res.Skipped++
			continue
		}
		body, err := prepare(ex.Response, delta)
		if err != nil {
			return res, fmt.Errorf("replay: exchange seq %d: %w", ex.Seq, err)
		}
		k := keyFor(ex)
		gk := ex.Command + "\x00" + k
		g := groups[gk]
		if g == nil {
			g = &group{command: ex.Command, id: k, idLabel: "*"}
			if k != "" {
				g.idLabel = ex.ID
			}
			groups[gk] = g
			order = append(order, gk)
		}
		g.steps = append(g.steps, body)
		res.Exchanges++
	}
	if res.Exchanges == 0 {
		return res, errors.New("replay: recording has no replayable exchanges")
	}
	fx := make([]fixture.RawFixture, 0, len(order))
	for i, gk := range order {
		g := groups[gk]
		if g.id == "" {
			res.CommandOnly++
		}
		fx = append(fx, fixture.RawFixture{
			Name:    fmt.Sprintf("replay:%d:%s:%s", i+1, g.command, g.idLabel),
			Command: g.command, ID: g.id, Steps: g.steps,
		})
	}
	if len(fx) > manyFixture {
		warn(fmt.Sprintf("replay: %d fixtures; matching is linear per command", len(fx)))
	}
	set, warns, err := fixture.NewRawSet("replay", fx)
	if err != nil {
		return res, fmt.Errorf("replay: %w", err)
	}
	for _, w := range warns {
		warn(w)
	}
	res.Set, res.Keys = set, len(fx)
	return res, nil
}

// keyFor returns the fixture match id for an exchange.
// Decision UD-01 (user-confirmed, RESEARCH open question 1): pseudonymised ids key on the command only, in recorded order.
// Decision UD-02 (user-confirmed, RESEARCH open question 4): poll req and ack share one ordered sequence (Match cannot key on pollOp).
func keyFor(ex record.Exchange) string {
	if ex.Command == "poll" || ex.IDRedacted || ex.ID == "" {
		return ""
	}
	return globEscape(ex.ID)
}

func globEscape(s string) string {
	var b strings.Builder
	for _, r := range s {
		if strings.ContainsRune(`\*?[`, r) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// isResponse reports whether doc is <epp><response> in the epp-1.0 namespace.
func isResponse(doc string) bool {
	dec := xml.NewDecoder(strings.NewReader(doc))
	depth := 0
	for {
		tok, err := dec.Token()
		if err != nil {
			return false
		}
		if se, ok := tok.(xml.StartElement); ok {
			depth++
			if se.Name.Space != nsEPP {
				return false
			}
			if depth == 1 && se.Name.Local != "epp" {
				return false
			}
			if depth == 2 {
				return se.Name.Local == "response"
			}
		}
	}
}

// prepare shifts dates, restamps trIDs and escapes literal braces.
func prepare(doc string, delta time.Duration) (string, error) {
	if strings.Contains(doc, markClTRID) || strings.Contains(doc, markSvTRID) {
		return "", errors.New("response contains a reserved replay marker")
	}
	rw := record.Rewriter{
		Text: func(path []xml.Name, v string) (string, bool) {
			if n := len(path); n >= 2 && path[n-2].Space == nsEPP && path[n-2].Local == "trID" && path[n-1].Space == nsEPP {
				switch path[n-1].Local {
				case "clTRID":
					return markClTRID, true
				case "svTRID":
					return markSvTRID, true
				}
			}
			return shiftValue(v, delta)
		},
		Attr: func(_ []xml.Name, _ xml.Name, v string) (string, bool) { return shiftValue(v, delta) },
	}
	out, err := rw.Apply([]byte(doc))
	if err != nil {
		return "", fmt.Errorf("%w", err)
	}
	s := strings.ReplaceAll(string(out), "{{", `{{"{{"}}`)
	s = strings.ReplaceAll(s, markClTRID, "{{clTRID}}")
	s = strings.ReplaceAll(s, markSvTRID, "{{svTRID}}")
	return s, nil
}
