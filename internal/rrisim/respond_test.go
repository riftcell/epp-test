//go:build unit

package rrisim

import (
	"strconv"
	"strings"
	"testing"

	"github.com/DENICeG/go-rriclient/pkg/rri"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRenderFailure(t *testing.T) {
	r := Failure(CodeDomainExists)
	r.CTID = "abc"
	assert.Equal(t, "RESULT: failed\nSTID: 7\nCTID: abc\nERROR: 63310062004 Domain already exists\n", string(r.Render("7")))
}

func TestRenderSuccessBlocks(t *testing.T) {
	r := Response{Result: "success",
		Fields: []KV{{"Domain", "example.de"}, {"Status", "connect"}},
		Blocks: []Block{{"Holder", []KV{{"Handle", "DENIC-1000042-P1"}}}}}
	assert.Equal(t, "RESULT: success\nSTID: 8\n\nDomain: example.de\nStatus: connect\n\n[Holder]\nHandle: DENIC-1000042-P1\n", string(r.Render("8")))
}

func TestSanitize(t *testing.T) {
	out := Sanitize("a\r\nERROR: 1 x\x00\t\x7f")
	assert.NotContains(t, out, "\r")
	assert.NotContains(t, out, "\n")
	assert.NotContains(t, out, "\x00")
	r := Failure(CodeBadKV, "x\nERROR: 1 injected")
	r.CTID = "c\nRESULT: success"
	for _, l := range strings.Split(strings.TrimSuffix(string(r.Render("1")), "\n"), "\n") {
		assert.Contains(t, l, ": ")
	}
	assert.Equal(t, 1, strings.Count("\n"+string(r.Render("1")), "\nRESULT:"))
}

func TestCodesRoundTrip(t *testing.T) {
	seen := map[string]bool{}
	for _, c := range Codes {
		assert.False(t, seen[c.ID], c.ID)
		seen[c.ID] = true
		assert.Regexp(t, `^[0-9]{11}$`, c.ID)
		assert.NotEmpty(t, c.Source)
		assert.Contains(t, []string{"HIGH", "MEDIUM", "LOW", "MEDIUM-LOW"}, c.Confidence)
		assert.Contains(t, []string{"ERROR", "WARNING", "INFO"}, c.Key)
		if strings.HasPrefix(c.ID, "99") {
			assert.Equal(t, "mock assumption", c.Source)
		}
		resp, err := rri.ParseResponseKV(string(Failure(c).Render("1")))
		require.NoError(t, err, c.ID)
		var msgs []rri.BusinessMessage
		switch c.Key {
		case "ERROR":
			msgs = resp.ErrorMessages()
		case "WARNING":
			msgs = resp.WarningMessages()
		default:
			msgs = resp.InfoMessages()
		}
		require.Len(t, msgs, 1, c.ID)
		want, _ := strconv.ParseInt(c.ID, 10, 64)
		assert.Equal(t, want, msgs[0].ID())
		assert.Equal(t, "1", resp.STID())
	}
	assert.GreaterOrEqual(t, len(Codes), 40)
}

func TestLedgerMarkdown(t *testing.T) {
	md := LedgerMarkdown()
	assert.Contains(t, md, "| ID | Key | Text | Source | Confidence |\n")
	assert.Equal(t, len(Codes)+2, strings.Count(md, "\n"))
}
