//go:build unit

package eppsim

import (
	"regexp"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gopkg.in/yaml.v3"
)

// allOptionsCfg turns every Phase 21 lifecycle option on.
func allOptionsCfg(t *testing.T, mode string) Config {
	cfg := fixedCfg(t)
	cfg.RGP, cfg.Grace = true, true
	cfg.ExDateMode = mode
	cfg.TransferLock = 60 * day
	cfg.ContactTransfer = true
	cfg.PollEvents = "all"
	cfg.TransferWindow = time.Hour
	return cfg
}

var queueTextRe = regexp.MustCompile(`<msg>([^<]*)</msg>`)

// drainQueue polls and acks everything on a connection and returns the message texts and q dates in order.
func drainQueue(t *testing.T, c func(string) string) (texts, qdates []string) {
	t.Helper()
	idRe := regexp.MustCompile(`<msgQ count="\d+" id="(\d+)"`)
	for i := 0; i < 50; i++ {
		got := c(pollFrame("req", "", "DQ-1"))
		if !regexp.MustCompile(`code="1301"`).MatchString(got) {
			return texts, qdates
		}
		id := idRe.FindStringSubmatch(got)
		require.NotNil(t, id, got)
		if m := queueTextRe.FindAllStringSubmatch(got, -1); len(m) > 0 {
			texts = append(texts, m[len(m)-1][1])
		}
		if m := qDateRe.FindStringSubmatch(got); m != nil {
			qdates = append(qdates, m[1])
		}
		require.Contains(t, c(pollFrame("ack", id[1], "DQ-2")), `code="1000"`)
	}
	t.Fatal("queue did not drain")
	return nil, nil
}

func stateYAML(t *testing.T, s *Server) string {
	t.Helper()
	st, err := s.State("")
	require.NoError(t, err)
	b, err := yaml.Marshal(st)
	require.NoError(t, err)
	return string(b)
}

