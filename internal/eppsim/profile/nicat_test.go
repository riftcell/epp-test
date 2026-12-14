//go:build unit

package profile

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/eppsim/result"
	"github.com/riftcell/epp-test/internal/eppsim/store"
)

var nicatNow = time.Date(2026, 1, 15, 10, 0, 0, 0, time.UTC)

func nicatProfile(t *testing.T) (*Profile, Env) {
	t.Helper()
	p, err := Get("nicat")
	require.NoError(t, err)
	return p, Env{Now: nicatNow, ClID: "reg-a"}
}

func vframe(local, inner string) []byte {
	return []byte(`<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><command><create/><extension><verification:` + local +
		` xmlns:verification="http://www.nic.at/xsd/at-ext-verification-1.0">` + inner + `</verification:` + local + `></extension></command></epp>`)
}

func rep(attrs, result, date, extra string) string {
	s := `<verification:report` + attrs + `>`
	if result != "" {
		s += `<verification:result>` + result + `</verification:result>`
	}
	if date != "" {
		s += `<verification:verificationDate>` + date + `</verification:verificationDate>`
	}
	return s + extra + `</verification:report>`
}

func okDate() string { return nicatNow.Add(-time.Hour).Format(time.RFC3339) }

func TestNicatCreateNoExtension(t *testing.T) {
	p, env := nicatProfile(t)
	in := store.ContactCreate{}
	assert.Nil(t, p.PreContactCreate(env, []byte(`<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><command><create/></command></epp>`), &in))
	assert.Nil(t, in.Verification)
}

func TestNicatCreateAndUpdateAccept(t *testing.T) {
	p, env := nicatProfile(t)
	in := store.ContactCreate{}
	body := rep("", "success", okDate(), `<verification:method>ID-Check</verification:method>`)
	require.Nil(t, p.PreContactCreate(env, vframe("create", body), &in))
	require.NotNil(t, in.Verification)
	assert.Equal(t, "success", in.Verification.Result)
	assert.Equal(t, "ID-Check", in.Verification.Method)
	assert.Equal(t, nicatNow.Add(-time.Hour), in.Verification.VerificationDate.UTC())

	up := store.ContactUpdate{}
	require.Nil(t, p.PreContactUpdate(env, vframe("update", rep("", "failure", nicatNow.Format(time.RFC3339), "")), &up))
	require.NotNil(t, up.Verification)
	assert.Equal(t, "failure", up.Verification.Result)
}

func TestNicatRejections(t *testing.T) {
	long := func(n int) string { return strings.Repeat("a", n) }
	cases := []struct {
		name  string
		inner string
		code  result.Code
		rule  string
		text  string
	}{
		{"none", "", result.CodeParamMissing, RuleNicatVerificationReportRequired, "create and update need exactly one report"},
		{"two", rep("", "success", okDate(), "") + rep("", "success", okDate(), ""), result.CodePolicyError, RuleNicatVerificationReportSingle, "at most one report per command"},
		{"received", rep(` receivedDate="2026-01-01T00:00:00Z"`, "success", okDate(), ""), result.CodePolicyError, RuleNicatVerificationServerAttrs, "receivedDate and clID are set by the server"},
		{"clid", rep(` clID="x"`, "success", okDate(), ""), result.CodePolicyError, RuleNicatVerificationServerAttrs, "receivedDate and clID are set by the server"},
		{"result", rep("", "maybe", okDate(), ""), result.CodeParamSyntax, RuleNicatVerificationResult, "result must be success or failure"},
		{"datebad", rep("", "success", "yesterday", ""), result.CodeParamSyntax, RuleNicatVerificationDate, "verificationDate must be an XML dateTime"},
		{"datemissing", rep("", "success", "", ""), result.CodeParamMissing, RuleNicatVerificationDate, "verificationDate is required"},
		{"future", rep("", "success", nicatNow.Add(time.Second).Format(time.RFC3339), ""), result.CodePolicyError, RuleNicatVerificationDate, "verificationDate must not be in the future"},
		{"method65", rep("", "success", okDate(), `<verification:method>`+long(65)+`</verification:method>`), result.CodeParamSyntax, RuleNicatVerificationTokens, ""},
		{"agent0", rep("", "success", okDate(), `<verification:agent> </verification:agent>`), result.CodeParamSyntax, RuleNicatVerificationTokens, ""},
		{"ref513", rep("", "success", okDate(), `<verification:reference>`+long(513)+`</verification:reference>`), result.CodeParamSyntax, RuleNicatVerificationTokens, ""},
	}
	p, env := nicatProfile(t)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := store.ContactCreate{}
			rej := p.PreContactCreate(env, vframe("create", tc.inner), &in)
			require.NotNil(t, rej)
			assert.Equal(t, tc.code, rej.Code)
			assert.True(t, strings.HasPrefix(rej.Reason, "["+tc.rule+"] "), rej.Reason)
			if tc.text != "" {
				assert.Equal(t, "["+tc.rule+"] "+tc.text, rej.Reason)
			}
			assert.Nil(t, in.Verification)
			// update mirrors create
			up := store.ContactUpdate{}
			rej = p.PreContactUpdate(env, vframe("update", tc.inner), &up)
			require.NotNil(t, rej)
			assert.Equal(t, tc.code, rej.Code)
		})
	}
	// Value of the missing-report rejection
	rej := p.PreContactCreate(env, vframe("create", ""), &store.ContactCreate{})
	assert.Equal(t, "verification:report", rej.Value)
}

func TestNicatContactInfoExt(t *testing.T) {
	p, env := nicatProfile(t)
	const open = `<verification:infData xmlns:verification="http://www.nic.at/xsd/at-ext-verification-1.0">`

	noEmit := env
	noEmit.Emit = func(string) bool { return false }
	assert.Equal(t, "", p.ContactInfoExt(noEmit, store.Contact{}))

	assert.Equal(t, open+`<verification:status s="none"/></verification:infData>`, p.ContactInfoExt(env, store.Contact{}))

	c := store.Contact{Verification: &store.VerificationReport{
		Result: "success", VerificationDate: nicatNow.Add(-time.Hour), Method: "ID<Check>",
		ReceivedDate: nicatNow, ClID: "reg-a",
	}}
	assert.Equal(t, open+`<verification:report receivedDate="2026-01-15T10:00:00Z" clID="reg-a"><verification:result>success</verification:result>`+
		`<verification:verificationDate>2026-01-15T09:00:00Z</verification:verificationDate><verification:method>ID&lt;Check&gt;</verification:method>`+
		`</verification:report><verification:status s="verified"/></verification:infData>`, p.ContactInfoExt(env, c))

	c.Verification.Result = "failure"
	assert.Contains(t, p.ContactInfoExt(env, c), `<verification:status s="failed"/>`)
}
