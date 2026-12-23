package doccheck

import (
	"fmt"
	"path"
	"regexp"
	"strings"
)

// Link is a doc link; File is relative to the page that holds it.
type Link struct{ Text, File, Anchor string }

// Sample is a sample link with the Test names listed after it.
type Sample struct {
	Path  string // repo-relative, leading "../" removed
	Tests []string
}

// Row is one request row of the index.
type Row struct {
	ID, Request, Table string
	Docs               []Link
	Samples            []Sample
}

// PlannedRow is one row of the Planned table.
type PlannedRow struct{ Request, ID, Status, Notes string }

// Index is the parsed index page.
type Index struct {
	Rows, DockerRows []Row
	Planned          []PlannedRow
}

// SectionRef names a doc section by file (relative to docs/) and anchor.
type SectionRef struct{ DocFile, Anchor string }

// FixRow is one row of a profile page's fix table.
type FixRow struct {
	Fix            string
	NeedsLifecycle bool
	LedgerRules    []string
	Doc            Link
	Samples        []Sample
}

var (
	docLinkRe    = regexp.MustCompile(`\[([^\]]+)\]\(([^)#]+)(?:#([^)]*))?\)`)
	sampleLinkRe = regexp.MustCompile("\\[`?([^\\]`]+)`?\\]\\(([^)]+)\\)(?:\\s*\\(((?:`[^`]+`(?:,\\s*)?)+)\\))?")
	tickRe       = regexp.MustCompile("`([^`]+)`")
)

const (
	plannedHeading = "Planned (not in v1.5)"
	dockerHeading  = "eppmock docker samples (DOC-08)"
)

// tableRows returns the cells of each table row among lines, skipping separator rows. Fenced code is ignored.
func tableCells(line string) ([]string, bool) {
	t := strings.TrimSpace(line)
	if !strings.HasPrefix(t, "|") {
		return nil, false
	}
	t = strings.TrimSuffix(strings.TrimPrefix(t, "|"), "|")
	parts := strings.Split(t, "|")
	sep := true
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
		if strings.Trim(parts[i], "-: ") != "" {
			sep = false
		}
	}
	if sep {
		return nil, false
	}
	return parts, true
}

func docLinks(cell string) []Link {
	var out []Link
	for _, m := range docLinkRe.FindAllStringSubmatch(cell, -1) {
		if strings.HasPrefix(m[1], "`") {
			continue
		}
		out = append(out, Link{Text: m[1], File: m[2], Anchor: m[3]})
	}
	return out
}

func sampleLinks(cell string) []Sample {
	var out []Sample
	for _, m := range sampleLinkRe.FindAllStringSubmatch(cell, -1) {
		p := m[2]
		for strings.HasPrefix(p, "../") {
			p = strings.TrimPrefix(p, "../")
		}
		s := Sample{Path: p}
		for _, t := range tickRe.FindAllStringSubmatch(m[3], -1) {
			s.Tests = append(s.Tests, t[1])
		}
		out = append(out, s)
	}
	return out
}

// ParseIndex parses the request tables of the index page. Only table rows count; prose is ignored.
func ParseIndex(md string) (*Index, error) {
	idx := &Index{}
	heading := ""
	in := false
	for _, l := range strings.Split(md, "\n") {
		if isFenceLine(l) {
			in = !in
			continue
		}
		if in {
			continue
		}
		if m := headingRe.FindStringSubmatch(l); m != nil {
			if len(m[1]) == 2 {
				heading = m[2]
			}
			continue
		}
		c, ok := tableCells(l)
		if !ok || len(c) < 4 {
			continue
		}
		if c[1] == "Requirement" || c[1] == "Candidate" {
			continue
		}
		if heading == plannedHeading {
			idx.Planned = append(idx.Planned, PlannedRow{Request: c[0], ID: c[1], Status: c[2], Notes: c[3]})
			continue
		}
		r := Row{ID: c[1], Request: c[0], Table: heading, Docs: docLinks(c[2]), Samples: sampleLinks(c[3])}
		if heading == dockerHeading {
			idx.DockerRows = append(idx.DockerRows, r)
		} else {
			idx.Rows = append(idx.Rows, r)
		}
	}
	return idx, nil
}

