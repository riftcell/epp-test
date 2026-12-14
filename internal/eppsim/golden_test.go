//go:build unit

package eppsim

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

const (
	goldHead = "<?xml version=\"1.0\" encoding=\"UTF-8\" standalone=\"no\"?><epp xmlns=\"urn:ietf:params:xml:ns:epp-1.0\"><response>"
	goldTail = "</response></epp>"
)

// TestGoldenResponses pins the v1.2.1 response bytes for ordinary input so the
// escaping change cannot alter behaviour for valid requests.
func TestGoldenResponses(t *testing.T) {
	s := New(Config{})
	s.svTRID.Store(41)
	assert.Equal(t, goldHead+"<result code=\"1000\"><msg>Command completed successfully</msg></result><trID><clTRID>ABC-123</clTRID><svTRID>mock-42</svTRID></trID>"+goldTail, string(s.resp1000("ABC-123")))
	assert.Equal(t, goldHead+"<result code=\"1500\"><msg>Command completed successfully; ending session</msg></result><trID><clTRID>ABC-123</clTRID><svTRID>mock-43</svTRID></trID>"+goldTail, string(s.resp1500("ABC-123")))
	assert.Equal(t, goldHead+"<result code=\"2000\"><msg>Unknown command</msg></result><trID><svTRID>mock-44</svTRID></trID>"+goldTail, string(s.resp2000()))
	assert.Equal(t, goldHead+"<result code=\"2200\"><msg>Authentication error; server closing connection</msg></result><trID><clTRID>ABC-123</clTRID><svTRID>mock-45</svTRID></trID>"+goldTail,
		string(s.buildResp(2200, "Authentication error; server closing connection", "ABC-123")))
	assert.Equal(t, goldHead+"<result code=\"1000\"><msg>Command completed successfully</msg></result><trID><svTRID>mock-46</svTRID></trID>"+goldTail, string(s.resp1000("")))

	req := `<epp><command><check><domain:check xmlns:domain="urn:ietf:params:xml:ns:domain-1.0"><domain:name>example.com</domain:name><domain:name>test.net</domain:name></domain:check></check><clTRID>ABC-123</clTRID></command></epp>`
	assert.Equal(t, goldHead+"<result code=\"1000\"><msg>Command completed successfully</msg></result><resData><domain:chkData xmlns:domain=\"urn:ietf:params:xml:ns:domain-1.0\"><domain:cd><domain:name avail=\"1\">example.com</domain:name></domain:cd><domain:cd><domain:name avail=\"1\">test.net</domain:name></domain:cd></domain:chkData></resData><trID><svTRID>mock-47</svTRID></trID>"+goldTail, string(s.domainCheckResp(req)))
}
