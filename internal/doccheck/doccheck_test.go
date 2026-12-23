//go:build unit

package doccheck

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func read(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	require.NoError(t, err)
	return string(b)
}

func TestSlug(t *testing.T) {
	for in, want := range map[string]string{
		"7. Runtime faults via /faults":       "7-runtime-faults-via-faults",
		"Pending actions (1001)":              "pending-actions-1001",
		"PROF-17: alias extension namespaces": "prof-17-alias-extension-namespaces",
		"`advance_clock`":                     "advance_clock",
		"foa3Notify on transfer requests":     "foa3notify-on-transfer-requests",
	} {
		assert.Equal(t, want, Slug(in), in)
	}
}

func TestHeadingsAndSection(t *testing.T) {
	md := read(t, "section_ok.md")
	var slugs []string
	for _, h := range Headings(md) {
		slugs = append(slugs, h.Slug)
	}
	assert.Contains(t, slugs, "dup")
	assert.Contains(t, slugs, "dup-1")
	assert.NotContains(t, slugs, "not-a-heading", "fenced lines are not headings")

	body, ok := Section(md, "full")
	require.True(t, ok)
	assert.Contains(t, body, "Deeper text.", "child headings are inside")
	assert.NotContains(t, body, "Only this.")
	_, ok = Section(md, "missing")
	assert.False(t, ok)

	child, ok := Section(md, "child")
	require.True(t, ok)
	assert.Contains(t, child, "Deeper text.")
	assert.NotContains(t, child, "**Problem.**")
}

func TestCheckLabels(t *testing.T) {
	md := read(t, "section_ok.md")
	full, _ := Section(md, "full")
	assert.Empty(t, CheckLabels("EVT-01", full))

	bare, _ := Section(md, "bare")
	p := CheckLabels("EVT-01", bare)
	joined := strings.Join(p, "\n")
	for _, w := range []string{"Lifecycle defaults", "Request and response", "Poll message", "Source and confidence", "go option", "eppmock option", "profile-file key"} {
		assert.Contains(t, joined, w)
	}
	assert.Len(t, p, 7)

	p = CheckLabels("MOD-06", "**Problem.** x\n**Switch on.** CI\n**Source and confidence.** y\n")
	assert.Empty(t, p)
	assert.Len(t, CheckLabels("MOD-06", "**Problem.** x\n"), 2)
}

func TestCheckBlocks(t *testing.T) {
	md := read(t, "section_ok.md")
	body, _ := Section(md, "fences")
	p := CheckBlocks(body, []string{`const sampleConstantHere = "twenty chars or more"`, "a: 1"})
	joined := strings.Join(p, "\n")
	assert.Contains(t, joined, "tag the fence")
	assert.Contains(t, joined, "no reason")
	assert.Contains(t, joined, `"// ## not a heading"`)
	assert.NotContains(t, joined, "x := 1", "exempted block")
	assert.NotContains(t, joined, "make test", "sh is exempt")
	assert.NotContains(t, joined, "a: 1")
	assert.Len(t, p, 3)

	full, _ := Section(md, "full")
	assert.Len(t, CheckBlocks(full, nil), 1)
	assert.Empty(t, CheckBlocks(full, []string{"<epp><command/></epp>"}))
	assert.Empty(t, CheckBlocks("```go\nfunc alpha() { xyz(1) }\n// extra\n```\n", []string{"func alpha() { xyz(1) }"}), "contains a long constant")
	assert.NotEmpty(t, CheckBlocks("```go\nshort\n```\n", []string{"s"}), "short constants only match by equality")
	assert.Empty(t, CheckBlocks("```yaml\nshort\n```\n", []string{"short"}))
}

func TestParseIndex(t *testing.T) {
	idx, err := ParseIndex(read(t, "index_ok.md"))
	require.NoError(t, err)
	require.Len(t, idx.Rows, 3, "prose DOC-10, the short row, the header and separator rows are skipped")
	for _, r := range idx.Rows {
		assert.NotEqual(t, "DOC-10", r.ID)
	}
	r := idx.Rows[0]
	assert.Equal(t, "FAULT-03", r.ID)
	assert.Equal(t, "Fault injection", r.Table)
	assert.Equal(t, []Link{{"Runtime", "how-to-a.md", "runtime"}, {"Other", "profiles/eurid.md", "other"}}, r.Docs)
	assert.Equal(t, []Sample{{"examples/faults/a_test.go", []string{"TestA", "TestB"}}, {"examples/admin/b_test.go", []string{"TestC"}}}, r.Samples)

	require.Len(t, idx.Planned, 1)
	assert.Equal(t, PlannedRow{"Something later", "FAULT-F3", "v1.6 candidate", "none"}, idx.Planned[0])
	require.Len(t, idx.DockerRows, 1)
	assert.Equal(t, "DOC-08", idx.DockerRows[0].ID)
}

func TestOwnedSections(t *testing.T) {
	idx, err := ParseIndex(read(t, "index_ok.md"))
	require.NoError(t, err)
	assert.Equal(t, []SectionRef{{"how-to-a.md", "runtime"}, {"profiles/eurid.md", "other"}}, OwnedSections(idx, "faults"))
	assert.Equal(t, []SectionRef{{"how-to-polling.md", "locks"}}, OwnedSections(idx, "admin"), "first row decides the owner")
}

func TestTestFuncs(t *testing.T) {
	fs, err := TestFuncs("doccheck_test.go")
	require.NoError(t, err)
	assert.True(t, fs["TestSlug"])
	assert.False(t, fs["Missing"])
	_, err = TestFuncs("nope.go")
	assert.Error(t, err)
}

func TestParseFixTableAndMatrix(t *testing.T) {
	md := "## Fixes in v1.5\n\n| Fix | What changes on the wire | Needs --lifecycle-defaults | Ledger rows | Doc section and sample |\n|---|---|---|---|---|\n" +
		"| PROF-25 | x | yes | `eurid.a.b`, `eurid.c.d` | [Doc](../how-to-x.md#anc), [`examples/admin/x_test.go`](../../examples/admin/x_test.go) (`TestX`) |\n\n" +
		"## Fixes by profile\n\n| Fix | eurid | nicat | internetx |\n|---|---|---|---|\n| PROF-25 | lifecycle-defaults | - | always |\n"
	rows, err := ParseFixTable(md)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, FixRow{Fix: "PROF-25", NeedsLifecycle: true, LedgerRules: []string{"eurid.a.b", "eurid.c.d"},
		Doc: Link{"Doc", "../how-to-x.md", "anc"}, Samples: []Sample{{"examples/admin/x_test.go", []string{"TestX"}}}}, rows[0])

	m, err := ParseMatrix(md)
	require.NoError(t, err)
	assert.Equal(t, map[string]map[string]string{"PROF-25": {"eurid": "lifecycle-defaults", "nicat": "-", "internetx": "always"}}, m)

	_, err = ParseFixTable(strings.Replace(md, "| yes |", "| maybe |", 1))
	assert.Error(t, err)
}

func TestParseRealIndex(t *testing.T) {
	b, err := os.ReadFile("../../docs/client-test-unblockers.md")
	require.NoError(t, err)
	idx, err := ParseIndex(string(b))
	require.NoError(t, err)
	assert.GreaterOrEqual(t, len(idx.Rows), 40)
}
