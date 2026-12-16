//go:build unit

package record

import (
	"bytes"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/epp/frame"
)

const (
	helloDoc    = `<?xml version="1.0" encoding="UTF-8"?><epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><hello/></epp>`
	greetingDoc = `<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><greeting><svID>x</svID><svcMenu><version>1.0</version><lang>en</lang><objURI>urn:ietf:params:xml:ns:domain-1.0</objURI><svcExtension><extURI>urn:ietf:params:xml:ns:secDNS-1.1</extURI></svcExtension></svcMenu></greeting></epp>`
)

func newImportWriter(t *testing.T, buf *bytes.Buffer, level Level) *Writer {
	t.Helper()
	w, err := NewWriter(buf, Options{Level: level, Source: SourceImport, Started: time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC), Warn: func(string) {}})
	require.NoError(t, err)
	return w
}

func sessionDocs() []string {
	docs := []string{helloDoc, greetingDoc}
	for _, p := range canarySession() {
		docs = append(docs, p.req, p.resp)
	}
	return docs
}

func framesOf(t *testing.T, docs []string) []byte {
	t.Helper()
	var b bytes.Buffer
	for _, d := range docs {
		require.NoError(t, frame.WriteFrame(&b, []byte(d)))
	}
	return b.Bytes()
}

func TestDirection(t *testing.T) {
	cases := map[string]Dir{
		`<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><command><poll op="req"/></command></epp>`: DirClient,
		`<e:epp xmlns:e="urn:ietf:params:xml:ns:epp-1.0"><e:hello/></e:epp>`:                    DirClient,
		`<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><response/></epp>`:                         DirServer,
		`<e:epp xmlns:e="urn:ietf:params:xml:ns:epp-1.0"><e:greeting/></e:epp>`:                 DirServer,
		`<epp xmlns="urn:other"><command/></epp>`:                                               DirUnknown,
		`garbage`: DirUnknown,
		`<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><other/></epp>`: DirUnknown,
	}
	for in, want := range cases {
		assert.Equal(t, want, Direction([]byte(in)), in)
	}
}

func TestSplitFrames(t *testing.T) {
	data := framesOf(t, []string{"<a/>", "<bb/>"})
	docs, diags := SplitFrames(bytes.NewReader(data), 0)
	require.Empty(t, diags)
	require.Len(t, docs, 2)
	assert.Equal(t, "<a/>", string(docs[0].Body))
	assert.Equal(t, int64(4), docs[0].Offset)
	assert.Equal(t, int64(12), docs[1].Offset)

	docs, diags = SplitFrames(bytes.NewReader(data[:len(data)-2]), 0)
	assert.Len(t, docs, 1)
	require.Len(t, diags, 1)
	assert.Contains(t, diags[0].String(), "offset 8: ")

	docs, diags = SplitFrames(bytes.NewReader(data), 3)
	assert.Empty(t, docs)
	require.Len(t, diags, 1)
	assert.Equal(t, int64(0), diags[0].Offset)
}

func TestSplitXML(t *testing.T) {
	log := "2026-12-12 10:00:00 INFO >> " + `<?xml version="1.0"?><epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><hello/></epp>` + "\nnoise line\n" +
		"2026-12-12 10:00:01 INFO << <epp xmlns=\"urn:ietf:params:xml:ns:epp-1.0\"><greeting/></epp>\n"
	docs, diags, err := SplitXML(strings.NewReader(log), nil, 0)
	require.NoError(t, err)
	require.Empty(t, diags)
	require.Len(t, docs, 2)
	assert.True(t, strings.HasPrefix(string(docs[0].Body), "<?xml"), "declaration included")
	assert.Equal(t, 1, docs[0].Line)
	assert.Equal(t, 3, docs[1].Line)

	strip := regexp.MustCompile(`^\S+ \S+ \w+ (>>|<<) `)
	multi := "2026-12-12 10:00:00 INFO >> <epp xmlns=\"urn:ietf:params:xml:ns:epp-1.0\">\n2026-12-12 10:00:00 INFO >> <hello/>\n2026-12-12 10:00:00 INFO >> </epp>\n"
	docs, diags, err = SplitXML(strings.NewReader(multi), strip, 0)
	require.NoError(t, err)
	require.Empty(t, diags)
	require.Len(t, docs, 1)
	assert.Equal(t, 1, docs[0].Line)
	assert.Equal(t, DirClient, Direction(docs[0].Body))
}