// OwnedSections returns the unique doc sections owned by examples/<exampleDir>: the owner of a section is the
// directory of the first sample link of the first row that links it.
func OwnedSections(idx *Index, exampleDir string) []SectionRef {
	seen := map[SectionRef]bool{}
	var out []SectionRef
	for _, r := range idx.Rows {
		owner := ""
		if len(r.Samples) > 0 {
			if rest, ok := strings.CutPrefix(r.Samples[0].Path, "examples/"); ok {
				owner = strings.SplitN(path.Dir(rest), "/", 2)[0]
			}
		}
		for _, d := range r.Docs {
			if d.Anchor == "" {
				continue
			}
			ref := SectionRef{DocFile: d.File, Anchor: d.Anchor}
			if seen[ref] {
				continue
			}
			seen[ref] = true
			if owner == exampleDir {
				out = append(out, ref)
			}
		}
	}
	return out
}

// sectionTable returns the table rows (cells) under the "## heading" heading.
func sectionTable(md, heading string) [][]string {
	var out [][]string
	active, in := false, false
	for _, l := range strings.Split(md, "\n") {
		if isFenceLine(l) {
			in = !in
			continue
		}
		if in {
			continue
		}
		if m := headingRe.FindStringSubmatch(l); m != nil {
			active = len(m[1]) == 2 && m[2] == heading
			continue
		}
		if !active {
			continue
		}
		if c, ok := tableCells(l); ok {
			out = append(out, c)
		}
	}
	return out
}

// ParseFixTable parses the table under "## Fixes in v1.5" of a profile page.
func ParseFixTable(md string) ([]FixRow, error) {
	var out []FixRow
	for _, c := range sectionTable(md, "Fixes in v1.5") {
		if len(c) < 5 || c[0] == "Fix" {
			continue
		}
		r := FixRow{Fix: strings.Trim(c[0], "` ")}
		switch strings.ToLower(c[2]) {
		case "yes":
			r.NeedsLifecycle = true
		case "no":
		default:
			return nil, fmt.Errorf("fix %s: needs-lifecycle-defaults cell %q is not yes or no", r.Fix, c[2])
		}
		for _, m := range tickRe.FindAllStringSubmatch(c[3], -1) {
			r.LedgerRules = append(r.LedgerRules, m[1])
		}
		if ds := docLinks(c[4]); len(ds) > 0 {
			r.Doc = ds[0]
		}
		r.Samples = sampleLinks(c[4])
		// the doc link is not a sample link: drop samples whose text is not a backticked path
		var keep []Sample
		for _, s := range r.Samples {
			if strings.HasPrefix(s.Path, "examples/") || strings.HasPrefix(s.Path, "internal/") || strings.HasPrefix(s.Path, "testcontainers/") {
				keep = append(keep, s)
			}
		}
		r.Samples = keep
		out = append(out, r)
	}
	return out, nil
}

// ParseMatrix parses the table under "## Fixes by profile" into fix -> profile -> cell.
func ParseMatrix(md string) (map[string]map[string]string, error) {
	rows := sectionTable(md, "Fixes by profile")
	if len(rows) == 0 {
		return nil, fmt.Errorf("no table under \"## Fixes by profile\"")
	}
	head := rows[0]
	out := map[string]map[string]string{}
	for _, c := range rows[1:] {
		if len(c) != len(head) {
			continue
		}
		fix := strings.Trim(c[0], "` ")
		out[fix] = map[string]string{}
		for i := 1; i < len(c); i++ {
			out[fix][strings.ToLower(strings.Trim(head[i], "` "))] = strings.Trim(c[i], "` ")
		}
	}
	return out, nil
}
