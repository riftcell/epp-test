//go:build unit

package epp

import (
	"bytes"
	"errors"
	"io"
	"net"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/config"
	eppframe "github.com/riftcell/epp-test/pkg/epp/frame"
	eppxml "github.com/riftcell/epp-test/pkg/epp/xml"
	"github.com/riftcell/epp-test/pkg/registrar"
)

// recConn records every byte written; reads are served from a canned response.
type recConn struct {
	net.Conn
	mu      sync.Mutex
	written bytes.Buffer
	resp    *bytes.Reader
}

func (c *recConn) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.written.Write(p)
}
func (c *recConn) Read(p []byte) (int, error)       { return c.resp.Read(p) }
func (c *recConn) SetDeadline(time.Time) error      { return nil }
func (c *recConn) SetReadDeadline(time.Time) error  { return nil }
func (c *recConn) SetWriteDeadline(time.Time) error { return nil }
func (c *recConn) Close() error                     { return nil }
func (c *recConn) n() int                           { c.mu.Lock(); defer c.mu.Unlock(); return c.written.Len() }

const okResp = `<?xml version="1.0" encoding="UTF-8"?><epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><response><result code="1000"><msg>Command completed successfully</msg></result><trID><svTRID>sv-1</svTRID></trID></response></epp>`
const badResp = `<?xml version="1.0" encoding="UTF-8"?><epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><response><result code="1000"></result></response></epp>`

func framed(t *testing.T, payload string) []byte {
	var b bytes.Buffer
	require.NoError(t, eppframe.WriteFrame(&b, []byte(payload)))
	return b.Bytes()
}

func newRec(t *testing.T, resp string) *recConn {
	return &recConn{resp: bytes.NewReader(framed(t, resp))}
}

func hostCreate(name string) eppxml.EPPEnvelope {
	return eppxml.EPPEnvelope{Command: &eppxml.EPPCommand{
		Create: &eppxml.Create{Host: &eppxml.HostCreateCommand{Name: name}},
		ClTRID: "gsd-t-1",
	}}
}

func newVal(t *testing.T, opts ...Option) *GenericEPPAdapter {
	a, err := NewGenericEPPAdapter("t", config.RegistrarConfig{}, opts...)
	require.NoError(t, err)
	return a
}

func TestValidationRejectDoesNotWrite(t *testing.T) {
	a := newVal(t, WithValidation(registrar.Validation{Requests: registrar.ValidateReject}))
	c := newRec(t, okResp)
	_, err := a.sendAndReceive(c, hostCreate(""))
	var se *registrar.SchemaError
	require.ErrorAs(t, err, &se)
	assert.Equal(t, "request", se.Direction)
	assert.Equal(t, 0, c.n(), "nothing may be written")
	// connection still usable for a valid command
	resp, err := a.sendAndReceive(c, hostCreate("ns1.example.com"))
	require.NoError(t, err)
	assert.Equal(t, 1000, resp.Response.Result.Code)
	assert.Positive(t, c.n())
}

func TestValidationWarnCallsCallbackAndSends(t *testing.T) {
	var got []*registrar.SchemaError
	a := newVal(t,
		WithValidation(registrar.Validation{Requests: registrar.ValidateWarn, Responses: registrar.ValidateOff}),
		WithOnSchemaWarning(func(e *registrar.SchemaError) { got = append(got, e) }))
	c := newRec(t, okResp)
	resp, err := a.sendAndReceive(c, hostCreate(""))
	require.NoError(t, err)
	assert.Equal(t, 1000, resp.Response.Result.Code)
	require.Len(t, got, 1)
	assert.Equal(t, "request", got[0].Direction)
	assert.Positive(t, c.n())
}

func TestValidationZeroValueIsWarn(t *testing.T) {
	var got []*registrar.SchemaError
	a := newVal(t, WithValidation(registrar.Validation{}),
		WithOnSchemaWarning(func(e *registrar.SchemaError) { got = append(got, e) }))
	c := newRec(t, badResp)
	_, err := a.sendAndReceive(c, hostCreate(""))
	require.NoError(t, err)
	dirs := map[string]bool{}
	for _, e := range got {
		dirs[e.Direction] = true
	}
	assert.True(t, dirs["request"] && dirs["response"], "both directions warn: %v", dirs)
}

func TestValidationResponseReject(t *testing.T) {
	a := newVal(t, WithValidation(registrar.Validation{Requests: registrar.ValidateOff, Responses: registrar.ValidateReject}))
	c := newRec(t, badResp)
	_, err := a.sendAndReceive(c, hostCreate(""))
	var se *registrar.SchemaError
	require.ErrorAs(t, err, &se)
	assert.Equal(t, "response", se.Direction)
	assert.Positive(t, c.n(), "request was sent, response read")
	_, err = io.ReadAll(c.resp)
	require.NoError(t, err)
	assert.Zero(t, c.resp.Len(), "response frame fully consumed")
}

func TestSchemaErrorAsDistinctFromEPPError(t *testing.T) {
	var err error = &registrar.SchemaError{Direction: "request", Element: "name", Reason: "bad"}
	var ee *registrar.EPPError
	var se *registrar.SchemaError
	assert.True(t, errors.As(err, &se))
	assert.False(t, errors.As(err, &ee))
	assert.Equal(t, "epp schema request: name: bad", err.Error())
}

func TestValidationOffByDefaultBytesUnchanged(t *testing.T) {
	plain := newVal(t)
	c1 := newRec(t, okResp)
	_, err := plain.sendAndReceive(c1, hostCreate(""))
	require.NoError(t, err)

	warn := newVal(t, WithValidation(registrar.Validation{Requests: registrar.ValidateWarn, Responses: registrar.ValidateOff}), WithOnSchemaWarning(func(*registrar.SchemaError) {}))
	c2 := newRec(t, okResp)
	_, err = warn.sendAndReceive(c2, hostCreate(""))
	require.NoError(t, err)
	assert.Equal(t, c1.written.Bytes(), c2.written.Bytes())
	assert.Nil(t, plain.currentValidation())
}

func TestValidationUnknownExtensionSkipped(t *testing.T) {
	a := newVal(t, WithValidation(registrar.Validation{Requests: registrar.ValidateReject}))
	env := hostCreate("ns1.example.com")
	env.Command.Extension = &eppxml.RawExtension{Inner: []byte(`<x:foo xmlns:x="urn:example:unknown-1.0"><x:bar/></x:foo>`)}
	c := newRec(t, okResp)
	_, err := a.sendAndReceive(c, env)
	require.NoError(t, err)
}

func TestValidationRedactsPassword(t *testing.T) {
	a := newVal(t, WithValidation(registrar.Validation{Requests: registrar.ValidateReject}))
	env := eppxml.EPPEnvelope{Command: &eppxml.EPPCommand{
		Login:  &eppxml.Login{ClID: "u", PW: "SECRET-pw-1"},
		ClTRID: "gsd-t-1",
	}}
	c := newRec(t, okResp)
	_, err := a.sendAndReceive(c, env)
	var se *registrar.SchemaError
	require.ErrorAs(t, err, &se)
	assert.NotContains(t, err.Error(), "SECRET-pw-1")
}
