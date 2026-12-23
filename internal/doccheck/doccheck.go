// Package doccheck holds the helpers that keep the documentation index, the doc sections and the sample tests in step.
// It reads Markdown with plain string handling and Go source with go/parser; it has no other dependencies.
package doccheck

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"regexp"
	"strings"
	"unicode"
)

// Heading is one Markdown heading outside fenced code.
type Heading struct {
	Level      int
	Text, Slug string
	Line       int // zero-based line index
}

// Fence is one fenced code block.
type Fence struct {
	Lang, Body   string
	ExemptReason string
	Exempt       bool
}

var (
	headingRe = regexp.MustCompile(`^(#{1,6})\s+(.*?)\s*$`)
	exemptRe  = regexp.MustCompile(`^<!--\s*sample:none:\s*(.*?)\s*-->$`)
	labelRe   = regexp.MustCompile(`^\*\*(Problem|Switch on|Lifecycle defaults|Request and response|Poll message|Source and confidence)\.\*\*`)
)

// Slug returns the GitHub anchor for a heading text.
func Slug(heading string) string {
	s := strings.ToLower(strings.TrimSpace(heading))
	s = strings.ReplaceAll(s, "`", "")
	var b strings.Builder
	for _, r := range s {
		switch {
		case unicode.IsLetter(r), unicode.IsDigit(r), r == '-', r == '_':
			b.WriteRune(r)
		case r == ' ':
			b.WriteRune('-')
		}
	}
	return b.String()
}

func isFenceLine(l string) bool { return strings.HasPrefix(strings.TrimSpace(l), "```") }

// Headings lists the headings of md, skipping fenced code. Duplicate slugs get -1, -2 suffixes.
func Headings(md string) []Heading {
	var out []Heading
	seen := map[string]int{}
	in := false
	for i, l := range strings.Split(md, "\n") {
		if isFenceLine(l) {
			in = !in
			continue
		}
		if in {
			continue
		}
		m := headingRe.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		slug := Slug(m[2])
		if n := seen[slug]; n > 0 {
			seen[slug]++
			slug = fmt.Sprintf("%s-%d", slug, n)
		} else {
			seen[slug] = 1
		}
		out = append(out, Heading{Level: len(m[1]), Text: m[2], Slug: slug, Line: i})
	}
	return out
}

// Section returns the text from the heading with the given anchor to the line before the next heading of the same or higher level.
func Section(md, anchor string) (string, bool) {
	hs := Headings(md)
	lines := strings.Split(md, "\n")
	for i, h := range hs {
		if h.Slug != anchor {
			continue
		}
		end := len(lines)
		for _, n := range hs[i+1:] {
			if n.Level <= h.Level {
				end = n.Line
				break
			}
		}
		return strings.Join(lines[h.Line:end], "\n"), true
	}
	return "", false
}

// Fences returns the fenced blocks of body in order.
func Fences(body string) []Fence {
	var out []Fence
	lines := strings.Split(body, "\n")
	for i := 0; i < len(lines); i++ {
		if !isFenceLine(lines[i]) {
			continue
		}
		f := Fence{Lang: strings.ToLower(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(lines[i]), "```")))}
		if j := strings.IndexAny(f.Lang, " \t{"); j >= 0 {
			f.Lang = f.Lang[:j]
		}
		if i > 0 {
			if m := exemptRe.FindStringSubmatch(strings.TrimSpace(lines[i-1])); m != nil {
				f.Exempt, f.ExemptReason = true, m[1]
			}
		}
		var b []string
		i++
		for ; i < len(lines) && !isFenceLine(lines[i]); i++ {
			b = append(b, lines[i])
		}
		f.Body = strings.Join(b, "\n")
		out = append(out, f)
	}
	return out
}

var switchPhrases = []string{"flag", "env var", "go option", "eppmock option", "profile-file key"}

// CheckLabels returns one problem per missing section label and per Switch on surface that is not named.
func CheckLabels(id, body string) []string {
	required := []string{"Problem", "Switch on", "Lifecycle defaults", "Request and response", "Poll message", "Source and confidence"}
	if id == "MOD-06" {
		required = []string{"Problem", "Switch on", "Source and confidence"}
	}
	lines := strings.Split(body, "\n")
	have := map[string]bool{}
	var switchText []string
	inSwitch, in := false, false
	for _, l := range lines {
		if isFenceLine(l) {
			in = !in
		}
		if !in {
			if m := labelRe.FindStringSubmatch(l); m != nil {
				have[m[1]] = true
				inSwitch = m[1] == "Switch on"
			} else if headingRe.MatchString(l) {
				inSwitch = false
			}
		}
		if inSwitch {
			switchText = append(switchText, l)
		}
	}
	var problems []string
	for _, r := range required {
		if !have[r] {
			problems = append(problems, fmt.Sprintf("missing label **%s.**", r))
		}
	}
	if id != "MOD-06" && have["Switch on"] {
		low := strings.ToLower(strings.Join(switchText, "\n"))
		for _, p := range switchPhrases {
			if !strings.Contains(low, p) {
				problems = append(problems, fmt.Sprintf("Switch on text does not name the surface %q", p))
			}
		}
	}
	return problems
}

// CheckBlocks returns one problem per go, yaml or xml fence in body that no constant covers.
func CheckBlocks(body string, constants []string) []string {
	checked := map[string]bool{"go": true, "yaml": true, "yml": true, "xml": true}
	exempt := map[string]bool{"sh": true, "bash": true, "shell": true, "console": true, "dockerfile": true, "text": true, "json": true, "make": true}
	var problems []string
	for _, f := range Fences(body) {
		first := strings.TrimSpace(strings.SplitN(strings.TrimSpace(f.Body), "\n", 2)[0])
		if f.Exempt {
			if strings.TrimSpace(f.ExemptReason) == "" {
				problems = append(problems, fmt.Sprintf("sample:none exemption has no reason (block starting %q)", first))
			}
			continue
		}
		if f.Lang == "" {
			problems = append(problems, fmt.Sprintf("tag the fence: block starting %q has no language", first))
			continue
		}
		if exempt[f.Lang] || !checked[f.Lang] {
			continue
		}
		text := strings.TrimSpace(f.Body)
		covered := false
		for _, c := range constants {
			c = strings.TrimSpace(c)
			if c == "" {
				continue
			}
			if text == c || (len(c) >= 20 && strings.Contains(text, c)) {
				covered = true
				break
			}
		}
		if !covered {
			problems = append(problems, fmt.Sprintf("%s block starting %q matches no sample constant", f.Lang, first))
		}
	}
	return problems
}

// TestFuncs returns the names of the top-level functions (no receiver) declared in the Go file at path.
func TestFuncs(path string) (map[string]bool, error) {
	f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	out := map[string]bool{}
	for _, d := range f.Decls {
		if fd, ok := d.(*ast.FuncDecl); ok && fd.Recv == nil {
			out[fd.Name.Name] = true
		}
	}
	return out, nil
}
