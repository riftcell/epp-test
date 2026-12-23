//go:build unit

package examples_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"

	"github.com/riftcell/epp-test/internal/doccheck"
)

const repoRoot = ".."

// expectedShipped is the full list of request IDs the index must carry; a new row forces an update here.
var expectedShipped = []string{
	"FAULT-03", "FAULT-04", "FAULT-05", "FAULT-06", "FAULT-07", "FAULT-08", "FAULT-09", "FAULT-10", "FAULT-11",
	"INFRA-07", "INFRA-08", "INFRA-09", "MOD-06", "MOD-07",
	"STATE-07", "MOCK-10", "MOCK-11", "MOCK-12", "MOCK-13", "LIFE-10",
	"EVT-01", "EVT-02", "EVT-03", "EVT-04", "EVT-05", "EVT-06", "EVT-07", "EVT-08", "EVT-09", "EVT-10", "EVT-11",
	"PROF-17", "PROF-18", "PROF-25", "PROF-26", "PROF-27", "PROF-28", "OBJ-09",
	"PROF-19", "PROF-20", "PROF-21", "PROF-22", "PROF-23", "PROF-24",
	"RRI-06", "RRI-07", "RRI-08", "RRI-09", "RRI-10", "RRI-16", "RRI-17", "RRI-18", "XSD-04",
}

var expectedPlanned = []string{
	"FAULT-F3", "RRI-F5", "MOCK-F1", "MOCK-F2", "XSD-F1", "TLS-F1", "SESS-F1", "FAULT-F4",
	"HELP-F1", "FAULT-F5", "EXT-F1", "RRI-F1", "RRI-F2", "RRI-F3", "EVT-F1",
}

func readRepo(t *testing.T, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(repoRoot, rel))
	require.NoError(t, err, rel)
	return string(b)
}

func loadIndex(t *testing.T) *doccheck.Index {
	t.Helper()
	idx, err := doccheck.ParseIndex(readRepo(t, "docs/client-test-unblockers.md"))
	require.NoError(t, err)
	return idx
}

func anchorSet(t *testing.T, docRel string) map[string]bool {
	t.Helper()
	set := map[string]bool{}
	for _, h := range doccheck.Headings(readRepo(t, docRel)) {
		set[h.Slug] = true
	}
	return set
}

func fileExists(rel string) bool {
	_, err := os.Stat(filepath.Join(repoRoot, rel))
	return err == nil
}

func TestIndexCoversExpectedRequirements(t *testing.T) {
	require.Len(t, expectedShipped, 53)
	idx := loadIndex(t)
	have := map[string]bool{}
	for _, r := range idx.Rows {
		have[r.ID] = true
	}
	want := map[string]bool{}
	for _, id := range expectedShipped {
		want[id] = true
		assert.True(t, have[id], "docs/client-test-unblockers.md has no row for %s", id)
	}
	for _, r := range idx.Rows {
		assert.True(t, want[r.ID], "row %q has ID %s which is not in expectedShipped; add it to the list", r.Request, r.ID)
	}

	planned := map[string]doccheck.PlannedRow{}
	for _, p := range idx.Planned {
		planned[p.ID] = p
	}
	for _, id := range expectedPlanned {
		p, ok := planned[id]
		if assert.True(t, ok, "Planned table has no row for %s", id) {
			assert.Equal(t, "v1.6 candidate", p.Status, "Planned row %s status", id)
		}
		assert.False(t, have[id], "%s is in the Planned table and also has a shipped row", id)
	}
}

func TestIndexRowsResolve(t *testing.T) {
	idx := loadIndex(t)
	rows := append(append([]doccheck.Row{}, idx.Rows...), idx.DockerRows...)
	for _, r := range rows {
		t.Run(r.ID, func(t *testing.T) {
			assert.NotEmpty(t, r.Docs, "%s has no doc link", r.ID)
			assert.NotEmpty(t, r.Samples, "%s has no sample link", r.ID)
			for _, d := range r.Docs {
				docRel := "docs/" + d.File
				if !fileExists(docRel) {
					assert.Fail(t, "missing doc", "%s links %s which does not exist", r.ID, docRel)
					continue
				}
				if d.Anchor != "" {
					assert.True(t, anchorSet(t, docRel)[d.Anchor], "%s links %s#%s but the file has no such heading", r.ID, docRel, d.Anchor)
				}
			}
			for _, s := range r.Samples {
				if !fileExists(s.Path) {
					assert.Fail(t, "missing sample", "%s links %s which does not exist", r.ID, s.Path)
					continue
				}
				if r.ID != "MOD-06" {
					assert.NotEmpty(t, s.Tests, "%s: sample %s lists no Test function", r.ID, s.Path)
				}
				if len(s.Tests) == 0 {
					continue
				}
				funcs, err := doccheck.TestFuncs(filepath.Join(repoRoot, s.Path))
				require.NoError(t, err, s.Path)
				for _, name := range s.Tests {
					assert.True(t, funcs[name], "%s names %s which is not a function in %s", r.ID, name, s.Path)
				}
			}
		})
	}
}

