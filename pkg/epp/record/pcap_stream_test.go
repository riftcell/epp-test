//go:build unit

package record

import (
	"bytes"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/epp/frame"
)

const (
	prefixedHello = `<e:epp xmlns:e="urn:ietf:params:xml:ns:epp-1.0"><e:hello/></e:epp>`
	bomHello      = "\xef\xbb\xbf" + helloDoc
)

var tsBase = time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)

func oneFrame(t *testing.T, doc string) []byte {
	t.Helper()
	return framesOf(t, []string{doc})
}

func TestFrameScannerTwoFrames(t *testing.T) {
	f1, f2 := oneFrame(t, helloDoc), oneFrame(t, greetingDoc)
	s := newFrameScanner(1<<16, 100)
	docs, diags := s.Feed(append(append([]byte{}, f1...), f2...), tsBase, false)
	require.Len(t, docs, 2)
	assert.Empty(t, diags)
	assert.Equal(t, helloDoc, string(docs[0].Body))
	assert.Equal(t, int64(4), docs[0].Offset)
	assert.Equal(t, int64(len(f1)+4), docs[1].Offset)
	assert.Equal(t, tsBase, docs[1].Time)
	assert.Empty(t, s.Finish())
}

func TestFrameScannerSplitFeeds(t *testing.T) {
	f := oneFrame(t, helloDoc)
	s := newFrameScanner(1<<16, 100)
	var docs []Document
	d, diags := s.Feed(f[:2], tsBase, false)
	docs = append(docs, d...)
	assert.Empty(t, diags)
	d, _ = s.Feed(f[2:10], tsBase.Add(time.Second), false)
	docs = append(docs, d...)
	d, _ = s.Feed(f[10:], tsBase.Add(2*time.Second), false)
	docs = append(docs, d...)
	require.Len(t, docs, 1)
	assert.Equal(t, tsBase, docs[0].Time)

	s = newFrameScanner(1<<16, 100)
	docs = nil
	for i := range f {
		d, dg := s.Feed(f[i:i+1], tsBase.Add(time.Duration(i)), false)
		assert.Empty(t, dg)
		docs = append(docs, d...)
	}
	require.Len(t, docs, 1)
	assert.Equal(t, tsBase, docs[0].Time)
}

func TestFrameScannerGap(t *testing.T) {
	f1, f2, f3 := oneFrame(t, helloDoc), oneFrame(t, greetingDoc), oneFrame(t, helloDoc)
	s := newFrameScanner(1<<16, 100)
	docs, _ := s.Feed(f1, tsBase, false)
	require.Len(t, docs, 1)
	d, diags := s.Feed(f2[:5], tsBase, false)
	assert.Empty(t, d)
	assert.Empty(t, diags)
	d, diags = s.Feed(append(append([]byte{}, f2[20:]...), f3...), tsBase, true)
	require.Len(t, d, 1)
	require.Len(t, diags, 1)
	assert.Contains(t, diags[0].Msg, "gap")
	assert.NotContains(t, diags[0].Msg, "epp")
}

func TestFrameScannerGarbagePrefix(t *testing.T) {
	garbage := bytes.Repeat([]byte{0xFF}, 50)
	data := append(append(garbage, oneFrame(t, helloDoc)...), oneFrame(t, greetingDoc)...)
	s := newFrameScanner(1<<16, 100)
	docs, diags := s.Feed(data, tsBase, false)
	require.Len(t, docs, 2)
	assert.Len(t, diags, 1)
}

func TestFrameScannerOversizeResync(t *testing.T) {
	var hdr [4]byte
	hdr[0], hdr[1], hdr[2], hdr[3] = 0x7f, 0xff, 0xff, 0xff
	s := newFrameScanner(4096, 100)
	data := append(hdr[:], []byte("hello")...)
	data = append(data, oneFrame(t, helloDoc)...)
	docs, diags := s.Feed(data, tsBase, false)
	require.Len(t, docs, 1)
	assert.Len(t, diags, 1)
	assert.LessOrEqual(t, s.Buffered(), 4096+4+len(data))
}

func TestFrameScannerPrefixRules(t *testing.T) {
	for _, ok := range []string{prefixedHello, bomHello} {
		s := newFrameScanner(1<<16, 10)
		docs, diags := s.Feed(oneFrame(t, ok), tsBase, false)
		assert.Len(t, docs, 1, ok)
		assert.Empty(t, diags)
	}
	for _, bad := range []string{"hello world", "<1abcdef", "<>abcdefg"} {
		s := newFrameScanner(1<<16, 10)
		docs, diags := s.Feed(oneFrame(t, bad), tsBase, false)
		assert.Empty(t, docs, bad)
		assert.NotEmpty(t, diags, bad)
	}
}