// TestLifecycleEndToEnd drives every Phase 21 option together and walks the five roadmap success criteria.
func TestLifecycleEndToEnd(t *testing.T) {
	// SC1 + SC2: transfer lock and addPeriod, with every option on.
	t.Run("lock and add grace", func(t *testing.T) {
		_, _, conn := transferFixture(t, allOptionsCfg(t, "autorenew"))
		a, b := conn("reg-a"), conn("reg-b")
		seedExample(t, a)
		got := b(domTransfer("example.com", "request", "pw-ex", "", "", "X-1"))
		assert.Contains(t, got, `code="2304"`)
		assert.Contains(t, got, "within 60 days")

		assert.Contains(t, a(domInfo("example.com", "", "", "I-1")), `<rgp:rgpStatus s="addPeriod"/>`)
		require.Contains(t, a(domCreatePW("gone.example", "pw-g", "C-2")), `code="1000"`)
		assert.Contains(t, a(domDelete("gone.example", "D-1")), `code="1000"`)
		assert.Contains(t, a(domInfo("gone.example", "", "", "I-2")), `code="2303"`)
	})

	// SC3: auto-renew stamps event times; one jump equals many small steps.
	t.Run("autorenew equivalence", func(t *testing.T) {
		var states, queues [2]string
		for i, steps := range []int{1, 400} {
			s, _, conn := transferFixture(t, allOptionsCfg(t, "autorenew"))
			a := conn("reg-a")
			seedExample(t, a)
			orig := exDateOf(t, a(domInfo("example.com", "", "", "I-0")))
			for n := 0; n < steps; n++ {
				d := "+400d"
				if steps > 1 {
					d = "+1d"
				}
				_, err := s.AdvanceBy(d)
				require.NoError(t, err)
			}
			info := a(domInfo("example.com", "", "", "I-1"))
			assert.Equal(t, "2028"+orig[4:], exDateOf(t, info), "exDate moved forward one year")
			assert.Contains(t, info, `<rgp:rgpStatus s="autoRenewPeriod"/>`)
			states[i] = stateYAML(t, s)
			texts, qdates := drainQueue(t, a)
			require.NotEmpty(t, texts)
			assert.Contains(t, texts[0], "auto-renewed until 2028-01-15")
			assert.Equal(t, "2027-01-15T10:00:00Z", qdates[0], "qDate is the original exDate")
			queues[i] = joinLines(texts, qdates)
		}
		assert.Equal(t, states[0], states[1], "registry state after one jump equals daily steps")
		assert.Equal(t, queues[0], queues[1], "poll queue after one jump equals daily steps")
	})

	// SC3 (second scenario): expire mode.
	t.Run("expire mode", func(t *testing.T) {
		s, _, conn := transferFixture(t, allOptionsCfg(t, "expire"))
		a := conn("reg-a")
		seedExample(t, a)
		_, err := s.AdvanceBy("+367d")
		require.NoError(t, err)
		info := a(domInfo("example.com", "", "", "I-1"))
		assert.Contains(t, info, `<domain:status s="pendingDelete"/>`)
		assert.Contains(t, info, rgpInfoXML("redemptionPeriod"))
		texts, qdates := drainQueue(t, a)
		require.NotEmpty(t, texts)
		assert.Equal(t, "Domain example.com expired.", texts[0])
		assert.Equal(t, "2027-01-15T10:00:00Z", qdates[0])
	})

	// SC4: contact transfer, trnData messages, restore panData and the queue cap.
	t.Run("contact transfer and queue cap", func(t *testing.T) {
		cfg := allOptionsCfg(t, "autorenew")
		cfg.Limits = DefaultLimits()
		cfg.Limits.MaxQueue = 3
		s, _, conn := transferFixture(t, cfg)
		a, b := conn("reg-a"), conn("reg-b")
		seedContact(t, a)
		require.Contains(t, b(conTransfer("ct-1", "request", "s3cret-pw", "X-1")), `code="1001"`)
		got := a(conTransfer("ct-1", "approve", "", "X-2"))
		assert.Contains(t, got, `<contact:trStatus>clientApproved</contact:trStatus>`)
		assert.Contains(t, b(contactInfo("ct-1", "", "I-1")), `<contact:trDate>`)
		first := a(pollFrame("req", "", "P-1"))
		assert.Contains(t, first, `<contact:trnData`)

		_, err := s.AdvanceBy("+1200d") // three auto-renewals of linked.example
		require.NoError(t, err)
		texts, _ := drainQueue(t, a)
		assert.Len(t, texts, 3, "queue is capped at MaxQueue")
		for _, tx := range texts {
			assert.NotContains(t, tx, "2029-01-15")
			assert.NotContains(t, tx, "2030-01-15", "newest messages are dropped, not the oldest")
		}
	})

	t.Run("restore panData", func(t *testing.T) {
		s, c := rgpEnv(t, func(cfg *Config) {
			*cfg = allOptionsCfg(t, "autorenew")
			cfg.RGP = true
		})
		s.Clock().Advance(6 * day)
		deleteIt(t, c)
		require.Contains(t, roundTrip(t, c, reqRestore("example.com", "RQ")), `code="1000"`)
		require.Contains(t, roundTrip(t, c, repRestore("example.com", fullReport(), "RP")), `code="1000"`)
		got := roundTrip(t, c, eppCmd(`<poll op="req"/>`, "P1"))
		assert.Contains(t, got, `<domain:name paResult="1">example.com</domain:name>`)
		assert.Contains(t, got, `<domain:paTRID><svTRID>MOCK-EVT-`)
	})

	// SC5: export and reload keep grace windows and contact trDate.
	t.Run("export reload round trip", func(t *testing.T) {
		cfg := allOptionsCfg(t, "autorenew")
		s, _, conn := transferFixture(t, cfg)
		a, b := conn("reg-a"), conn("reg-b")
		seedContact(t, a)
		require.Contains(t, b(conTransfer("ct-1", "request", "s3cret-pw", "X-1")), `code="1001"`)
		require.Contains(t, a(conTransfer("ct-1", "approve", "", "X-2")), `code="1000"`)
		exported := stateYAML(t, s)
		assert.Contains(t, exported, "grace:")
		assert.Contains(t, exported, "trDate:")

		cfg2 := allOptionsCfg(t, "autorenew")
		cfg2.Seed = mustSeed(t, exported)
		_, _, conn2 := transferFixture(t, cfg2)
		a2, b2 := conn2("reg-a"), conn2("reg-b")
		assert.Contains(t, a2(domInfo("linked.example", "", "", "I-1")), `<rgp:rgpStatus s="addPeriod"/>`)
		assert.Contains(t, b2(contactInfo("ct-1", "", "I-2")), `<contact:trDate>`)
	})

	// Zero config keeps v1.3 behaviour: no rgpStatus, no msgQ, contact:transfer is 2101.
	t.Run("zero config", func(t *testing.T) {
		_, _, conn := transferFixture(t, fixedCfg(t))
		a, b := conn("reg-a"), conn("reg-b")
		seedContact(t, a)
		got := a(domInfo("linked.example", "", "", "I-1"))
		assert.NotContains(t, got, "rgpStatus")
		assert.NotContains(t, got, "<msgQ")
		assert.Contains(t, b(conTransfer("ct-1", "request", "s3cret-pw", "X-1")), `code="2101"`)
		assert.Contains(t, a(pollFrame("req", "", "P-1")), `code="1300"`)
	})
}

func joinLines(texts, qdates []string) string {
	out := ""
	for i := range texts {
		out += texts[i] + "|"
		if i < len(qdates) {
			out += qdates[i]
		}
		out += "\n"
	}
	return out
}