func TestIndexSamplesInExamples(t *testing.T) {
	idx := loadIndex(t)
	for _, r := range idx.Rows {
		for _, s := range r.Samples {
			if r.ID == "MOD-06" {
				continue
			}
			assert.True(t, strings.HasPrefix(s.Path, "examples/"), "%s sample %s is not under examples/", r.ID, s.Path)
		}
		if r.ID == "MOD-06" {
			var paths []string
			for _, s := range r.Samples {
				paths = append(paths, s.Path)
			}
			assert.Equal(t, []string{".github/workflows/ci.yml"}, paths, "MOD-06 samples")
			if fileExists(".github/workflows/ci.yml") {
				assert.Contains(t, "\n"+readRepo(t, ".github/workflows/ci.yml"), "\n  go-floor:", "MOD-06 needs the go-floor CI job")
			}
		}
	}
	for _, r := range idx.DockerRows {
		for _, s := range r.Samples {
			assert.True(t, strings.HasPrefix(s.Path, "testcontainers/eppmock/"), "%s sample %s is not under testcontainers/eppmock/", r.ID, s.Path)
		}
	}
}

func TestIndexSectionsHaveLabels(t *testing.T) {
	idx := loadIndex(t)
	type key struct{ file, anchor string }
	firstID := map[key]string{}
	onlyMod06 := map[key]bool{}
	var order []key
	for _, r := range idx.Rows {
		for _, d := range r.Docs {
			if d.Anchor == "" {
				continue
			}
			k := key{d.File, d.Anchor}
			if _, ok := firstID[k]; !ok {
				firstID[k] = r.ID
				onlyMod06[k] = true
				order = append(order, k)
			}
			if r.ID != "MOD-06" {
				onlyMod06[k] = false
			}
		}
	}
	byFile := map[string][]key{}
	var files []string
	for _, k := range order {
		if _, ok := byFile[k.file]; !ok {
			files = append(files, k.file)
		}
		byFile[k.file] = append(byFile[k.file], k)
	}
	for _, f := range files {
		t.Run(strings.ReplaceAll(f, "/", "_"), func(t *testing.T) {
			if !fileExists("docs/" + f) {
				assert.Fail(t, "missing doc", "docs/%s does not exist", f)
				return
			}
			md := readRepo(t, "docs/"+f)
			for _, k := range byFile[f] {
				body, ok := doccheck.Section(md, k.anchor)
				if !assert.True(t, ok, "docs/%s has no section #%s", f, k.anchor) {
					continue
				}
				id := firstID[k]
				if onlyMod06[k] {
					id = "MOD-06"
				}
				for _, p := range doccheck.CheckLabels(id, body) {
					assert.Fail(t, "section label", "docs/%s#%s (%s): %s", f, k.anchor, id, p)
				}
			}
		})
	}
}

type ledgerFile struct {
	Rules []struct {
		ID          string `yaml:"id"`
		Description string `yaml:"description"`
	} `yaml:"rules"`
}

func profileMatrix(t *testing.T) map[string]map[string]string {
	t.Helper()
	m, err := doccheck.ParseMatrix(readRepo(t, "docs/profiles/README.md"))
	require.NoError(t, err)
	return m
}

func profileFixes(t *testing.T, p string) []doccheck.FixRow {
	t.Helper()
	rows, err := doccheck.ParseFixTable(readRepo(t, "docs/profiles/"+p+".md"))
	require.NoError(t, err)
	return rows
}