func TestSplitXMLTruncatedResumes(t *testing.T) {
	log := "<epp xmlns=\"urn:ietf:params:xml:ns:epp-1.0\"><hello/>\nlost\n<epp xmlns=\"urn:ietf:params:xml:ns:epp-1.0\"><hello/></epp>\n"
	docs, diags, err := SplitXML(strings.NewReader(log), nil, 0)
	require.NoError(t, err)
	require.NotEmpty(t, diags)
	assert.Contains(t, diags[0].String(), "line 1: ")
	require.NotEmpty(t, docs)
}

func TestSplitXMLTooLarge(t *testing.T) {
	_, _, err := SplitXML(strings.NewReader(strings.Repeat("x", 100)), nil, 10)
	assert.ErrorContains(t, err, "larger than")
}

func TestImportFramesCanary(t *testing.T) {
	var buf bytes.Buffer
	w := newImportWriter(t, &buf, LevelStrict)
	diags, err := Import(bytes.NewReader(framesOf(t, sessionDocs())), ImportOptions{}, w)
	require.NoError(t, err)
	onlyTRIDDiags(t, diags)
	require.NoError(t, w.Finish())
	assertCanaryClean(t, buf.Bytes(), w)
}

func TestImportXMLCanary(t *testing.T) {
	var buf bytes.Buffer
	w := newImportWriter(t, &buf, LevelStrict)
	var log strings.Builder
	for _, d := range sessionDocs() {
		log.WriteString("2026-12-12 10:00:00 INFO >> " + d + "\n")
	}
	diags, err := Import(strings.NewReader(log.String()), ImportOptions{Format: "xml"}, w)
	require.NoError(t, err)
	onlyTRIDDiags(t, diags)
	require.NoError(t, w.Finish())
	assertCanaryClean(t, buf.Bytes(), w)
}

// The canary corpus pairs responses with unrelated clTRIDs; that is reported but still paired.
func onlyTRIDDiags(t *testing.T, diags []Diagnostic) {
	t.Helper()
	for _, d := range diags {
		assert.Contains(t, d.Msg, "clTRID")
	}
}

func assertCanaryClean(t *testing.T, out []byte, w *Writer) {
	t.Helper()
	for _, c := range canaryStrict {
		assert.False(t, bytes.Contains(out, []byte(c)), "leaked %q", c)
	}
	st := w.Stats()
	assert.Equal(t, 1, st.DroppedLogin)
	assert.Equal(t, len(canarySession())-1, st.Recorded)
	assert.Contains(t, string(out), "secDNS-1.1", "greeting feeds ext_uris")
	rec, err := Parse("imp", out)
	require.NoError(t, err)
	assert.Empty(t, Lint(rec))
}

func TestImportPairing(t *testing.T) {
	cmd := func(id string) string {
		return `<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><command><poll op="req"/><clTRID>` + id + `</clTRID></command></epp>`
	}
	resp := func(id string) string {
		return `<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><response><result code="1300"><msg>none</msg></result><trID><clTRID>` + id + `</clTRID><svTRID>s</svTRID></trID></response></epp>`
	}
	loginFail := `<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><response><result code="2200"><msg>bad</msg></result><trID><clTRID>l1</clTRID><svTRID>s</svTRID></trID></response></epp>`
	run := func(docs ...string) ([]Diagnostic, Stats) {
		var buf bytes.Buffer
		w := newImportWriter(t, &buf, LevelStrict)
		diags, err := Import(bytes.NewReader(framesOf(t, docs)), ImportOptions{Format: "frames"}, w)
		require.NoError(t, err)
		return diags, w.Stats()
	}
	d, st := run(helloDoc, greetingDoc, canaryLoginReq, loginFail)
	assert.Empty(t, d)
	assert.Equal(t, Stats{DroppedLogin: 1}, st)

	d, st = run(resp("a"))
	require.Len(t, d, 1)
	assert.Contains(t, d[0].Msg, "response with no command")
	assert.Equal(t, 0, st.Recorded)

	d, st = run(cmd("a"), cmd("b"), resp("b"))
	require.Len(t, d, 1)
	assert.Contains(t, d[0].Msg, "command has no response")
	assert.Equal(t, 1, st.Recorded)

	d, _ = run(cmd("a"))
	require.Len(t, d, 1)
	assert.Contains(t, d[0].Msg, "command has no response")

	d, st = run(cmd("a"), resp("zzz"))
	require.Len(t, d, 1)
	assert.Contains(t, d[0].Msg, "clTRID")
	assert.Equal(t, 1, st.Recorded)
}

