package record

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strings"

	"github.com/riftcell/epp-test/internal/eppsim/command"
)

// Rewriter rewrites element text and attribute values by byte-offset splicing
// on the original document. Prefixes, attribute order and untouched bytes are
// preserved. It fails closed on anything it cannot parse safely.
type Rewriter struct {
	// Text is called once per element that has non-whitespace text; path
	// includes the element itself, with resolved namespace URIs in Name.Space.
	Text func(path []xml.Name, value string) (repl string, ok bool)
	// Attr is called for every attribute, xmlns declarations included.
	Attr func(path []xml.Name, attr xml.Name, value string) (repl string, ok bool)
	// DropComments removes all comments.
	DropComments bool
}

type span struct{ start, end int64 }

type edit struct {
	start, end int64
	repl       string
}

type frameState struct {
	name    xml.Name
	spans   []span
	decoded strings.Builder
}

var attrRe = regexp.MustCompile(`([A-Za-z_][\w.:-]*)\s*=\s*("[^"]*"|'[^']*')`)

func escapeText(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s)) //nolint:errcheck // bytes.Buffer never fails
	return b.String()
}

// escapeAttr relies on xml.EscapeText, which already escapes both quote characters.
func escapeAttr(s string) string { return escapeText(s) }

func pathOf(stack []*frameState) []xml.Name {
	p := make([]xml.Name, len(stack))
	for i, f := range stack {
		p[i] = f.name
	}
	return p
}

// Apply returns a rewritten copy of doc; doc itself is never modified.
func (r Rewriter) Apply(doc []byte) ([]byte, error) {
	dec := xml.NewDecoder(bytes.NewReader(doc))
	dec.Strict = true
	var (
		stack    []*frameState
		edits    []edit
		sawRoot  bool
		sawStart bool
	)
	for {
		start := dec.InputOffset()
		tok, err := dec.Token()
		end := dec.InputOffset()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("record: rewrite: %w", err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if len(stack)+1 > command.MaxDepth {
				return nil, fmt.Errorf("record: rewrite: nesting deeper than %d", command.MaxDepth)
			}
			sawRoot, sawStart = true, true
			f := &frameState{name: t.Name}
			stack = append(stack, f)
			if r.Attr != nil && len(t.Attr) > 0 {
				e, err := r.attrEdits(doc[start:end], start, pathOf(stack), t)
				if err != nil {
					return nil, err
				}
				edits = append(edits, e...)
			}
		case xml.CharData:
			if len(stack) > 0 {
				f := stack[len(stack)-1]
				f.spans = append(f.spans, span{start, end})
				f.decoded.Write(t)
			}
		case xml.EndElement:
			f := stack[len(stack)-1]
			if len(f.spans) > 0 && r.Text != nil && strings.TrimSpace(f.decoded.String()) != "" {
				if repl, ok := r.Text(pathOf(stack), f.decoded.String()); ok {
					for i, s := range f.spans {
						text := ""
						if i == 0 {
							text = escapeText(repl)
						}
						edits = append(edits, edit{s.start, s.end, text})
					}
				}
			}
			stack = stack[:len(stack)-1]
		case xml.Directive:
			return nil, errors.New("record: rewrite: DOCTYPE/directive not allowed")
		case xml.ProcInst:
			if t.Target != "xml" || sawStart || start != 0 {
				return nil, errors.New("record: rewrite: processing instruction not allowed")
			}
		case xml.Comment:
			if r.DropComments {
				edits = append(edits, edit{start, end, ""})
			}
		}
	}
	if len(stack) != 0 {
		return nil, errors.New("record: rewrite: unclosed element")
	}
	if !sawRoot {
		return nil, errors.New("record: rewrite: no root element")
	}
	return splice(doc, edits)
}

func (r Rewriter) attrEdits(raw []byte, base int64, path []xml.Name, t xml.StartElement) ([]edit, error) {
	m := attrRe.FindAllSubmatchIndex(raw, -1)
	if len(m) != len(t.Attr) {
		return nil, errors.New("record: rewrite: attribute scan mismatch")
	}
	var out []edit
	for i, a := range t.Attr {
		repl, ok := r.Attr(path, a.Name, a.Value)
		if !ok {
			continue
		}
		vs, ve := m[i][4]+1, m[i][5]-1 // inside the quotes
		out = append(out, edit{base + int64(vs), base + int64(ve), escapeAttr(repl)})
	}
	return out, nil
}

func splice(doc []byte, edits []edit) ([]byte, error) {
	sort.SliceStable(edits, func(i, j int) bool { return edits[i].start < edits[j].start })
	out := bytes.NewBuffer(make([]byte, 0, len(doc)))
	var pos int64
	for _, e := range edits {
		if e.start < pos || e.end < e.start || e.end > int64(len(doc)) {
			return nil, errors.New("record: rewrite: overlapping edits")
		}
		out.Write(doc[pos:e.start])
		out.WriteString(e.repl)
		pos = e.end
	}
	out.Write(doc[pos:])
	return out.Bytes(), nil
}
