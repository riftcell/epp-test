//go:build unit

package eppsim

import (
	"encoding/xml"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/internal/eppsim/seed"
	"github.com/riftcell/epp-test/internal/eppsim/store"
)

// Pitfall 1: Decoder.Token accepts an unbound prefix, which is why validation tracks scopes over RawToken.
func TestPitfallTokenAcceptsUnboundPrefix(t *testing.T) {
	dec := xml.NewDecoder(strings.NewReader(`<a:x>t</a:x>`))
	for {
		_, err := dec.Token()
		if err != nil {
			assert.Equal(t, "EOF", err.Error())
			break
		}
	}
	require.Error(t, checkNamespaces([]byte(`<a:x>t</a:x>`)))
}

func TestValidateMessageRefuses(t *testing.T) {
	for name, m := range map[string]store.Message{
		"unbound element prefix":   {Text: "t", ResData: `<a:x/>`},
		"unclosed element":         {Text: "t", Ext: `<x xmlns="urn:x">`},
		"unbound attribute prefix": {Text: "t", Ext: `<x xmlns="urn:x" b:k="v"/>`},
		"mismatched end":           {Text: "t", Ext: `<x xmlns="urn:x"></y>`},
	} {
		t.Run(name, func(t *testing.T) {
			err := validateMessage(m)
			var se *store.Error
			require.ErrorAs(t, err, &se)
			assert.Equal(t, store.KindSyntax, se.Kind)
			assert.NotEmpty(t, se.Reason)
		})
	}
}

func TestValidateMessageAccepts(t *testing.T) {
	for name, m := range map[string]store.Message{
		"plain":        {Text: "t"},
		"own xmlns":    {Text: "t", ResData: `<a:x xmlns:a="urn:a"><a:y/></a:x>`},
		"unprefixed":   {Text: "t", Ext: `<x xmlns="urn:x"><y/></x>`},
		"xml:lang":     {Text: "t", Ext: `<x xmlns="urn:x" xml:lang="en"/>`},
		"prefixed ext": {Text: "t", Ext: `<e:x xmlns:e="urn:e" e:k="v"/>`},
	} {
		t.Run(name, func(t *testing.T) { assert.NoError(t, validateMessage(m)) })
	}
}

func TestEnqueueMessageWire(t *testing.T) {
	s, _, c := domainEnv(t, fixedCfg(t))
	// Same as Enqueue.
	em, err := s.EnqueueMessage(MessageSpec{Registrar: "reg-a", Msg: "plain"})
	require.NoError(t, err)
	assert.Equal(t, "plain", em.Text)

	_, err = s.EnqueueMessage(MessageSpec{Registrar: "reg-a", Msg: "full",
		ResData: `<d:r xmlns:d="urn:d"/>`, Ext: `<e:x xmlns:e="urn:e"/>`, QDate: "2025-12-01T00:00:00Z",
		PanData: &seed.PanData{Name: "a.com", Result: true, ClTRID: "cl-1", SvTRID: "sv-1"}})
	require.NoError(t, err)

	got := roundTrip(t, c, eppCmd(`<poll op="req"/>`, "P1"))
	assert.Contains(t, got, `<msg>plain</msg>`)
	require.Contains(t, roundTrip(t, c, eppCmd(`<poll op="ack" msgID="`+em.ID+`"/>`, "P2")), `code="1000"`)
	got = roundTrip(t, c, eppCmd(`<poll op="req"/>`, "P3"))
	assert.Contains(t, got, `<qDate>2025-12-01T00:00:00Z</qDate>`)
	assert.Contains(t, got, `<domain:paTRID><clTRID>cl-1</clTRID><svTRID>sv-1</svTRID></domain:paTRID>`)
	i, j, k := strings.Index(got, "</resData>"), strings.Index(got, `<extension><e:x`), strings.Index(got, "<trID>")
	assert.True(t, 0 < i && i < j && j < k, got)

	_, err = s.EnqueueMessage(MessageSpec{Registrar: "reg-a", Msg: "bad", Ext: `<e:x/>`})
	var se *store.Error
	require.ErrorAs(t, err, &se)
	assert.Equal(t, store.KindSyntax, se.Kind)
	_, err = s.EnqueueMessage(MessageSpec{Msg: "x"})
	assert.ErrorIs(t, err, ErrNeedRegistrar)
}

func TestEnqueueMessageQueueFull(t *testing.T) {
	cfg := fixedCfg(t)
	cfg.Limits.MaxQueue = 1
	s, _, _ := domainEnv(t, cfg)
	_, err := s.EnqueueMessage(MessageSpec{Registrar: "reg-a", Msg: "one"})
	require.NoError(t, err)
	_, err = s.EnqueueMessage(MessageSpec{Registrar: "reg-a", Msg: "two"})
	var se *store.Error
	require.ErrorAs(t, err, &se)
	assert.Equal(t, store.KindLimit, se.Kind)
}

func TestEnqueueMessageStateless(t *testing.T) {
	s := New(Config{Mode: ModeStateless})
	_, err := s.EnqueueMessage(MessageSpec{Registrar: "reg-a", Msg: "x"})
	assert.ErrorIs(t, err, ErrStateless)
}
