//go:build unit

package eppsim

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var logCallRe = regexp.MustCompile(`\blog\.(Print|Printf|Println|Fatal|Fatalf|Panic|Panicf)\(`)

func TestLogGuardNoGlobalLogCalls(t *testing.T) {
	var bad []string
	err := filepath.WalkDir(".", func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path != "." && (d.Name() == "proxy" || d.Name() == "replay") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for i, line := range strings.Split(string(src), "\n") {
			if logCallRe.MatchString(line) && !strings.HasPrefix(strings.TrimSpace(line), "//") {
				bad = append(bad, fmt.Sprintf("%s:%d", path, i+1))
			}
		}
		return nil
	})
	require.NoError(t, err)
	assert.Empty(t, bad, "use the per-server logf, not the global log package")
}
