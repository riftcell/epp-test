//go:build unit

package epp_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/registrar"
)

var restoreOKXML = []byte(`<?xml version="1.0" encoding="UTF-8" standalone="no"?>
<epp xmlns="urn:ietf:params:xml:ns:epp-1.0" xmlns:epp="urn:ietf:params:xml:ns:epp-1.0">
  <response>
    <result code="1000"><msg>ok</msg></result>
    <extension>
      <rgp:upData xmlns:rgp="urn:ietf:params:xml:ns:rgp-1.0"><rgp:rgpStatus s="pendingRestore"/></rgp:upData>
    </extension>
    <trID><clTRID>c</clTRID><svTRID>s</svTRID></trID>
  </response>
</epp>`)

func rgpAdapter(t *testing.T, resp []byte) (adapterAPI, <-chan []byte) {
	t.Helper()
	a, srv, _ := newExtAdapter(t, []string{registrar.RGPNS}, greetingWith(registrar.RGPNS))
	srv.Expect <- resp
	return a, srv.Received
}

func TestRestoreRequest(t *testing.T) {
	a, frames := rgpAdapter(t, restoreOKXML)
	res, err := a.RestoreRequest(context.Background(), "example.com")
	require.NoError(t, err)
	assert.Equal(t, []string{"pendingRestore"}, res.RGPStatus)
	assert.Equal(t, "example.com", res.Name)
	f := string(commandFrame(t, frames))
	assert.Contains(t, f, "<domain:chg></domain:chg>")
	assert.Contains(t, f, `xmlns:rgp="urn:ietf:params:xml:ns:rgp-1.0"`)
	assert.Contains(t, f, `<rgp:restore op="request"></rgp:restore>`)
	assert.NotContains(t, f, "<domain:add>")
	assert.NotContains(t, f, "<domain:rem>")
}

func TestRestoreRequest_NoUpData(t *testing.T) {
	a, _ := rgpAdapter(t, successXML)
	res, err := a.RestoreRequest(context.Background(), "example.com")
	require.NoError(t, err)
	assert.Empty(t, res.RGPStatus)
}

func TestRestoreReport_DefaultsAndOrder(t *testing.T) {
	a, frames := rgpAdapter(t, restoreOKXML)
	fixed := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	a.SetClock(func() time.Time { return fixed })
	_, err := a.RestoreReport(context.Background(), "example.com", registrar.RestoreReport{
		PreData: "pre", PostData: "post", ResReason: "reason",
		DelTime: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
	})
	require.NoError(t, err)
	f := string(commandFrame(t, frames))
	assert.Contains(t, f, `op="report"`)
	assert.Contains(t, f, "<rgp:resTime>2026-12-15T10:00:00Z</rgp:resTime>")
	assert.Contains(t, f, "<rgp:delTime>2026-12-01T00:00:00Z</rgp:delTime>")
	assert.Contains(t, f, registrar.DefaultRestoreStatement1)
	assert.Contains(t, f, strings.ReplaceAll(registrar.DefaultRestoreStatement2, "'", "&#39;"))
	assert.Equal(t, 2, strings.Count(f, `<rgp:statement lang="en">`))
	assert.NotContains(t, f, "rgp:other")
	last := -1
	for _, tag := range []string{"<rgp:preData>", "<rgp:postData>", "<rgp:delTime>", "<rgp:resTime>", "<rgp:resReason>", "<rgp:statement"} {
		i := strings.Index(f, tag)
		require.Greater(t, i, last, tag)
		last = i
	}
}

func TestRestoreReport_Other(t *testing.T) {
	a, frames := rgpAdapter(t, restoreOKXML)
	_, err := a.RestoreReport(context.Background(), "example.com", registrar.RestoreReport{Other: "misc"})
	require.NoError(t, err)
	assert.Contains(t, string(commandFrame(t, frames)), "<rgp:other>misc</rgp:other>")
}

func TestRestore_Unsupported(t *testing.T) {
	a, srv, _ := newExtAdapter(t, nil, greetingWith(registrar.RGPNS))
	_, err := a.RestoreRequest(context.Background(), "example.com")
	require.Error(t, err)
	assert.True(t, errors.Is(err, registrar.ErrUnsupported))
	assert.Contains(t, err.Error(), registrar.RGPNS)
	_, err = a.RestoreReport(context.Background(), "example.com", registrar.RestoreReport{})
	assert.True(t, errors.Is(err, registrar.ErrUnsupported))
	select {
	case f := <-srv.Received:
		t.Fatalf("unexpected frame: %s", f)
	case <-time.After(300 * time.Millisecond):
	}
}

func TestRestore_EPPError(t *testing.T) {
	e := []byte(strings.Replace(string(error2302XML), "2302", "2304", 1))
	a, _ := rgpAdapter(t, e)
	_, err := a.RestoreRequest(context.Background(), "example.com")
	var ee *registrar.EPPError
	require.True(t, errors.As(err, &ee))
	assert.Equal(t, 2304, ee.Code)
}
