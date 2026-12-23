//go:build unit

package command

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func nicatDeleteFrame(inner string) []byte {
	return []byte(`<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><command><delete><domain:delete xmlns:domain="` + NSDomain +
		`"><domain:name>x.at</domain:name></domain:delete></delete><extension><at-ext-domain:delete xmlns:at-ext-domain="` +
		NSNicatDomain + `">` + inner + `</at-ext-domain:delete></extension></command></epp>`)
}

func TestNicatDomainDeleteDecode(t *testing.T) {
	for name, tc := range map[string]struct {
		inner string
		want  *string
	}{
		"expiration": {`<at-ext-domain:scheduledate> expiration </at-ext-domain:scheduledate>`, ptr("expiration")},
		"now":        {`<at-ext-domain:scheduledate>now</at-ext-domain:scheduledate>`, ptr("now")},
		"empty":      {`<at-ext-domain:scheduledate/>`, ptr("")},
		"bogus":      {`<at-ext-domain:scheduledate>soon</at-ext-domain:scheduledate>`, ptr("soon")},
		"missing":    {``, nil},
	} {
		t.Run(name, func(t *testing.T) {
			var d NicatDomainDelete
			require.NoError(t, DecodeExtension(nicatDeleteFrame(tc.inner), "delete", NSNicatDomain, &d))
			assert.Equal(t, tc.want, d.ScheduleDate)
		})
	}
}

func ptr(s string) *string { return &s }

const withdrawXML = `<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><extension><command xmlns="http://www.nic.at/xsd/at-ext-epp-1.0"><withdraw>` +
	`<domain:withdraw xmlns:domain="http://www.nic.at/xsd/at-ext-domain-1.0"><domain:name>x.at</domain:name><domain:zd value="1"/></domain:withdraw>` +
	`</withdraw><clTRID>ABC-1</clTRID></command></extension></epp>`

func TestDecodeNicatWithdraw(t *testing.T) {
	w, err := DecodeNicatWithdraw([]byte(withdrawXML))
	require.NoError(t, err)
	require.NotNil(t, w.Name)
	require.NotNil(t, w.ZD)
	assert.Equal(t, "x.at", *w.Name)
	assert.Equal(t, "1", *w.ZD)
	assert.Equal(t, "ABC-1", w.ClTRID)
}

func TestDecodeNicatWithdrawOther(t *testing.T) {
	_, err := DecodeNicatWithdraw(nicatDeleteFrame(``))
	assert.ErrorIs(t, err, ErrNoPayload)
	_, err = DecodeNicatWithdraw([]byte(`<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><hello/></epp>`))
	assert.ErrorIs(t, err, ErrNoPayload)
	_, err = DecodeNicatWithdraw([]byte(`<!DOCTYPE epp [<!ENTITY a "b">]>` + withdrawXML))
	require.Error(t, err)
	assert.NotErrorIs(t, err, ErrNoPayload)
	w, err := DecodeNicatWithdraw([]byte(`<epp><extension><command xmlns="http://www.nic.at/xsd/at-ext-epp-1.0"><withdraw><domain:withdraw xmlns:domain="http://www.nic.at/xsd/at-ext-domain-1.0"/></withdraw></command></extension></epp>`))
	require.NoError(t, err)
	assert.Nil(t, w.Name)
	assert.Nil(t, w.ZD)
}
