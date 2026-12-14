package fixture

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"text/template"
	"text/template/parse"
)

const unsupportedTemplate = `only {{clTRID}}, {{svTRID}}, {{now}} and {{req "field"}} are supported`

var funcNames = []string{"clTRID", "svTRID", "now", "req"}

var trIDRe = regexp.MustCompile(`<([A-Za-z_][\w.-]*:)?trID[\s>/]`)

// stubFuncs are used at parse time (unknown functions become parse errors) and for lint rendering.
func stubFuncs() template.FuncMap {
	return template.FuncMap{
		"clTRID": func() string { return "stub" },
		"svTRID": func() string { return "stub" },
		"now":    func() string { return "2000-01-01T00:00:00Z" },
		"req":    func(string) string { return "stub" },
	}
}

// compileText parses src, runs the static check and returns the template plus the set of used functions
// ("clTRID", "svTRID", "now", "req:<field>"). Empty src returns (nil, nil, nil).
func compileText(name, src string) (*template.Template, map[string]bool, error) {
	if src == "" {
		return nil, nil, nil
	}
	t, err := template.New(name).Option("missingkey=error").Funcs(stubFuncs()).Parse(src)
	if err != nil {
		return nil, nil, fmt.Errorf("parse: %w", err)
	}
	used := map[string]bool{}
	if t.Tree == nil || t.Root == nil {
		return t, used, nil
	}
	for _, n := range t.Root.Nodes {
		switch n := n.(type) {
		case *parse.TextNode:
		case *parse.ActionNode:
			if err := checkAction(n, used); err != nil {
				return nil, nil, err
			}
		default:
			return nil, nil, errors.New(unsupportedTemplate)
		}
	}
	return t, used, nil
}

func checkAction(n *parse.ActionNode, used map[string]bool) error {
	p := n.Pipe
	if p == nil || len(p.Decl) != 0 || len(p.Cmds) != 1 || len(p.Cmds[0].Args) == 0 {
		return errors.New(unsupportedTemplate)
	}
	args := p.Cmds[0].Args
	// {{"{{"}} is the literal-brace escape used for programmatic replay bodies (Phase 16, RESEARCH Pitfall 2).
	if len(args) == 1 {
		if sn, isStr := args[0].(*parse.StringNode); isStr && sn.Text == "{{" {
			return nil
		}
	}
	id, ok := args[0].(*parse.IdentifierNode)
	if !ok || !slices.Contains(funcNames, id.Ident) {
		return errors.New(unsupportedTemplate)
	}
	if id.Ident != "req" {
		if len(args) != 1 {
			return errors.New(unsupportedTemplate)
		}
		used[id.Ident] = true
		return nil
	}
	if len(args) != 2 {
		return errors.New(`req needs one quoted field name`)
	}
	s, ok := args[1].(*parse.StringNode)
	if !ok {
		return errors.New(`req needs one quoted field name`)
	}
	if !slices.Contains(RequestFields(), s.Text) {
		return fmt.Errorf("unknown request field %q", s.Text)
	}
	used["req:"+s.Text] = true
	return nil
}

// lintRender executes t with the stub functions.
func lintRender(t *template.Template) (string, error) {
	var buf bytes.Buffer
	if err := t.Execute(&buf, nil); err != nil {
		return "", fmt.Errorf("render: %w", err)
	}
	return buf.String(), nil
}

// wellFormedFragment checks that s is a well-formed XML fragment.
func wellFormedFragment(s string) error {
	dec := xml.NewDecoder(bytes.NewReader([]byte("<fixture-root>" + s + "</fixture-root>")))
	dec.Strict = true
	for {
		_, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("xml: %w", err)
		}
	}
}

// rawRoot returns the local name of the first element of the document s.
func rawRoot(s string) (string, error) {
	dec := xml.NewDecoder(bytes.NewReader([]byte(s)))
	dec.Strict = true
	root := ""
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			if root == "" {
				return "", errors.New("no root element")
			}
			return root, nil
		}
		if err != nil {
			return "", fmt.Errorf("xml: %w", err)
		}
		if se, ok := tok.(xml.StartElement); ok && root == "" {
			root = se.Name.Local
		}
	}
}

// compileStep compiles the templates of one response and appends problems to the validator.
func (v *validator) compileStep(k int, r Response, st *step) {
	pre := fmt.Sprintf("response %d: ", k)
	if r.Code != 0 {
		if t, _, err := compileText("msg", r.Msg); err != nil {
			v.bad("%smsg: %v", pre, err)
		} else {
			st.msg = t
		}
		st.resData = v.fragment(pre, "resData", r.ResData)
		st.ext = v.fragment(pre, "extension", r.Extension)
		return
	}
	body := r.XML
	if r.File != "" {
		if !v.hasBase {
			v.bad("%sfile: needs a fixture file path (not available for in-memory fixtures)", pre)
			return
		}
		p := r.File
		if !filepath.IsAbs(p) {
			p = filepath.Join(v.base, p)
		}
		data, err := os.ReadFile(p) //nolint:gosec // operator-supplied fixture body path
		if err != nil {
			v.bad("%sread file %q: %v", pre, r.File, err)
			return
		}
		body = string(data)
	}
	if body == "" {
		return
	}
	t, used, err := compileText("body", body)
	if err != nil {
		v.bad("%sbody: %v", pre, err)
		return
	}
	rendered, err := lintRender(t)
	if err != nil {
		v.bad("%sbody: %v", pre, err)
		return
	}
	root, err := rawRoot(rendered)
	if err != nil {
		v.bad("%sxml body is not well-formed: %v", pre, err)
		return
	}
	if root != "epp" {
		v.bad("%sxml body root must be <epp>", pre)
		return
	}
	if trIDRe.MatchString(body) && !used["clTRID"] && !used["svTRID"] && !used["req:clTRID"] {
		v.warn(pre + "raw body has <trID> but no {{clTRID}} or {{svTRID}}; it is sent verbatim")
	}
	st.raw = t
}

// fragment compiles and lints an XML fragment template.
func (v *validator) fragment(pre, what, src string) *template.Template {
	t, _, err := compileText(what, src)
	if err != nil {
		v.bad("%s%s: %v", pre, what, err)
		return nil
	}
	if t == nil {
		return nil
	}
	rendered, err := lintRender(t)
	if err == nil {
		err = wellFormedFragment(rendered)
	}
	if err != nil {
		v.bad("%s%s is not well-formed XML: %v", pre, what, err)
		return nil
	}
	return t
}
