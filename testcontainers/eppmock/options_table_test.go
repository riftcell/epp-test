//go:build unit

package eppmock

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

const releaseNotesPath = "../../docs/release-notes/v1.5.0.md"

// tableOptionNames returns every backticked name in the eppmock option column (index 3 of the
// "Options (all off by default)" table of the release notes).
func tableOptionNames(t *testing.T) map[string]bool {
	t.Helper()
	raw, err := os.ReadFile(releaseNotesPath)
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	in := false
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(line, "## ") {
			in = strings.HasPrefix(line, "## Options (all off by default)")
			continue
		}
		if !in || !strings.HasPrefix(line, "|") {
			continue
		}
		c := strings.Split(strings.Trim(line, "| "), "|")
		if len(c) != 6 {
			continue
		}
		for _, part := range strings.Split(c[3], ",") {
			part = strings.TrimSpace(part)
			if !strings.HasPrefix(part, "`") {
				continue
			}
			// "`WithValidation`, ... (Go client); scenario key" - keep only the backticked identifier.
			if end := strings.Index(part[1:], "`"); end > 0 {
				names[part[1:1+end]] = true
			}
		}
	}
	if len(names) == 0 {
		t.Fatal("no eppmock option names parsed from the options table")
	}
	return names
}

// currentAPI lists exported functions and methods of the non-test files in this package.
func currentAPI(t *testing.T) map[string]bool {
	t.Helper()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	api := map[string]bool{}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		af, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range af.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok || !fd.Name.IsExported() {
				continue
			}
			n := fd.Name.Name
			if fd.Recv != nil && len(fd.Recv.List) == 1 {
				ty := fd.Recv.List[0].Type
				if s, ok := ty.(*ast.StarExpr); ok {
					ty = s.X
				}
				id, ok := ty.(*ast.Ident)
				if !ok || !id.IsExported() {
					continue
				}
				n = id.Name + "." + n
			}
			api[n] = true
		}
	}
	return api
}

func readAPIBaseline(t *testing.T) map[string]bool {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "v1.4.0-api.txt"))
	if err != nil {
		t.Fatal(err)
	}
	m := map[string]bool{}
	for _, l := range strings.Split(string(raw), "\n") {
		l = strings.TrimSpace(l)
		if l != "" && !strings.HasPrefix(l, "#") {
			m[l] = true
		}
	}
	if len(m) == 0 {
		t.Fatal("empty v1.4.0 api baseline")
	}
	return m
}

// notGated lists exported names added after v1.4.0 that need no minVersion key. Keep it minimal.
var notGated = map[string]string{
	"EPPContainer.CAPool":        "inherits the CA gate: it only wraps the PEM that CA() already gated",
	"RRIContainer.AdminURL":      rriStateful,
	"RRIContainer.Reset":         rriStateful,
	"RRIContainer.ResetWithSeed": rriStateful,
	"RRIContainer.AdvanceBy":     rriStateful,
	"RRIContainer.RegistryState": rriStateful,
	"RRIContainer.SetPolicy":     rriStateful,
}

const rriStateful = "needs the stateful RRI admin listener, which only starts on WithRRIStateful (gated at 1.5.0)"

// gateAlias maps a new method to the differently named minVersion key that gates it.
var gateAlias = map[string]string{
	"EPPContainer.LookupDomain":  "StateLookup",
	"EPPContainer.LookupContact": "StateLookup",
	"EPPContainer.LookupHost":    "StateLookup",
	"RRIContainer.Metrics":       "RRIMetrics",
	"RRIContainer.AuthInfo2":     "RRIAuthInfo2",
}

func gateKey(full string) (string, bool) {
	if a, ok := gateAlias[full]; ok {
		_, ok := minVersion[a]
		return a, ok
	}
	bare := full
	if i := strings.Index(full, "."); i >= 0 {
		bare = full[i+1:]
	}
	_, ok := minVersion[bare]
	return bare, ok
}

// notEppmock lists table names that live in other packages (Go client), so they are not
// minVersion keys.
var notEppmock = map[string]string{
	"WithValidation":      "Go client option (client-side schema validation), not an eppmock option",
	"WithOnSchemaWarning": "Go client option (client-side schema validation), not an eppmock option",
}

// minAtLeast reports whether version v is >= 1.5.0.
func minAtLeast15(v string) bool {
	return !strings.HasPrefix(v, "0.") && v != "1.3.0" && v != "1.4.0" && v != "1.2.0" && v != "1.1.0" && v != "1.0.0"
}

