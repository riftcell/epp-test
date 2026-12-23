//go:build unit

package eppxsd

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	corpus "github.com/riftcell/epp-test/internal/eppxsd/testdata"
)

func mustBundle(t *testing.T) Validator {
	t.Helper()
	v, err := Bundle()
	require.NoError(t, err)
	return v
}

func dirOf(s string) Direction { return Direction(s) }

func TestBundleLoadsNineSchemas(t *testing.T) {
	v := mustBundle(t)
	require.Len(t, v.Namespaces(), 9)
	for _, ns := range []string{
		"urn:ietf:params:xml:ns:epp-1.0", "urn:ietf:params:xml:ns:eppcom-1.0", "urn:ietf:params:xml:ns:domain-1.0",
		"urn:ietf:params:xml:ns:contact-1.0", "urn:ietf:params:xml:ns:host-1.0", "urn:ietf:params:xml:ns:secDNS-1.1",
		"urn:ietf:params:xml:ns:rgp-1.0", "urn:ietf:params:xml:ns:epp:fee-1.0", "urn:org:domainrobot:ns:ext-1.0",
	} {
		require.Contains(t, v.Namespaces(), ns)
	}
	same, err := Bundle()
	require.NoError(t, err)
	require.Same(t, v, same)
	// The two internetx base imports are not embedded; the loader reports them as ignored.
	require.NotEmpty(t, BundleLoadWarnings())
}

func TestGoodCorpus(t *testing.T) {
	v := mustBundle(t)
	for _, f := range corpus.Good {
		t.Run(f.Name, func(t *testing.T) {
			r := v.Validate([]byte(f.XML), dirOf(f.Dir))
			require.True(t, r.OK(), "issues: %+v", r.Issues)
			require.Empty(t, r.Skipped)
		})
	}
}

func TestBadCorpus(t *testing.T) {
	v := mustBundle(t)
	for _, f := range corpus.Bad {
		t.Run(f.Name, func(t *testing.T) {
			r := v.Validate([]byte(f.XML), dirOf(f.Dir))
			require.False(t, r.OK(), "frame was accepted")
			for _, is := range r.Issues {
				require.NotEmpty(t, is.Reason)
				require.NotEmpty(t, is.Element, "issue without element: %+v", is)
				require.Equal(t, dirOf(f.Dir), is.Direction)
			}
			if f.Element != "" {
				var found bool
				for _, is := range r.Issues {
					found = found || is.Element == f.Element
				}
				require.True(t, found, "no issue for element %q: %+v", f.Element, r.Issues)
			}
		})
	}
}

func TestMalformed(t *testing.T) {
	v := mustBundle(t)
	for i, x := range corpus.Malformed {
		r := v.Validate([]byte(x), DirRequest)
		require.Len(t, r.Issues, 1, "case %d", i)
		require.Contains(t, r.Issues[0].Reason, "not well-formed", "case %d", i)
	}
}

func TestReasonRedactsSecrets(t *testing.T) {
	v := mustBundle(t)
	r := v.Validate([]byte(corpus.LoginBadPW), DirRequest)
	require.False(t, r.OK())
	var raw bool
	for _, is := range r.Issues {
		require.NotContains(t, is.Reason, corpus.Canary)
		raw = raw || strings.Contains(is.Raw, corpus.Canary)
	}
	require.True(t, raw, "Raw keeps the library message: %+v", r.Issues)
}

func newTestBackend(t *testing.T) (*backend, *atomic.Int32, *sync.Map) {
	t.Helper()
	b, err := newBackend()
	require.NoError(t, err)
	var n atomic.Int32
	msgs := &sync.Map{}
	b.Warn = func(s string) { n.Add(1); msgs.Store(s, true) }
	return b, &n, msgs
}

func TestUnknownNamespaceSkipped(t *testing.T) {
	v := mustBundle(t)
	for name, x := range map[string]string{"ext-only": corpus.UnknownExtRequest, "ext-mixed": corpus.UnknownExtMixed} {
		r := v.Validate([]byte(x), DirRequest)
		require.True(t, r.OK(), "%s: %+v", name, r.Issues)
		require.Equal(t, []string{"urn:example:unknown-1.0"}, r.Skipped, name)
	}
	r := v.Validate([]byte(corpus.UnknownResData), DirResponse)
	require.True(t, r.OK(), "%+v", r.Issues)
	require.Equal(t, []string{"urn:example:unknown-1.0"}, r.Skipped)
}

func TestUnknownNamespaceWarnsOnce(t *testing.T) {
	b, n, _ := newTestBackend(t)
	for i := 0; i < 3; i++ {
		r := b.Validate([]byte(corpus.UnknownExtRequest), DirRequest)
		require.True(t, r.OK())
		r = b.Validate([]byte(corpus.UnknownResData), DirResponse)
		require.True(t, r.OK())
	}
	require.EqualValues(t, 1, n.Load())
}

func TestKnownNamespaceStillStrict(t *testing.T) {
	v := mustBundle(t)
	r := v.Validate([]byte(corpus.FeeBadType), DirRequest)
	require.False(t, r.OK())
	require.Empty(t, r.Skipped)
}

func TestConcurrentValidate(t *testing.T) {
	v := mustBundle(t)
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for _, f := range corpus.Good {
				if !v.Validate([]byte(f.XML), dirOf(f.Dir)).OK() {
					t.Errorf("goroutine %d: %s rejected", i, f.Name)
				}
			}
			if v.Validate([]byte(corpus.Bad[0].XML), DirRequest).OK() {
				t.Errorf("goroutine %d: bad frame accepted", i)
			}
			if !v.Validate([]byte(corpus.UnknownExtMixed), DirRequest).OK() {
				t.Errorf("goroutine %d: unknown ext rejected", i)
			}
		}(i)
	}
	wg.Wait()
}

func TestNoNetwork(t *testing.T) {
	deny := func(_ context.Context, network, addr string) (net.Conn, error) {
		t.Fatalf("network dial %s %s", network, addr)
		return nil, errors.New("network denied")
	}
	oldT := http.DefaultTransport
	oldD := net.DefaultResolver.Dial
	oldPG := net.DefaultResolver.PreferGo
	http.DefaultTransport = &http.Transport{DialContext: deny}
	net.DefaultResolver.PreferGo = true
	net.DefaultResolver.Dial = deny
	t.Cleanup(func() {
		http.DefaultTransport = oldT
		net.DefaultResolver.Dial = oldD
		net.DefaultResolver.PreferGo = oldPG
	})
	b, err := newBackend() // fresh load, not the cached bundle
	require.NoError(t, err)
	for _, f := range corpus.Good {
		require.True(t, b.Validate([]byte(f.XML), dirOf(f.Dir)).OK(), f.Name)
	}
}
