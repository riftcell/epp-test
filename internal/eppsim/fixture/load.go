package fixture

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/riftcell/epp-test/internal/eppsim/command"
	"github.com/riftcell/epp-test/internal/eppsim/result"
)

// Parse validates in-memory YAML. name labels errors. file: bodies are an error here (no base directory).
func Parse(name string, data []byte) (*Set, []string, error) {
	return parseFile(name, data, "", false)
}

// LoadFile reads path; file: bodies resolve relative to the directory of path.
func LoadFile(p string) (*Set, []string, error) {
	data, err := os.ReadFile(p) //nolint:gosec // operator-supplied fixture path
	if err != nil {
		return nil, nil, fmt.Errorf("read fixtures: %w", err)
	}
	return parseFile(p, data, filepath.Dir(p), true)
}

func parseFile(name string, data []byte, baseDir string, hasBase bool) (*Set, []string, error) {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	var f File
	if err := dec.Decode(&f); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, nil, fmt.Errorf("%s: empty fixture file", name)
		}
		if strings.Contains(err.Error(), "!!map into string") {
			return nil, nil, fmt.Errorf("%s: %w (quote template expressions, e.g. msg: \"{{clTRID}}\")", name, err)
		}
		return nil, nil, fmt.Errorf("%s: %w", name, err)
	}
	lines := fixtureLines(data)
	if f.Version != Version {
		return nil, nil, fmt.Errorf("%s: version must be 1", name)
	}
	if len(f.Fixtures) == 0 {
		return nil, nil, fmt.Errorf("%s: no fixtures", name)
	}

	return compileFixtures(name, f.Fixtures, lines, baseDir, hasBase)
}

// compileFixtures validates and compiles fixtures; lines may be nil (line 0 in messages).
func compileFixtures(name string, fs []Fixture, lines []int, baseDir string, hasBase bool) (*Set, []string, error) {
	var errs []error
	var warnings []string
	set := &Set{source: name}
	seen := map[string]bool{}
	for i := range fs {
		fx := &fs[i]
		line := 0
		if i < len(lines) {
			line = lines[i]
		}
		label := fmt.Sprintf("fixture %q", fx.Name)
		if fx.Name == "" {
			label = fmt.Sprintf("fixture #%d", i+1)
		}
		v := &validator{
			prefix: fmt.Sprintf("%s:%d: %s: ", name, line, label),
			base:   baseDir, hasBase: hasBase,
		}
		c := v.fixture(fx, seen)
		c.line = line
		errs = append(errs, v.errs...)
		warnings = append(warnings, v.warns...)
		set.fixtures = append(set.fixtures, c)
	}
	if len(errs) > 0 {
		return nil, warnings, errors.Join(errs...)
	}
	return set, warnings, nil
}

// fixtureLines returns the YAML line of each item under the top-level fixtures key.
func fixtureLines(data []byte) []int {
	var root yaml.Node
	if err := yaml.Unmarshal(data, &root); err != nil || root.Kind != yaml.DocumentNode || len(root.Content) == 0 {
		return nil
	}
	m := root.Content[0]
	if m.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == "fixtures" && m.Content[i+1].Kind == yaml.SequenceNode {
			seq := m.Content[i+1]
			out := make([]int, len(seq.Content))
			for j, n := range seq.Content {
				out[j] = n.Line
			}
			return out
		}
	}
	return nil
}

type validator struct {
	prefix  string
	base    string
	hasBase bool
	errs    []error
	warns   []string
}

func (v *validator) bad(format string, args ...any) {
	v.errs = append(v.errs, errors.New(v.prefix+fmt.Sprintf(format, args...)))
}

func (v *validator) warn(msg string) { v.warns = append(v.warns, v.prefix+msg) }

// matching returns the command names matched by pattern ("" = all); ok is false for a bad pattern.
func matching(pattern string) ([]string, bool) {
	names := command.CommandNames()
	if pattern == "" {
		return names, true
	}
	if _, err := path.Match(pattern, "x"); err != nil {
		return nil, false
	}
	var out []string
	for _, n := range names {
		if ok, err := path.Match(pattern, n); err == nil && ok {
			out = append(out, n)
		}
	}
	return out, true
}

