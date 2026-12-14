//go:build unit

// This is the PROF-02 CI gate. It carries the unit build tag (CONVENTIONS section 8) and runs in `make test-unit`,
// which CI runs on every push.
package profile

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func goodRule(id string) Rule {
	return Rule{
		ID: id, Confidence: Inferred, Description: "d",
		Source: Source{URL: "https://example.com/x", Retrieved: "2026-12-11"},
	}
}

func TestValidateLedger(t *testing.T) {
	mut := func(f func(r *Rule)) Ledger {
		r := goodRule("nicat.a.b")
		f(&r)
		return Ledger{Profile: "nicat", Rules: []Rule{r}}
	}
	tests := []struct {
		name string
		l    Ledger
		want string // "" = valid
	}{
		{"valid", mut(func(*Rule) {}), ""},
		{"empty url", mut(func(r *Rule) { r.Source.URL = "" }), "nicat.a.b: empty source.url"},
		{"no scheme", mut(func(r *Rule) { r.Source.URL = "example.com/x" }), "nicat.a.b: source.url"},
		{"ftp scheme", mut(func(r *Rule) { r.Source.URL = "ftp://example.com/x" }), "nicat.a.b: source.url"},
		{"no host", mut(func(r *Rule) { r.Source.URL = "https:///x" }), "nicat.a.b: source.url"},
		{"empty retrieved", mut(func(r *Rule) { r.Source.Retrieved = "" }), "nicat.a.b: empty source.retrieved"},
		{"bad retrieved", mut(func(r *Rule) { r.Source.Retrieved = "11/12/2026" }), "must be YYYY-MM-DD"},
		{"empty confidence", mut(func(r *Rule) { r.Confidence = "" }), "empty confidence"},
		{"verified", mut(func(r *Rule) { r.Confidence = Verified }), "reserved until OT&E verification"},
		{"maybe", mut(func(r *Rule) { r.Confidence = "maybe" }), `confidence "maybe"`},
		{"empty description", mut(func(r *Rule) { r.Description = "" }), "empty description"},
		{"bad id", mut(func(r *Rule) { r.ID = "nicat.x" }), "id does not match"},
		{"wrong prefix", mut(func(r *Rule) { r.ID = "eurid.a.b" }), "id prefix does not match profile nicat"},
		{"profile field", Ledger{Profile: "eurid", Rules: []Rule{goodRule("nicat.a.b")}}, "profile field"},
		{"no rules", Ledger{Profile: "nicat"}, "no rules"},
		{"duplicate", Ledger{Profile: "nicat", Rules: []Rule{goodRule("nicat.a.b"), goodRule("nicat.a.b")}}, "duplicate id"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateLedger("nicat", tc.l)
			if tc.want == "" {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}

	t.Run("all problems reported together", func(t *testing.T) {
		err := ValidateLedger("nicat", mut(func(r *Rule) { r.Source.URL = ""; r.Source.Retrieved = ""; r.Confidence = "" }))
		require.Error(t, err)
		for _, w := range []string{"source.url", "source.retrieved", "empty confidence"} {
			assert.Contains(t, err.Error(), w)
		}
	})
}

func TestParseLedgerStrict(t *testing.T) {
	_, err := ParseLedger([]byte("profile: nicat\nrules: []\nbogus: 1\n"))
	require.Error(t, err)
}

func TestEmbeddedLedgersValid(t *testing.T) {
	for _, name := range Names() {
		if name == "generic" {
			continue
		}
		l, err := LedgerFor(name)
		require.NoError(t, err, name)
		assert.NotEmpty(t, l.Rules)
	}
}

// ruleUsage walks root for non-test .go files and returns rule id -> places that use it, plus every named
// profile's profile.yaml citations.
func ruleUsage(root string) (map[string][]string, error) {
	used := map[string][]string{}
	add := func(id, where string) { used[id] = append(used[id], where) }
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		consts := map[string]string{} // const name -> id
		ownIdent := map[*ast.Ident]bool{}
		ast.Inspect(f, func(n ast.Node) bool {
			vs, ok := n.(*ast.ValueSpec)
			if !ok {
				return true
			}
			for i, name := range vs.Names {
				if i >= len(vs.Values) {
					continue
				}
				bl, ok := vs.Values[i].(*ast.BasicLit)
				if !ok || bl.Kind != token.STRING {
					continue
				}
				if s, err := strconv.Unquote(bl.Value); err == nil && RuleIDPattern.MatchString(s) {
					consts[name.Name] = s
					ownIdent[name] = true
					bl.Value = `""` // the const declaration itself is not a use
				}
			}
			return true
		})
		ast.Inspect(f, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.BasicLit:
				if x.Kind == token.STRING {
					if s, err := strconv.Unquote(x.Value); err == nil && RuleIDPattern.MatchString(s) {
						add(s, path)
					}
				}
			case *ast.Ident:
				if id, ok := consts[x.Name]; ok && !ownIdent[x] {
					add(id, path)
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, name := range Names() {
		if name == "generic" {
			continue
		}
		p, err := Get(name)
		if err != nil {
			return nil, err
		}
		for _, id := range p.Data().RuleRefs() {
			add(id, "data/"+name+"/profile.yaml")
		}
	}
	return used, nil
}

// checkUsage compares the ledgers with the used-id set and returns every problem.
func checkUsage(ledgers map[string]Ledger, used map[string][]string) []string {
	var probs []string
	inLedger := map[string]bool{}
	for _, l := range ledgers {
		for _, r := range l.Rules {
			inLedger[r.ID] = true
		}
	}
	ids := make([]string, 0, len(used))
	for id := range used {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		if !inLedger[id] {
			p := strings.SplitN(id, ".", 2)[0]
			probs = append(probs, "rule "+id+" used in "+used[id][0]+" is not in data/"+p+"/ledger.yaml")
		}
	}
	var names []string
	for n := range ledgers {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		for _, r := range ledgers[n].Rules {
			if len(used[r.ID]) == 0 {
				probs = append(probs, "orphan ledger rule "+r.ID+": no code or profile.yaml references it")
			}
		}
	}
	return probs
}

func TestCheckUsageSynthetic(t *testing.T) {
	ledgers := map[string]Ledger{"nicat": {Profile: "nicat", Rules: []Rule{goodRule("nicat.used.rule"), goodRule("nicat.orphan.rule")}}}
	used := map[string][]string{"nicat.used.rule": {"a.go"}, "nicat.unknown.rule": {"b.go"}}
	probs := checkUsage(ledgers, used)
	require.Len(t, probs, 2)
	assert.Contains(t, probs[0], "rule nicat.unknown.rule used in b.go is not in data/nicat/ledger.yaml")
	assert.Contains(t, probs[1], "orphan ledger rule nicat.orphan.rule")
	assert.Empty(t, checkUsage(ledgers, map[string][]string{"nicat.used.rule": {"a"}, "nicat.orphan.rule": {"b"}}))
}

// TestRuleUsageGate is the PROF-02 gate (D-04): every rule id used by code or profile.yaml exists in a ledger and
// every ledger rule is used.
func TestRuleUsageGate(t *testing.T) {
	used, err := ruleUsage("..")
	require.NoError(t, err)
	ledgers := map[string]Ledger{}
	for _, name := range Names() {
		if name == "generic" {
			continue
		}
		l, err := LedgerFor(name)
		require.NoError(t, err)
		ledgers[name] = l
	}
	for _, p := range checkUsage(ledgers, used) {
		t.Error(p)
	}
}

func TestRuleUsageDetectsConstants(t *testing.T) {
	dir := t.TempDir()
	src := "package x\nconst ruleA = \"nicat.const.use\"\nconst ruleB = \"nicat.const.unused\"\nvar _ = ruleA\nvar _ = \"nicat.literal.use\"\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "x.go"), []byte(src), 0o600))
	used, err := ruleUsage(dir)
	require.NoError(t, err)
	assert.Contains(t, used, "nicat.const.use")
	assert.Contains(t, used, "nicat.literal.use")
	assert.NotContains(t, used, "nicat.const.unused")
}

func TestRenderTable(t *testing.T) {
	r := goodRule("nicat.a.b")
	r.Description = "a|b"
	r.Source.Section = "sec"
	out := RenderTable(Ledger{Profile: "nicat", Rules: []Rule{r}})
	assert.True(t, strings.HasPrefix(out, "| Rule | Confidence | Description | Source | Retrieved |"))
	assert.Contains(t, out, `a\|b`)
	assert.True(t, strings.HasSuffix(out, "\n"))
}

func TestSpliceDoc(t *testing.T) {
	got, err := SpliceDoc("head\n"+DocBegin+"\nold\n"+DocEnd+"\ntail\n", "T\n")
	require.NoError(t, err)
	assert.Equal(t, "head\n"+DocBegin+"\nT\n"+DocEnd+"\ntail\n", got)
	_, err = SpliceDoc("no markers", "T\n")
	require.Error(t, err)
	_, err = SpliceDoc(DocBegin+"\nonly begin", "T\n")
	require.Error(t, err)
}

func TestLedgerDocsInSync(t *testing.T) {
	for _, name := range Names() {
		if name == "generic" {
			continue
		}
		l, err := LedgerFor(name)
		require.NoError(t, err)
		b, err := os.ReadFile(filepath.Join("..", "..", "..", "docs", "profiles", name+".md"))
		require.NoError(t, err)
		got, err := SpliceDoc(string(b), RenderTable(l))
		require.NoError(t, err)
		assert.Equal(t, string(b), got, "docs/profiles/%s.md is stale; run go generate ./internal/eppsim/profile", name)
	}
}
