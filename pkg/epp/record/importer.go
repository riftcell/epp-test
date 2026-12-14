package record

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"unicode"

	"github.com/riftcell/epp-test/internal/eppsim/command"
	"github.com/riftcell/epp-test/pkg/epp/frame"
)

// Dir is the direction of an EPP document.
type Dir int

// Document directions.
const (
	DirUnknown Dir = iota
	DirClient
	DirServer
)

// rootKind returns "command", "hello", "response" or "greeting" for an EPP document, "" otherwise.
// It stops after the second start element.
func rootKind(doc []byte) string {
	dec := xml.NewDecoder(bytes.NewReader(doc))
	dec.Strict = true
	n := 0
	for {
		tok, err := dec.Token()
		if err != nil {
			return ""
		}
		se, ok := tok.(xml.StartElement)
		if !ok {
			continue
		}
		n++
		if n == 1 {
			if se.Name.Local != "epp" || se.Name.Space != eppNS {
				return ""
			}
			continue
		}
		switch se.Name.Local {
		case "command", "hello", "response", "greeting":
			return se.Name.Local
		}
		return ""
	}
}

// Direction classifies doc: epp/command and epp/hello are client documents, epp/response and
// epp/greeting are server documents.
func Direction(doc []byte) Dir {
	switch rootKind(doc) {
	case "command", "hello":
		return DirClient
	case "response", "greeting":
		return DirServer
	}
	return DirUnknown
}

// Document is one extracted EPP document with its position in the input.
type Document struct {
	Body   []byte
	Offset int64
	Line   int // 0 for frame input
}

// Diagnostic describes input that could not be used.
type Diagnostic struct {
	Offset int64
	Line   int
	Msg    string
}

// String renders "line N: msg" for text input and "offset N: msg" for frame input.
func (d Diagnostic) String() string {
	if d.Line > 0 {
		return fmt.Sprintf("line %d: %s", d.Line, d.Msg)
	}
	return fmt.Sprintf("offset %d: %s", d.Offset, d.Msg)
}

type countingReader struct {
	r io.Reader
	n int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err //nolint:wrapcheck // transparent reader wrapper
}

// SplitFrames reads RFC 5734 frames until EOF. A truncated or oversize frame yields one
// diagnostic and stops: there is no resynchronisation inside a binary stream.
func SplitFrames(r io.Reader, maxFrame int) ([]Document, []Diagnostic) {
	if maxFrame <= 0 {
		maxFrame = frame.DefaultMaxFrame
	}
	cr := &countingReader{r: r}
	var docs []Document
	for {
		start := cr.n
		body, err := frame.ReadFrameLimit(cr, maxFrame)
		if err != nil {
			if errors.Is(err, io.EOF) && cr.n == start {
				return docs, nil
			}
			return docs, []Diagnostic{{Offset: start, Msg: "frame: " + err.Error()}}
		}
		docs = append(docs, Document{Body: body, Offset: start + 4})
	}
}

var candRe = regexp.MustCompile(`<(?:[A-Za-z_][\w.-]*:)?epp[\s>]`)

const defaultMaxInput = 256 << 20

// SplitXML finds concatenated EPP documents in a text log. strip, if non-nil, is removed from every
// line first (log-line prefixes). Text between documents is ignored. Escaped JSON logs are out of scope.
func SplitXML(r io.Reader, strip *regexp.Regexp, maxInput int64) ([]Document, []Diagnostic, error) {
	if maxInput <= 0 {
		maxInput = defaultMaxInput
	}
	raw, err := io.ReadAll(io.LimitReader(r, maxInput+1))
	if err != nil {
		return nil, nil, fmt.Errorf("record: read input: %w", err)
	}
	if int64(len(raw)) > maxInput {
		return nil, nil, fmt.Errorf("record: input larger than %d bytes", maxInput)
	}
	data := raw
	if strip != nil {
		lines := bytes.Split(raw, []byte("\n"))
		for i, l := range lines {
			lines[i] = strip.ReplaceAll(l, nil)
		}
		data = bytes.Join(lines, []byte("\n"))
	}
	var (
		docs  []Document
		diags []Diagnostic
		pos   int
	)
	lineAt := func(off int) int { return 1 + bytes.Count(data[:off], []byte("\n")) }
	for pos < len(data) {
		loc := candRe.FindIndex(data[pos:])
		if loc == nil {
			break
		}
		cand := pos + loc[0]
		start := declStart(data, cand)
		end, derr := scanDocument(data[start:])
		if derr != nil {
			diags = append(diags, Diagnostic{Offset: int64(start), Line: lineAt(cand), Msg: "garbled document: " + derr.Error()})
			pos = cand + 1
			continue
		}
		docs = append(docs, Document{Body: data[start : start+end], Offset: int64(start), Line: lineAt(start)})
		pos = start + end
	}
	return docs, diags, nil
}

// declStart returns the start of an XML declaration immediately preceding cand (same or previous
// line), or cand.
func declStart(data []byte, cand int) int {
	k := cand
	for k > 0 && unicode.IsSpace(rune(data[k-1])) {
		k--
	}
	if k < 2 || data[k-2] != '?' || data[k-1] != '>' {
		return cand
	}
	i := bytes.LastIndex(data[:k], []byte("<?xml"))
	if i < 0 || bytes.Contains(data[i+1:k], []byte("<")) {
		return cand
	}
	if bytes.Count(data[i:cand], []byte("\n")) > 1 {
		return cand
	}
	return i
}