func TestProfileFixTables(t *testing.T) {
	for _, p := range []string{"eurid", "nicat", "internetx"} {
		t.Run(p, func(t *testing.T) {
			rows := profileFixes(t, p)
			require.NotEmpty(t, rows, "docs/profiles/%s.md has no rows under \"## Fixes in v1.5\"", p)
			page := readRepo(t, "docs/profiles/"+p+".md")
			var ledgerText string
			if b, a, ok := strings.Cut(page, "<!-- ledger:begin -->"); ok {
				_ = b
				ledgerText, _, _ = strings.Cut(a, "<!-- ledger:end -->")
			}
			var led ledgerFile
			require.NoError(t, yaml.Unmarshal([]byte(readRepo(t, "internal/eppsim/profile/data/"+p+"/ledger.yaml")), &led))
			desc := map[string]string{}
			for _, r := range led.Rules {
				desc[r.ID] = r.Description
			}
			matrix := profileMatrix(t)
			for _, r := range rows {
				docRel := filepath.ToSlash(filepath.Join("docs/profiles", r.Doc.File))
				if assert.NotEmpty(t, r.Doc.File, "%s: no doc link", r.Fix) && assert.True(t, fileExists(docRel), "%s links %s which does not exist", r.Fix, docRel) {
					assert.True(t, anchorSet(t, docRel)[r.Doc.Anchor], "%s links %s#%s but no such heading", r.Fix, docRel, r.Doc.Anchor)
				}
				assert.NotEmpty(t, r.Samples, "%s: no sample link", r.Fix)
				for _, s := range r.Samples {
					if !assert.True(t, fileExists(s.Path), "%s links sample %s which does not exist", r.Fix, s.Path) {
						continue
					}
					assert.NotEmpty(t, s.Tests, "%s: sample %s lists no Test function", r.Fix, s.Path)
					funcs, err := doccheck.TestFuncs(filepath.Join(repoRoot, s.Path))
					require.NoError(t, err)
					for _, n := range s.Tests {
						assert.True(t, funcs[n], "%s names %s which is not in %s", r.Fix, n, s.Path)
					}
				}
				idRe := regexp.MustCompile(`\b` + regexp.QuoteMeta(r.Fix) + `\b`)
				assert.NotEmpty(t, r.LedgerRules, "%s: no ledger rows", r.Fix)
				for _, rule := range r.LedgerRules {
					assert.Contains(t, ledgerText, "`"+rule+"`", "docs/profiles/%s.md ledger block does not list %s (fix %s)", p, rule, r.Fix)
					d, ok := desc[rule]
					if assert.True(t, ok, "ledger.yaml of %s has no rule %s (fix %s)", p, rule, r.Fix) {
						assert.True(t, idRe.MatchString(d), "ledger rule %s description does not name %s", rule, r.Fix)
					}
				}
				want := "always"
				if r.NeedsLifecycle {
					want = "lifecycle-defaults"
				}
				if row, ok := matrix[r.Fix]; assert.True(t, ok, "docs/profiles/README.md matrix has no row for %s", r.Fix) {
					assert.Equal(t, want, row[p], "matrix cell for %s on %s", r.Fix, p)
				}
			}
		})
	}
}

func TestProfileMatrix(t *testing.T) {
	matrix := profileMatrix(t)
	for _, p := range []string{"eurid", "nicat", "internetx"} {
		have := map[string]bool{}
		for _, r := range profileFixes(t, p) {
			have[r.Fix] = true
		}
		for fix, cells := range matrix {
			if cells[p] != "-" && cells[p] != "" {
				assert.True(t, have[fix], "matrix says %s applies to %s (%s) but docs/profiles/%s.md has no fix row", fix, p, cells[p], p)
			}
		}
	}
}

func TestDocsDoNotMentionLocalNotes(t *testing.T) {
	localDir := "." + "plan" + "ning"
	skip := map[string]bool{"uat": true, "release-notes": true}
	var files []string
	for _, root := range []string{"docs", "examples", "testcontainers"} {
		_ = filepath.WalkDir(filepath.Join(repoRoot, root), func(p string, d os.DirEntry, err error) error {
			if err != nil {
				return nil //nolint:nilerr // best-effort walk: unreadable entries are skipped
			}
			if d.IsDir() {
				if skip[d.Name()] && root == "docs" {
					return filepath.SkipDir
				}
				return nil
			}
			if strings.HasSuffix(p, ".md") || strings.HasSuffix(p, ".go") {
				files = append(files, p)
			}
			return nil
		})
	}
	for _, f := range []string{"CHANGELOG.md", "README.md", "CONVENTIONS.md"} {
		files = append(files, filepath.Join(repoRoot, f))
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		assert.NotContains(t, string(b), localDir, f)
	}
}
