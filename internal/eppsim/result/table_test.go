//go:build unit

package result

import (
	"flag"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var update = flag.Bool("update", false, "rewrite docs/result-codes.md from MarkdownTable()")

func TestTableComplete(t *testing.T) {
	for _, c := range []Code{1000, 1001, 1300, 1301, 1500, 2000, 2001, 2002, 2003, 2004, 2005, 2100, 2101, 2102, 2103, 2104, 2106, 2200, 2201, 2202, 2300, 2301, 2302, 2303, 2304, 2305, 2306, 2307, 2400} {
		_, ok := Lookup(c)
		assert.True(t, ok, "code %d", c)
	}
	assert.Len(t, Table(), 29)
}

func TestTableTexts(t *testing.T) {
	want := map[Code]string{
		1000: "Command completed successfully",
		1001: "Command completed successfully; action pending",
		1300: "Command completed successfully; no messages",
		1301: "Command completed successfully; ack to dequeue",
		1500: "Command completed successfully; ending session",
		2000: "Unknown command",
		2001: "Command syntax error",
		2002: "Command use error",
		2003: "Required parameter missing",
		2004: "Parameter value range error",
		2005: "Parameter value syntax error",
		2100: "Unimplemented protocol version",
		2101: "Unimplemented command",
		2102: "Unimplemented option",
		2103: "Unimplemented extension",
		2104: "Billing failure",
		2106: "Object is not eligible for transfer",
		2200: "Authentication error",
		2201: "Authorization error",
		2202: "Invalid authorization information",
		2300: "Object pending transfer",
		2301: "Object not pending transfer",
		2302: "Object exists",
		2303: "Object does not exist",
		2304: "Object status prohibits operation",
		2305: "Object association prohibits operation",
		2306: "Parameter value policy error",
		2307: "Unimplemented object service",
		2400: "Command failed",
	}
	require.Len(t, want, 29)
	for c, m := range want {
		e, ok := Lookup(c)
		require.True(t, ok)
		assert.Equal(t, m, e.Msg, "code %d", c)
	}
}

func TestTableOrderedUnique(t *testing.T) {
	prev := Code(0)
	for _, e := range Table() {
		assert.Greater(t, e.Code, prev)
		prev = e.Code
		assert.True(t, strings.HasPrefix(e.RFC, "RFC 5730 §3"), "code %d", e.Code)
	}
}

func TestLookupUnknown(t *testing.T) {
	for _, c := range []Code{2105, 9999} {
		_, ok := Lookup(c)
		assert.False(t, ok)
	}
}

func TestTableIsCopy(t *testing.T) {
	tb := Table()
	tb[0].Msg = "mutated"
	e, _ := Lookup(CodeSuccess)
	assert.Equal(t, "Command completed successfully", e.Msg)
	assert.Equal(t, "Command completed successfully", Table()[0].Msg)
}

const docsPath = "../../../docs/result-codes.md"

func TestDocsTableInSync(t *testing.T) {
	raw, err := os.ReadFile(docsPath)
	require.NoError(t, err)
	lines := strings.SplitAfter(string(raw), "\n")
	begin, end := -1, -1
	for i, l := range lines {
		switch {
		case strings.HasPrefix(l, "<!-- BEGIN result-codes"):
			begin = i
		case strings.TrimSpace(l) == "<!-- END result-codes -->":
			end = i
		}
	}
	require.True(t, begin >= 0 && end > begin, "BEGIN/END markers missing in docs/result-codes.md")
	got := strings.Join(lines[begin+1:end], "")
	if *update {
		out := strings.Join(lines[:begin+1], "") + MarkdownTable() + strings.Join(lines[end:], "")
		require.NoError(t, os.WriteFile(docsPath, []byte(out), 0o644)) //nolint:gosec // docs file
		return
	}
	require.Equal(t, MarkdownTable(), got, "docs/result-codes.md is out of date; run: go test -tags unit ./internal/eppsim/result -run TestDocsTableInSync -update")
}