func TestImportAutoAndBadFormat(t *testing.T) {
	var buf bytes.Buffer
	w := newImportWriter(t, &buf, LevelStrict)
	_, err := Import(strings.NewReader(""), ImportOptions{Format: "bogus"}, w)
	assert.Error(t, err)
	diags, err := Import(strings.NewReader(""), ImportOptions{}, w)
	require.NoError(t, err)
	assert.Empty(t, diags)
	// text starting with <epp must not be mistaken for a frame header
	diags, err = Import(strings.NewReader(`<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><hello/></epp>`), ImportOptions{}, w)
	require.NoError(t, err)
	assert.Empty(t, diags)
}

func pairTestDocs() []Document {
	cmd := func(id string) string {
		return `<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><command><poll op="req"/><clTRID>` + id + `</clTRID></command></epp>`
	}
	resp := func(id string) string {
		return `<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><response><result code="1300"><msg>none</msg></result><trID><clTRID>` + id + `</clTRID><svTRID>s</svTRID></trID></response></epp>`
	}
	loginFail := `<epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><response><result code="2200"><msg>bad</msg></result><trID><clTRID>l1</clTRID><svTRID>s</svTRID></trID></response></epp>`
	t0 := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	var docs []Document
	for i, s := range []string{helloDoc, greetingDoc, canaryLoginReq, loginFail, cmd("a"), resp("a"), resp("orphan"), cmd("b"), resp("zzz"), cmd("c")} {
		docs = append(docs, Document{Body: []byte(s), Offset: int64(i), Time: t0.Add(time.Duration(i) * time.Second)})
	}
	return docs
}

func TestPairOnlyMatchesPairDocs(t *testing.T) {
	docs := pairTestDocs()
	items, diags := pairOnly(docs)
	require.Len(t, items, 4)
	assert.Equal(t, []pairKind{pairGreeting, pairLogin, pairExchange, pairExchange}, []pairKind{items[0].kind, items[1].kind, items[2].kind, items[3].kind})

	var b1, b2 bytes.Buffer
	w1 := newImportWriter(t, &b1, LevelStrict)
	d1 := pairDocs(docs, w1)
	w2 := newImportWriter(t, &b2, LevelStrict)
	applyPairs(items, w2)
	assert.Equal(t, diags, d1)
	assert.Equal(t, w1.Stats(), w2.Stats())
	assert.Equal(t, b1.String(), b2.String())
}

func TestPairOnlyIsPure(t *testing.T) {
	docs := pairTestDocs()
	items, _ := pairOnly(docs)
	require.Len(t, items, 4)
	assert.Equal(t, docs[4].Time, items[2].when())
	assert.Equal(t, docs[1].Time, items[0].when())
}

func TestPairOnlyClTRIDMismatch(t *testing.T) {
	items, diags := pairOnly(pairTestDocs())
	var found bool
	for _, d := range diags {
		if strings.Contains(d.Msg, "response clTRID differs from command clTRID (command at offset 7)") {
			found = true
		}
	}
	assert.True(t, found, "%v", diags)
	assert.Equal(t, pairExchange, items[3].kind)
}
