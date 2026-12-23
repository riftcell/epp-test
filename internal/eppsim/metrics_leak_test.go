//go:build unit

package eppsim

import (
	"bufio"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/eppsim/command"
	"github.com/riftcell/epp-test/pkg/fault"
)

// Synthetic denylist markers, not credentials.
var leakDenylist = []string{
	"secret-registrar", "secret-pw", "secret-domain", "secret-auth", "secret-cltrid-77",
	"secret-contact", "other-registrar-id", "evilcmd",
}

var (
	leakLineRe    = regexp.MustCompile(`^epp_mock_[a-z_]+(\{[a-z_]+="[A-Za-z0-9_:.+\-]*"(,[a-z_]+="[A-Za-z0-9_:.+\-]*")*\})? [0-9]+(\.[0-9]+)?([eE][+-]?[0-9]+)?$`)
	leakCodeRe    = regexp.MustCompile(`^([12][0-9]{3}|unparsed)$`)
	leakLabelRe   = regexp.MustCompile(`command="([^"]*)"`)
	leakClassRe   = regexp.MustCompile(`result_class="([^"]*)"`)
	leakClassOKRe = regexp.MustCompile(`^(ok|client_error|server_error)$`)
	leakLeRe      = regexp.MustCompile(`le="([^"]*)"`)
	leakCodeLblRe = regexp.MustCompile(`code="([^"]*)"`)
)

func assertNoLeak(t *testing.T, body string) {
	t.Helper()
	for _, d := range leakDenylist {
		assert.NotContains(t, body, d, "metrics body leaked %q", d)
	}
	allowed := map[string]bool{"hello": true, "login": true, "logout": true, "other": true}
	for _, n := range command.CommandNames() {
		allowed[n] = true
	}
	sc := bufio.NewScanner(strings.NewReader(body))
	for sc.Scan() {
		line := sc.Text()
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		require.Regexp(t, leakLineRe, line, "bad metrics line: %s", line)
		if m := leakLabelRe.FindStringSubmatch(line); m != nil {
			assert.True(t, allowed[m[1]], "command label %q not in allowlist: %s", m[1], line)
		}
		if m := leakClassRe.FindStringSubmatch(line); m != nil {
			assert.Regexp(t, leakClassOKRe, m[1], "bad result_class label: %s", line)
		}
		if m := leakLeRe.FindStringSubmatch(line); m != nil && m[1] != "+Inf" {
			_, err := strconv.ParseFloat(m[1], 64)
			assert.NoError(t, err, "bad le label: %s", line)
		}
		if m := leakCodeLblRe.FindStringSubmatch(line); m != nil {
			assert.Regexp(t, leakCodeRe, m[1], "bad code label: %s", line)
		}
	}
}

func driveLeakTraffic(t *testing.T, addr string, login bool) {
	t.Helper()
	c := dialServer(t, addr)
	if login {
		roundTrip(t, c, domLogin("secret-registrar", "wrong-secret-pw", "", "secret-cltrid-77"))
		roundTrip(t, c, domLogin("secret-registrar", "secret-pw", "", "secret-cltrid-77"))
	}
	roundTrip(t, c, objCmd("domain", "create", `<domain:name>secret-domain.example</domain:name><domain:authInfo><domain:pw>secret-auth</domain:pw></domain:authInfo>`, "secret-cltrid-77"))
	roundTrip(t, c, objCmd("contact", "create", `<contact:id>secret-contact</contact:id>`, "secret-cltrid-77"))
	roundTrip(t, c, pollFrame("req", "", "secret-cltrid-77"))
	roundTrip(t, c, "not xml at all secret-domain")
	roundTrip(t, c, eppCmd(`<evilcmd/>`, "secret-cltrid-77"))
	if login {
		c2 := dialServer(t, addr)
		roundTrip(t, c2, domLogin("other-registrar-id", "pw-other", "", "L-2"))
		roundTrip(t, c2, domCheck("secret-domain.example", "secret-cltrid-77"))
	}
}

func TestMetricsLeakStateful(t *testing.T) {
	cfg := Config{Auth: AuthConfig{Strict: true, Users: map[string]string{"secret-registrar": "secret-pw", "other-registrar-id": "pw-other"}}}
	s, addr := metricsServer(t, cfg, fault.FaultProfile{})
	driveLeakTraffic(t, addr, true)
	body := string(s.Metrics())
	require.Contains(t, body, "epp_mock_commands_total")
	require.Contains(t, body, "epp_mock_command_duration_seconds_count")
	assertNoLeak(t, body)
}

func TestMetricsLeakStateless(t *testing.T) {
	s, addr := metricsServer(t, Config{Mode: ModeStateless}, fault.FaultProfile{})
	driveLeakTraffic(t, addr, false)
	body := string(s.Metrics())
	require.Contains(t, body, "epp_mock_commands_total")
	require.Contains(t, body, "epp_mock_command_duration_seconds_count")
	assertNoLeak(t, body)
}
