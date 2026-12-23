//go:build unit

package eppsim

import (
	"flag"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// updateBuildersIndex writes the builder index once. The index is committed and
// afterwards only grows: a new response builder needs a new line in the same commit.
var updateBuildersIndex = flag.Bool("update-xml-compat", false, "regenerate the v1.4.0 mock builder index (one-time use)")

const buildersIndexPath = "testdata/compat/v1.4.0-builders.txt"

// goldenNameRe is the only validation applied to the transcript names in the
// index. The referenced files are deliberately not read here: the forward
// transcripts are produced separately and their existence is verified by the
// compat make target, which runs the transcript tests themselves.
var goldenNameRe = regexp.MustCompile(`^(v1\.3\.0-stateful-[a-z]+\.golden|v1\.4\.0-forward-[A-Za-z0-9._-]+\.golden|golden/[A-Za-z0-9._-]+\.golden)$`)

// builderSourceGlobs are the files that build response XML as Go strings.
var builderSourceGlobs = []string{"respond.go", "serve_*.go", "msgq.go", "objxml.go"}

// builderFuncs returns every top-level func or method in the builder sources
// that returns exactly one string or []byte, keyed "file:name" (methods are
// "file:Recv.name").
func builderFuncs(t *testing.T) []string {
	t.Helper()
	var files []string
	for _, g := range builderSourceGlobs {
		m, err := filepath.Glob(g)
		require.NoError(t, err)
		for _, f := range m {
			if !strings.HasSuffix(f, "_test.go") {
				files = append(files, f)
			}
		}
	}
	sort.Strings(files)
	require.NotEmpty(t, files)

	var out []string
	fset := token.NewFileSet()
	for _, f := range files {
		af, err := parser.ParseFile(fset, f, nil, 0)
		require.NoError(t, err)
		for _, d := range af.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok || fd.Type.Results == nil || len(fd.Type.Results.List) != 1 || len(fd.Type.Results.List[0].Names) > 1 {
				continue
			}
			if !returnsStringOrBytes(fd.Type.Results.List[0].Type) {
				continue
			}
			name := fd.Name.Name
			if fd.Recv != nil && len(fd.Recv.List) == 1 {
				name = receiverName(fd.Recv.List[0].Type) + "." + name
			}
			out = append(out, f+":"+name)
		}
	}
	sort.Strings(out)
	return out
}

func returnsStringOrBytes(e ast.Expr) bool {
	switch v := e.(type) {
	case *ast.Ident:
		return v.Name == "string"
	case *ast.ArrayType:
		id, ok := v.Elt.(*ast.Ident)
		return ok && v.Len == nil && id.Name == "byte"
	}
	return false
}

func receiverName(e ast.Expr) string {
	switch v := e.(type) {
	case *ast.StarExpr:
		return receiverName(v.X)
	case *ast.Ident:
		return v.Name
	}
	return "?"
}

// builderGolden names the transcript family that exercises a builder.
// It only chooses the recorded name; see goldenNameRe.
func builderGolden(key string) string {
	file, name, _ := strings.Cut(key, ":")
	switch {
	case name == "greeting" || name == "greetingAt":
		return "golden/greeting.golden"
	case strings.Contains(name, "domainMismatch"):
		return "golden/mismatch_domain_create.golden"
	case strings.Contains(name, "contactMismatch"):
		return "golden/mismatch_contact_create.golden"
	case strings.Contains(name, "Trn") || strings.Contains(name, "Pan"):
		return "v1.4.0-forward-transfer-window-generic.golden"
	}
	switch file {
	case "respond.go", "objxml.go":
		return "golden/domain_check_multi.golden"
	case "serve_host.go":
		return "v1.4.0-forward-hostattr-generic.golden"
	case "msgq.go":
		return "golden/poll.golden"
	}
	return "v1.3.0-stateful-generic.golden"
}

func readBuildersIndex(t *testing.T) map[string]string {
	t.Helper()
	raw, err := os.ReadFile(buildersIndexPath)
	require.NoError(t, err)
	idx := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		parts := strings.Split(line, "\t")
		require.Len(t, parts, 2, "malformed builders index line %q", line)
		idx[parts[0]] = parts[1]
	}
	return idx
}

// builderIndexProblems lists builders with no entry, entries with a bad
// transcript name, and entries for builders that no longer exist.
func builderIndexProblems(funcs []string, idx map[string]string) []string {
	var problems []string
	have := map[string]bool{}
	for _, f := range funcs {
		have[f] = true
		g, ok := idx[f]
		if !ok {
			problems = append(problems, "builder "+f+" has no entry in the builders index")
			continue
		}
		if !goldenNameRe.MatchString(g) {
			problems = append(problems, "builder "+f+" names an invalid transcript "+g)
		}
	}
	for k := range idx {
		if !have[k] {
			problems = append(problems, "index entry "+k+" matches no builder")
		}
	}
	sort.Strings(problems)
	return problems
}

func TestBuildersV14_Generate(t *testing.T) {
	if !*updateBuildersIndex {
		t.Skip("generator disabled; pass -update-xml-compat to create the v1.4.0 builders index")
	}
	var lines []string
	for _, f := range builderFuncs(t) {
		lines = append(lines, f+"\t"+builderGolden(f))
	}
	require.NoError(t, os.MkdirAll(filepath.Dir(buildersIndexPath), 0o755))
	require.NoError(t, os.WriteFile(buildersIndexPath, []byte(strings.Join(lines, "\n")+"\n"), 0o644))
}

// TestBuildersV14_Drift fails when a response builder in the simulator has no
// index entry. The builders are plain string concatenation and do not depend on
// the XML library; the index proves each one is covered by a transcript.
func TestBuildersV14_Drift(t *testing.T) {
	funcs := builderFuncs(t)
	require.GreaterOrEqual(t, len(funcs), 20)
	idx := readBuildersIndex(t)

	assert.Empty(t, builderIndexProblems(funcs, idx), "mock response builders and the index drifted")

	t.Run("missing-entry-is-detected", func(t *testing.T) {
		trimmed := map[string]string{}
		for k, v := range idx {
			trimmed[k] = v
		}
		delete(trimmed, funcs[0])
		assert.NotEmpty(t, builderIndexProblems(funcs, trimmed))
	})
	t.Run("bad-transcript-name-is-detected", func(t *testing.T) {
		bad := map[string]string{}
		for k, v := range idx {
			bad[k] = v
		}
		bad[funcs[0]] = "../escape.golden"
		assert.NotEmpty(t, builderIndexProblems(funcs, bad))
	})
	t.Run("stale-entry-is-detected", func(t *testing.T) {
		stale := map[string]string{"respond.go:removedBuilder": "golden/greeting.golden"}
		for k, v := range idx {
			stale[k] = v
		}
		assert.NotEmpty(t, builderIndexProblems(funcs, stale))
	})
}
