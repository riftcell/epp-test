//go:build unit

package fixture

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestHowToExamplesParse keeps every complete YAML example in docs/how-to-fixtures.md valid.
func TestHowToExamplesParse(t *testing.T) {
	data, err := os.ReadFile("../../../docs/how-to-fixtures.md")
	require.NoError(t, err)

	var blocks []string
	var cur []string
	in := false
	for _, line := range strings.Split(string(data), "\n") {
		switch {
		case !in && strings.TrimSpace(line) == "```yaml":
			in, cur = true, nil
		case in && strings.TrimSpace(line) == "```":
			in = false
			blocks = append(blocks, strings.Join(cur, "\n"))
		case in:
			cur = append(cur, line)
		}
	}

	complete := 0
	for i, b := range blocks {
		if firstCodeLine(b) != "version: 1" {
			continue
		}
		complete++
		_, _, err := Parse(fmt.Sprintf("how-to block %d", i), []byte(b))
		assert.NoError(t, err, "block %d", i)
	}
	assert.GreaterOrEqual(t, complete, 3, "expected at least 3 complete YAML examples")
}

func firstCodeLine(block string) string {
	for _, l := range strings.Split(block, "\n") {
		s := strings.TrimSpace(l)
		if s == "" || strings.HasPrefix(s, "#") {
			continue
		}
		return s
	}
	return ""
}
