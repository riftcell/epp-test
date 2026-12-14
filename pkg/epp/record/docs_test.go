//go:build unit

package record

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestSecurityDocRecordReplay keeps the SECURITY.md Recording and Replay statements in place.
func TestSecurityDocRecordReplay(t *testing.T) {
	data, err := os.ReadFile("../../../SECURITY.md")
	require.NoError(t, err)
	doc := string(data)
	for _, phrase := range []string{
		"## Recording and Replay",
		"only against OT&E or sandbox environments",
		"sensitive even after redaction",
		"--redact=none",
		"mock-epp-server recording lint",
		"login frames are never stored",
		"0600",
	} {
		assert.Contains(t, doc, phrase)
	}
	assert.Less(t, strings.Index(doc, "## Recording and Replay"), strings.Index(doc, "## Dependency Vulnerabilities"))
}

// TestSecurityDocProxy keeps the recording proxy trust model in SECURITY.md.
func TestSecurityDocProxy(t *testing.T) {
	data, err := os.ReadFile("../../../SECURITY.md")
	require.NoError(t, err)
	doc := string(data)
	for _, phrase := range []string{
		"### Recording proxy trust model",
		"binds to loopback",
		"fixed upstream",
		"never uses InsecureSkipVerify",
		"passed through",
		"--upstream-cert",
		"not an open relay",
	} {
		assert.Contains(t, doc, phrase)
	}
}

// TestHowToRecordReplayExamples parses and lints every complete recording example in the how-to.
func TestHowToRecordReplayExamples(t *testing.T) {
	data, err := os.ReadFile("../../../docs/how-to-record-replay.md")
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
		rec, err := Parse(fmt.Sprintf("how-to block %d", i), []byte(b))
		if !assert.NoError(t, err, "block %d", i) {
			continue
		}
		assert.Empty(t, Lint(rec), "block %d lint findings", i)
	}
	assert.GreaterOrEqual(t, complete, 1, "expected at least 1 complete recording example")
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
