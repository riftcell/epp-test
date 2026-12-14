//go:build unit

package eppsim

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var codeAttrRe = regexp.MustCompile(`code="\d{4}"`)

var legacyBuilders = map[string]bool{"buildResp": true, "resp1000": true, "resp1500": true, "resp2000": true}

// findCodeLiterals reports result-code integer literals, code="NNNN" strings and calls to the
// frozen v1.2.2 response builders (D-19).
func findCodeLiterals(fset *token.FileSet, f *ast.File) []string {
	var out []string
	report := func(p token.Pos, what string) {
		out = append(out, fset.Position(p).String()+": "+what)
	}
	ast.Inspect(f, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.BasicLit:
			switch x.Kind { //nolint:exhaustive // only INT and STRING literals matter
			case token.INT:
				if v, err := strconv.ParseInt(x.Value, 0, 64); err == nil && v >= 1000 && v <= 2599 {
					report(x.Pos(), "result-code integer literal "+x.Value)
				}
			case token.STRING:
				if codeAttrRe.MatchString(x.Value) {
					report(x.Pos(), "code attribute string literal "+x.Value)
				}
			}
		case *ast.CallExpr:
			name := ""
			switch fn := x.Fun.(type) {
			case *ast.Ident:
				name = fn.Name
			case *ast.SelectorExpr:
				name = fn.Sel.Name
			}
			if legacyBuilders[name] {
				report(x.Pos(), "call to legacy response builder "+name)
			}
		}
		return true
	})
	return out
}

func TestNoResultCodeLiteralsOutsideTable(t *testing.T) {
	exempt := map[string]string{
		"respond.go": "v1.2.2 builders frozen by golden transcripts (D-09)",
		"conn.go":    "v1.2.2 stateless dispatch frozen by golden transcripts (D-09)",
	}
	scanned := map[string]bool{}
	for _, dir := range []string{".", "store", "simtime", "profile"} {
		entries, err := os.ReadDir(dir)
		require.NoError(t, err)
		for _, e := range entries {
			name := e.Name()
			if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
				continue
			}
			if _, ok := exempt[name]; ok && dir == "." {
				continue
			}
			path := filepath.Join(dir, name)
			fset := token.NewFileSet()
			f, err := parser.ParseFile(fset, path, nil, 0)
			require.NoError(t, err, path)
			scanned[path] = true
			for _, msg := range findCodeLiterals(fset, f) {
				t.Errorf("%s", msg)
			}
		}
	}

	for _, must := range []string{"serve_stateful.go", "session.go", "auth.go", "mode.go", "store/registry.go", "simtime/clock.go", "profile/profile.go"} {
		assert.True(t, scanned[must], "scan did not cover %s", must)
	}
	for name := range exempt {
		_, err := os.Stat(name)
		assert.NoError(t, err, "exempt file %s must exist", name)
	}

	t.Run("detector_flags_seeded_literal", func(t *testing.T) {
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, "seed.go", `package x; var _ = 2002`, 0)
		require.NoError(t, err)
		assert.Len(t, findCodeLiterals(fset, f), 1)
		f, err = parser.ParseFile(fset, "seed2.go", "package x; var _ = `<result code=\"1000\">`; func g() { resp1000(\"\") }", 0)
		require.NoError(t, err)
		assert.Len(t, findCodeLiterals(fset, f), 2)
	})
}
