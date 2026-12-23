//go:build unit

package eppsim

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var nicatHandleRe = regexp.MustCompile(`<contact:id>([A-Z0-9]{6}-NICAT)</contact:id>`)

// contactBodyPW is a contact:create body whose pw element is replaced by pwXML ("" omits authInfo).
func contactBodyPW(id, pwXML string) string {
	b := validContactBody(id)
	i := strings.Index(b, "<contact:authInfo>")
	b = b[:i]
	if pwXML != "" {
		b += `<contact:authInfo>` + pwXML + `</contact:authInfo>`
	}
	return b
}

func autoCreate(id, clTRID string) string {
	return objCmd("contact", "create", validContactBody(id), clTRID)
}

func TestNicatAutoHandle(t *testing.T) {
	c := nicatConn(t, nicatCfg(t))
	got := roundTrip(t, c, autoCreate("auto", "A-1"))
	assert.Contains(t, got, `code="1000"`)
	m := nicatHandleRe.FindStringSubmatch(got)
	require.NotNil(t, m, got)
	assert.Contains(t, roundTrip(t, c, contactInfo(m[1], "", "I-1")), `code="1000"`)

	got = roundTrip(t, c, autoCreate("AuTo", "A-2"))
	assert.Contains(t, got, `code="1000"`)
	require.NotNil(t, nicatHandleRe.FindStringSubmatch(got), got)

	// Elsewhere the literal id is just an id.
	got = roundTrip(t, c, objCmd("domain", "create", "<domain:name>x.at</domain:name><domain:registrant>auto</domain:registrant>", "D-1"))
	assert.Contains(t, got, `code="2303"`)
}

func TestNicatAutoHandleReproducible(t *testing.T) {
	var ids [2]string
	for i := range ids {
		c := nicatConn(t, nicatCfg(t))
		m := nicatHandleRe.FindStringSubmatch(roundTrip(t, c, autoCreate("auto", "A-1")))
		require.NotNil(t, m)
		ids[i] = m[1]
	}
	assert.Equal(t, ids[0], ids[1])
}

func TestNicatEmptyAuthInfo(t *testing.T) {
	cfg := nicatCfg(t)
	cfg.ContactTransfer = true
	addr := statefulAddr(t, cfg)
	a := connAs(t, addr, "reg-a")
	b := connAs(t, addr, "reg-b")
	for i, pw := range []string{`<contact:pw/>`, `<contact:pw>  </contact:pw>`, ``} {
		id := []string{"empty-1", "empty-2", "empty-3"}[i]
		assert.Contains(t, roundTrip(t, a, objCmd("contact", "create", contactBodyPW(id, pw), "E-"+id)), `code="1000"`, pw)
		info := roundTrip(t, a, contactInfo(id, "", "I-"+id))
		assert.Contains(t, info, `code="1000"`)
		assert.NotContains(t, info, `contact:authInfo`)
		got := roundTrip(t, b, objCmd("contact", "transfer", `<contact:id>`+id+`</contact:id><contact:authInfo><contact:pw>x</contact:pw></contact:authInfo>`, "T-"+id))
		assert.Contains(t, got, `code="2202"`)
	}
	assert.Contains(t, roundTrip(t, a, validContact("full-1", "F-1")), `code="1000"`)
	got := roundTrip(t, a, contactUpdate("full-1", `<contact:chg><contact:authInfo><contact:pw> </contact:pw></contact:authInfo></contact:chg>`, "U-1"))
	assert.Contains(t, got, `code="1000"`)
	assert.NotContains(t, roundTrip(t, a, contactInfo("full-1", "", "I-f")), `contact:authInfo`)
}

func TestGenericAutoAndEmptyPW(t *testing.T) {
	c := connAs(t, statefulAddr(t, fixedCfg(t)), "reg-a")
	got := roundTrip(t, c, autoCreate("auto", "A-1"))
	assert.Contains(t, got, `code="1000"`)
	assert.Contains(t, roundTrip(t, c, contactInfo("auto", "", "I-1")), `<contact:id>auto</contact:id>`)
	got = roundTrip(t, c, objCmd("contact", "create", contactBodyPW("empty-1", `<contact:pw/>`), "E-1"))
	assert.Contains(t, got, `code="2003"`)
}

func TestNoAutoContactIDInFixtures(t *testing.T) {
	re := regexp.MustCompile(`(?i)contact:id>\s*auto\s*<|\bid:\s*auto\b`)
	for _, root := range []string{"../../scenarios", "testdata", "../../examples"} {
		walkErr := filepath.Walk(root, func(path string, fi os.FileInfo, err error) error {
			if err != nil {
				return err
			}
			if fi.IsDir() || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			b, rerr := os.ReadFile(path)
			if rerr == nil {
				assert.False(t, re.Match(b), "%s uses auto as a contact id", path)
			}
			return nil
		})
		if walkErr != nil && !errors.Is(walkErr, os.ErrNotExist) {
			t.Errorf("walk %s: %v", root, walkErr)
		}
	}
}