// scanDocument returns the length of the first complete element tree in data.
func scanDocument(data []byte) (int, error) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.Strict = true
	depth := 0
	for {
		tok, err := dec.Token()
		if err != nil {
			if errors.Is(err, io.EOF) {
				return 0, errors.New("truncated document")
			}
			return 0, err //nolint:wrapcheck // message is reported verbatim in a diagnostic
		}
		switch tok.(type) {
		case xml.StartElement:
			depth++
		case xml.EndElement:
			depth--
			if depth == 0 {
				return int(dec.InputOffset()), nil
			}
		}
	}
}

// ImportOptions configures Import.
type ImportOptions struct {
	Format      string         // "auto" | "frames" | "xml"
	StripPrefix *regexp.Regexp // xml only; applied to each line before scanning
	MaxInput    int64          // xml only; <= 0 = 256 MiB
}

// Import reads a client-side wire log and records every command/response pair through w. Login
// pairs are dropped before redaction, hello/greeting pairs are not stored (greetings feed the
// header ext_uris) and unpaired or garbled input yields diagnostics. The error is only for read
// errors and bad options.
func Import(r io.Reader, opts ImportOptions, w *Writer) ([]Diagnostic, error) {
	format := opts.Format
	if format == "" {
		format = "auto"
	}
	if format != "auto" && format != "frames" && format != "xml" {
		return nil, fmt.Errorf("record: format %q: must be auto, frames or xml", opts.Format)
	}
	br := bufio.NewReader(r)
	if format == "auto" {
		format = sniffFormat(br)
	}
	var (
		docs  []Document
		diags []Diagnostic
	)
	if format == "frames" {
		docs, diags = SplitFrames(br, 0)
	} else {
		var err error
		docs, diags, err = SplitXML(br, opts.StripPrefix, opts.MaxInput)
		if err != nil {
			return nil, err
		}
	}
	return append(diags, pairDocs(docs, w)...), nil
}

// sniffFormat chooses frames when the input starts with a plausible length header followed by XML.
func sniffFormat(br *bufio.Reader) string {
	p, _ := br.Peek(64) //nolint:errcheck // a short peek only means a short input
	if len(p) < 5 {
		return "xml"
	}
	n := binary.BigEndian.Uint32(p[:4])
	if n < 5 || n >= 1<<28 {
		return "xml"
	}
	rest := bytes.TrimLeftFunc(p[4:], unicode.IsSpace)
	if len(rest) > 0 && rest[0] == '<' {
		return "frames"
	}
	return "xml"
}

func (d Document) diag(msg string) Diagnostic {
	return Diagnostic{Offset: d.Offset, Line: d.Line, Msg: msg}
}

func pairDocs(docs []Document, w *Writer) []Diagnostic {
	var (
		diags   []Diagnostic
		pending *Document
		login   bool
	)
	dropPending := func() {
		if pending != nil {
			diags = append(diags, pending.diag("command has no response"))
			pending = nil
		}
	}
	for i := range docs {
		d := docs[i]
		switch rootKind(d.Body) {
		case "hello":
			dropPending()
		case "greeting":
			w.ObserveGreeting(d.Body)
		case "command":
			dropPending()
			pending = &docs[i]
			login = command.Parse(d.Body).Name == "login"
		case "response":
			if pending == nil {
				diags = append(diags, d.diag("response with no command"))
				continue
			}
			req := pending
			pending = nil
			if login {
				w.count("login")
				continue
			}
			if want, got := command.Parse(req.Body).ClTRID, responseClTRID(d.Body); want != "" && got != "" && want != got {
				diags = append(diags, d.diag(fmt.Sprintf("response clTRID differs from command clTRID (command at %s)", where(*req))))
			}
			_ = w.Record(req.Body, d.Body) //nolint:errcheck // write failures are reported once through the writer warn hook
		default:
			diags = append(diags, d.diag("not an EPP command, response or greeting"))
		}
	}
	dropPending()
	return diags
}

func where(d Document) string {
	if d.Line > 0 {
		return fmt.Sprintf("line %d", d.Line)
	}
	return fmt.Sprintf("offset %d", d.Offset)
}

// responseClTRID returns the text of response/trID/clTRID, or "".
func responseClTRID(doc []byte) string {
	dec := xml.NewDecoder(bytes.NewReader(doc))
	dec.Strict = true
	var path []string
	for {
		tok, err := dec.Token()
		if err != nil {
			return ""
		}
		switch t := tok.(type) {
		case xml.StartElement:
			path = append(path, t.Name.Local)
			if strings.Join(path, "/") == "epp/response/trID/clTRID" {
				var s string
				if dec.DecodeElement(&s, &t) != nil {
					return ""
				}
				return strings.TrimSpace(s)
			}
		case xml.EndElement:
			if len(path) > 0 {
				path = path[:len(path)-1]
			}
		}
	}
}
