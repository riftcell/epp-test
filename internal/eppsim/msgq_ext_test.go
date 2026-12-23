//go:build unit

package eppsim

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"github.com/riftcell/epp-test/internal/eppsim/result"
	"github.com/riftcell/epp-test/internal/eppsim/store"
)

func TestMessageExtRendersAfterResDataBeforeTrID(t *testing.T) {
	m := store.Message{ID: 3, QDate: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), Text: "hi",
		ResData: `<a:r xmlns:a="urn:a"/>`, Ext: `<x:e xmlns:x="urn:x"/>`}
	out := string(result.Build(result.Spec{Code: result.CodeAckToDequeue, SvTRID: "s", ClTRID: "c",
		MsgQ: msgQFull(m, 1), ResData: messageResData(m), Ext: m.Ext}))
	i, j, k := strings.Index(out, "</resData>"), strings.Index(out, `<extension><x:e`), strings.Index(out, "<trID>")
	assert.True(t, 0 < i && i < j && j < k, out)
}

func TestMessageWithoutExtHasNoExtension(t *testing.T) {
	m := store.Message{ID: 3, Text: "hi"}
	assert.Empty(t, m.Ext)
	out := string(result.Build(result.Spec{Code: result.CodeAckToDequeue, SvTRID: "s", MsgQ: msgQFull(m, 1), Ext: m.Ext}))
	assert.NotContains(t, out, "<extension>")
}

func TestPanDataTRIDs(t *testing.T) {
	d := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	got := domainPanData(store.PanView{Name: "a.com", Result: true, Date: d, ClTRID: "abc", SvTRID: "mock-9"}, "7")
	assert.Contains(t, got, `<domain:paTRID><clTRID>abc</clTRID><svTRID>mock-9</svTRID></domain:paTRID>`)
	got = domainPanData(store.PanView{Name: "a.com", Date: d, SvTRID: "mock-9"}, "7")
	assert.Contains(t, got, `<domain:paTRID><svTRID>mock-9</svTRID></domain:paTRID>`)
	got = domainPanData(store.PanView{Name: "a.com", Date: d}, "7")
	assert.Contains(t, got, `<domain:paTRID><svTRID>MOCK-EVT-7</svTRID></domain:paTRID>`)
}