func TestFrameScannerEarlyPrefixReject(t *testing.T) {
	var b bytes.Buffer
	b.Write([]byte{0x00, 0x10, 0x00, 0x00})
	b.WriteString("hello")
	b.Write(oneFrame(t, helloDoc))
	s := newFrameScanner(1<<20, 10)
	docs, _ := s.Feed(b.Bytes(), tsBase, false)
	require.Len(t, docs, 1)
}

func TestFrameScannerNonEPPRoot(t *testing.T) {
	var b bytes.Buffer
	require.NoError(t, frame.WriteFrame(&b, []byte(`<?xml version="1.0"?><foo/>`)))
	b.Write(oneFrame(t, helloDoc))
	s := newFrameScanner(1<<16, 10)
	docs, diags := s.Feed(b.Bytes(), tsBase, false)
	require.Len(t, docs, 1)
	assert.Len(t, diags, 1)
}

func TestFrameScannerFinish(t *testing.T) {
	f := oneFrame(t, helloDoc)
	s := newFrameScanner(1<<16, 10)
	_, _ = s.Feed(f[:len(f)-3], tsBase, false)
	diags := s.Finish()
	require.Len(t, diags, 1)
	assert.Contains(t, diags[0].Msg, "incomplete frame")
}

func TestFrameScannerLimits(t *testing.T) {
	f := oneFrame(t, helloDoc)
	s := newFrameScanner(1<<16, 2)
	docs, diags := s.Feed(bytes.Repeat(f, 5), tsBase, false)
	assert.Len(t, docs, 2)
	require.Len(t, diags, 1)
	assert.Contains(t, diags[0].Msg, "document limit reached")
	assert.Zero(t, s.Buffered())
	d, dg := s.Feed(f, tsBase, false)
	assert.Empty(t, d)
	assert.Empty(t, dg)

	s = newFrameScanner(1<<16, 10)
	_, diags = s.Feed(bytes.Repeat([]byte{0xFF}, 64<<10), tsBase, false)
	assert.LessOrEqual(t, len(diags), 2)
}

func TestLooksLikeTLS(t *testing.T) {
	yes := [][]byte{
		{0x16, 0x03, 0x01, 0x02, 0x00, 0x01},
		{0x16, 0x03, 0x03, 0x00, 0x3a, 0x02},
		{0x16, 0x03, 0x01, 0x00, 0x10},
		{0x17, 0x03, 0x03, 0x00, 0x20},
		{0x15, 0x03, 0x03, 0x00, 0x02},
	}
	for _, b := range yes {
		assert.True(t, looksLikeTLS(b), "%x", b)
	}
	no := [][]byte{
		{0x00, 0x00, 0x01, 0x2c, 0x3c, 0x3f, 0x78, 0x6d, 0x6c},
		{0x16, 0x03, 0x01, 0x02},
		{0x16, 0x03, 0x09, 0x02, 0x00, 0x01},
		{0x16, 0x03, 0x03, 0x48, 0x01, 0x01},
	}
	for _, b := range no {
		assert.False(t, looksLikeTLS(b), "%x", b)
	}
}

func FuzzPcapFrames(f *testing.F) {
	var b bytes.Buffer
	_ = frame.WriteFrame(&b, []byte(helloDoc))
	valid := b.Bytes()
	f.Add(valid)
	f.Add(append([]byte{3}, valid...))
	f.Add([]byte{0x16, 0x03, 0x01, 0x02, 0x00, 0x01, 0x00})
	f.Add(bytes.Repeat([]byte{0xFF}, 64))
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) == 0 {
			return
		}
		chunk := int(data[0])%64 + 1
		s := newFrameScanner(4096, 64)
		for i := 1; i < len(data); i += chunk {
			end := min(i+chunk, len(data))
			docs, _ := s.Feed(data[i:end], tsBase, false)
			for _, d := range docs {
				if Direction(d.Body) == DirUnknown {
					t.Fatalf("unknown direction document emitted")
				}
			}
			if s.Buffered() > 4096+4+64 {
				t.Fatalf("buffered %d", s.Buffered())
			}
		}
		_ = s.Finish()
	})
}
