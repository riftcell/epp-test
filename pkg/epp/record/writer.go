package record

import (
	"fmt"
	"io"
	"log"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"
)

// Options configures a Writer.
type Options struct {
	Level   Level
	Source  string
	Tool    string
	Started time.Time
	Warn    func(string)
}

// Stats counts what the writer did.
type Stats struct{ Recorded, DroppedLogin, Skipped, RedactFailed int }

// Writer streams a recording: header once (lazily), then one exchange per Append.
type Writer struct {
	mu         sync.Mutex
	out        io.Writer
	hdr        Header
	headerDone bool
	seq        int
	err        error
	stats      Stats
	warn       func(string)
	red        *Redactor
}

// NewWriter validates opts and returns a Writer.
func NewWriter(out io.Writer, opts Options) (*Writer, error) {
	level, err := ParseLevel(string(opts.Level))
	if err != nil {
		return nil, err
	}
	if !validSource(opts.Source) {
		return nil, fmt.Errorf("record: source %q: must be import, mock-tap, adapter-tap or proxy", opts.Source)
	}
	started := opts.Started
	if started.IsZero() {
		started = time.Now()
	}
	tool := opts.Tool
	if tool == "" {
		tool = "mock-epp-server"
	}
	var classes []string
	switch level {
	case LevelStrict:
		classes = []string{"secrets", "contact-pii", "contact-id", "clid"}
	case LevelNames:
		classes = []string{"secrets", "contact-pii", "contact-id", "clid", "names"}
	case LevelNone:
	}
	warn := opts.Warn
	if warn == nil {
		warn = func(s string) { log.Print(s) }
	}
	return &Writer{
		out:  out,
		warn: warn,
		red:  NewRedactor(level, warn),
		hdr: Header{
			Version:       Version,
			Started:       started.UTC().Truncate(time.Second).Format(time.RFC3339),
			Source:        opts.Source,
			Tool:          tool,
			Redacted:      level != LevelNone,
			Redaction:     level,
			Pseudonymised: classes,
		},
	}, nil
}

// SetExtURIs records the extension URIs; only effective before the header is written.
func (w *Writer) SetExtURIs(uris []string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.headerDone {
		w.hdr.ExtURIs = append([]string(nil), uris...)
	}
}

// Header returns a copy of the header.
func (w *Writer) Header() Header {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.hdr
}

// Stats returns a copy of the counters.
func (w *Writer) Stats() Stats {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.stats
}

// count bumps a named counter (used by the redaction layer).
func (w *Writer) count(kind string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	switch kind {
	case "login":
		w.stats.DroppedLogin++
	case "skipped":
		w.stats.Skipped++
	case "redact", "redact-failed":
		w.stats.RedactFailed++
	}
}

// normalizeEOL converts CRLF to LF.
// Assumption A-04 (RESEARCH open question 6): CRLF -> LF; XML end-of-line handling makes this equivalent; isolated here so it is cheap to change.
func normalizeEOL(s string) string { return strings.ReplaceAll(s, "\r\n", "\n") }

func (w *Writer) fail(err error) error {
	w.err = err
	w.warn(fmt.Sprintf("record: write failed, recording disabled: %v", err))
	return err
}

// writeHeader writes the header and the exchanges key; empty selects the empty-list form.
func (w *Writer) writeHeader(empty bool) error {
	b, err := yaml.Marshal(w.hdr)
	if err != nil {
		return w.fail(err)
	}
	tail := "exchanges:\n"
	if empty {
		tail = "exchanges: []\n"
	}
	w.headerDone = true
	if _, err := w.out.Write(append(b, tail...)); err != nil {
		return w.fail(err)
	}
	return nil
}

// Append assigns the next Seq and writes the exchange. After a write failure it is a no-op.
func (w *Writer) Append(ex Exchange) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.appendLocked(ex)
}

func (w *Writer) appendLocked(ex Exchange) error {
	if w.err != nil {
		return nil //nolint:nilerr // after a write failure recording is disabled; the first error was already reported
	}
	if !w.headerDone {
		if err := w.writeHeader(false); err != nil {
			return err
		}
	}
	ex.Seq = w.seq + 1
	ex.Request = normalizeEOL(ex.Request)
	ex.Response = normalizeEOL(ex.Response)
	b, err := yaml.Marshal([]Exchange{ex})
	if err != nil {
		return w.fail(err)
	}
	if _, err := w.out.Write(b); err != nil {
		return w.fail(err)
	}
	w.seq++
	w.stats.Recorded++
	return nil
}

// Finish writes the header if nothing was appended. It does not close out.
func (w *Writer) Finish() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.err != nil || w.headerDone {
		return nil
	}
	return w.writeHeader(true)
}