func (v *validator) fixture(fx *Fixture, seen map[string]bool) compiled {
	c := compiled{name: fx.Name}
	if fx.Name == "" {
		v.bad("name is required")
	} else if seen[fx.Name] {
		v.bad("duplicate fixture name")
	}
	seen[fx.Name] = true

	m := fx.Match
	c.command, c.object, c.id, c.login = m.Command, m.Object, m.ID, m.Login
	c.extensions = m.Extensions

	cmdOK := true
	var cmdNames []string
	if m.Command != "" {
		switch m.Command {
		case "hello", "login", "logout":
			v.bad("hello, login and logout stay core-owned")
			cmdOK = false
		default:
			names, ok := matching(m.Command)
			switch {
			case !ok:
				v.bad("command %q: bad pattern", m.Command)
				cmdOK = false
			case len(names) == 0:
				v.bad("command %q matches no command", m.Command)
				cmdOK = false
			default:
				cmdNames = names
			}
		}
	} else {
		cmdNames = command.CommandNames()
	}

	switch m.Object {
	case "", "domain", "contact", "host":
		if m.Object != "" && cmdOK {
			found := false
			for _, n := range cmdNames {
				if strings.HasPrefix(n, m.Object+":") {
					found = true
					break
				}
			}
			if !found {
				v.bad("object %q never matches command %q", m.Object, m.Command)
			}
		}
	default:
		v.bad("object must be domain, contact or host")
	}

	if m.ID != "" {
		if _, err := path.Match(m.ID, "x"); err != nil {
			v.bad("id %q: bad pattern", m.ID)
		} else if cmdOK && len(cmdNames) == 1 && cmdNames[0] == "poll" {
			v.bad("poll has no object id")
		}
	}

	if m.Occurrence != nil {
		if *m.Occurrence < 1 {
			v.bad("occurrence must be >= 1")
		} else {
			c.occurrence = *m.Occurrence
		}
		if len(fx.Responses) > 1 {
			v.bad("occurrence cannot be combined with a multi-step responses sequence")
		}
	}
	for _, e := range m.Extensions {
		if e == "" {
			v.bad("empty extension URI")
			break
		}
	}
	switch fx.Effect {
	case "":
	case EffectCore:
		c.effect = true
	default:
		v.bad("effect must be core")
	}

	var resps []Response
	switch {
	case fx.Respond != nil && len(fx.Responses) > 0, fx.Respond == nil && len(fx.Responses) == 0:
		v.bad("exactly one of respond or responses is required")
	case fx.Respond != nil:
		resps = []Response{*fx.Respond}
	default:
		resps = fx.Responses
		c.sequence = true
	}
	for k, r := range resps {
		c.steps = append(c.steps, v.step(k+1, r))
	}
	return c
}

func (v *validator) step(k int, r Response) step {
	var st step
	pre := fmt.Sprintf("response %d: ", k)
	n := 0
	if r.Code != 0 {
		n++
	}
	if r.XML != "" {
		n++
	}
	if r.File != "" {
		n++
	}
	if n != 1 {
		v.bad("%sexactly one of code, xml or file", pre)
	}
	if r.Code == 0 && (r.Msg != "" || r.ResData != "" || r.Extension != "") {
		v.bad("%smsg, resData and extension need code", pre)
	}
	if r.Code != 0 {
		if _, ok := result.Lookup(result.Code(r.Code)); !ok {
			v.bad("%sunknown result code %d", pre, r.Code)
		} else {
			st.code = result.Code(r.Code)
		}
	}
	if r.Delay != "" {
		d, err := time.ParseDuration(r.Delay)
		switch {
		case err != nil:
			v.bad("%sbad delay %q", pre, r.Delay)
		case d < 0:
			v.bad("%sdelay must be >= 0", pre)
		default:
			st.delay = d
		}
	}
	v.compileStep(k, r, &st)
	return st
}