// pollClassDocNames are the PollEvent constants gated by the internal WithPollEventClasses key.
// Referencing the constants makes a rename fail to compile.
var pollClassDocNames = map[string]PollEvent{
	"PollRegistryLock":   PollRegistryLock,
	"PollRegistryUnlock": PollRegistryUnlock,
	"PollSuspend":        PollSuspend,
	"PollReinstate":      PollReinstate,
	"PollContactCleanup": PollContactCleanup,
}

// docNameGate maps a user-facing table name to the internal minVersion key that gates it, for
// keys that are not themselves callable (gate-only keys). EPPContainer methods appear bare,
// RRIContainer methods qualified, matching how the release notes name them.
func docNameGate() map[string]string {
	m := map[string]string{}
	for full, key := range gateAlias {
		m[strings.TrimPrefix(full, "EPPContainer.")] = key
	}
	for name := range pollClassDocNames {
		m[name] = "WithPollEventClasses"
	}
	return m
}

// exportedNames lists every exported func, const and var of the non-test files, plus methods
// both bare and qualified by receiver type, so table names can be checked against the real API.
func exportedNames(t *testing.T) map[string]bool {
	t.Helper()
	names := map[string]bool{}
	for full := range currentAPI(t) {
		names[full] = true
		if i := strings.Index(full, "."); i >= 0 {
			names[full[i+1:]] = true
		}
	}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		af, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range af.Decls {
			gd, ok := d.(*ast.GenDecl)
			if !ok || (gd.Tok != token.CONST && gd.Tok != token.VAR) {
				continue
			}
			for _, sp := range gd.Specs {
				for _, id := range sp.(*ast.ValueSpec).Names {
					if id.IsExported() {
						names[id.Name] = true
					}
				}
			}
		}
	}
	return names
}

// tableGateKey resolves a table name to the minVersion key that gates it.
func tableGateKey(name string, aliases map[string]string) (string, bool) {
	if k, ok := aliases[name]; ok {
		return k, true
	}
	_, ok := minVersion[name]
	return name, ok
}

func TestOptionsTableCoversMinVersion(t *testing.T) {
	table := tableOptionNames(t)
	aliases := docNameGate()
	covered := map[string]bool{}
	for name := range table {
		if k, ok := tableGateKey(name, aliases); ok {
			covered[k] = true
		}
	}
	var missing []string
	for k, v := range minVersion {
		if v == "1.5.0" && !covered[k] {
			missing = append(missing, k)
		}
	}
	sort.Strings(missing)
	for _, k := range missing {
		t.Errorf("minVersion key %s (1.5.0) has no row in the release-notes options table (eppmock option column), under its own name or a docNameGate name", k)
	}
}

func TestOptionsTableNamesAreGated(t *testing.T) {
	table := tableOptionNames(t)
	api := exportedNames(t)
	aliases := docNameGate()
	for name := range table {
		if _, skip := notEppmock[name]; skip {
			continue
		}
		if !api[name] {
			t.Errorf("options table names %q, which is not an exported eppmock name (an internal gate key or a typo); name the option, method or constant users call", name)
			continue
		}
		key, ok := tableGateKey(name, aliases)
		v := minVersion[key]
		if !ok {
			// Allow names that inherit a gate, but they must be explicitly listed.
			if _, ok := notGated["EPPContainer."+name]; ok {
				continue
			}
			t.Errorf("options table names %q which is not a minVersion key (typo or missing gate)", name)
			continue
		}
		if !minAtLeast15(v) {
			t.Errorf("options table names %q but its gate %s is at %s, not >= 1.5.0", name, key, v)
		}
	}
}

func TestOptionsNewAPIHasGate(t *testing.T) {
	base := readAPIBaseline(t)
	api := currentAPI(t)
	for name := range api {
		if base[name] {
			continue
		}
		if _, ok := gateKey(name); ok {
			continue
		}
		if _, ok := notGated[name]; ok {
			continue
		}
		t.Errorf("exported %s was added after v1.4.0 but has no minVersion key (or gateAlias) and is not in notGated", name)
	}
	for name := range notGated {
		if !api[name] {
			t.Errorf("notGated entry %s no longer exists in the package", name)
		}
		if base[name] {
			t.Errorf("notGated entry %s exists in v1.4.0; remove it", name)
		}
	}
}
