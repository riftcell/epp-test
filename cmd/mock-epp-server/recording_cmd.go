package main

import (
	"bytes"
	"flag"
	"fmt"
	"io"
	"os"
	"regexp"
	"strconv"

	"github.com/riftcell/epp-test/pkg/epp/record"
)

const recordingUsage = "usage: mock-epp-server recording import [--format auto|frames|xml|pcap] [--redact strict|names|none] [--strip-prefix REGEXP] [--port N]... [--force] -o <out.yaml> <in|->\n       mock-epp-server recording lint <file>"

// runRecording implements `mock-epp-server recording import|lint`.
// Exit codes: 0 ok, 1 failure or findings, 2 usage error.
func runRecording(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		emit(stderr, "%s\n", recordingUsage)
		return 2
	}
	switch args[0] {
	case "import":
		return runRecordingImport(args[1:], stdin, stdout, stderr)
	case "lint":
		return runRecordingLint(args[1:], stdout, stderr)
	}
	emit(stderr, "%s\n", recordingUsage)
	return 2
}

// portList is a repeatable --port flag.
type portList []uint16

func (p *portList) String() string { return fmt.Sprint([]uint16(*p)) }

func (p *portList) Set(s string) error {
	n, err := strconv.ParseUint(s, 10, 16)
	if err != nil || n == 0 {
		return fmt.Errorf("invalid port %q", s)
	}
	*p = append(*p, uint16(n))
	return nil
}

func runRecordingImport(args []string, stdin io.Reader, _, stderr io.Writer) int {
	fs := flag.NewFlagSet("recording import", flag.ContinueOnError)
	fs.SetOutput(stderr)
	format := fs.String("format", "auto", "input format: auto, frames, xml or pcap")
	redact := fs.String("redact", "strict", "redaction level: strict, names or none")
	prefix := fs.String("strip-prefix", "", "regexp removed from every line of an xml log")
	var ports portList
	fs.Var(&ports, "port", "restrict pcap import to TCP flows with this port on either endpoint (repeatable)")
	force := fs.Bool("force", false, "replace an existing output file")
	out := fs.String("o", "", "output recording file")
	if err := fs.Parse(args); err != nil {
		emit(stderr, "%s\n", recordingUsage)
		return 2
	}
	bad := false
	usage := func(format string, a ...any) {
		emit(stderr, "error: "+format+"\n", a...)
		bad = true
	}
	lvl, err := record.ParseLevel(*redact)
	if err != nil {
		usage("%v", err)
	}
	switch *format {
	case "auto", "frames", "xml", "pcap":
	default:
		usage("format %q: must be auto, frames, xml or pcap", *format)
	}
	if len(ports) > 0 && (*format == "frames" || *format == "xml") {
		usage("--port is only valid with --format pcap or auto")
	}
	var strip *regexp.Regexp
	if *prefix != "" {
		if strip, err = regexp.Compile(*prefix); err != nil {
			usage("strip-prefix: %v", err)
		}
	}
	if *out == "" {
		usage("-o <out.yaml> is required")
	}
	if fs.NArg() != 1 {
		usage("exactly one input file (or -) is required")
	}
	if bad {
		emit(stderr, "%s\n", recordingUsage)
		return 2
	}

	in := stdin
	if name := fs.Arg(0); name != "-" {
		f, err := os.Open(name) //nolint:gosec // operator-supplied path
		if err != nil {
			emit(stderr, "error: %v\n", err)
			return 1
		}
		defer func() { _ = f.Close() }() //nolint:errcheck // read-only handle
		in = f
	}
	if lvl == record.LevelNone {
		emit(stderr, "WARNING: --redact=none: the output file contains UNREDACTED credentials and personal data and must never be committed or shared.\n")
	}
	var buf bytes.Buffer
	w, err := record.NewWriter(&buf, record.Options{
		Level: lvl, Source: record.SourceImport, Tool: "mock-epp-server recording import",
		Warn: func(s string) { emit(stderr, "warning: %s\n", s) },
	})
	if err != nil {
		emit(stderr, "error: %v\n", err)
		return 2
	}
	var rep record.PcapReport
	diags, err := record.Import(in, record.ImportOptions{Format: *format, StripPrefix: strip, Ports: []uint16(ports), Report: &rep}, w)
	for _, d := range diags {
		emit(stderr, "diagnostic: %s\n", d)
	}
	for i, f := range rep.Flows {
		emit(stderr, "flow %d: %s: %s, %d exchanges\n", i+1, f.Endpoints, f.Status, f.Exchanges)
	}
	if rep.SnaplenHint {
		emit(stderr, "note: capture truncated by snaplen; re-capture with -s 0\n")
	}
	if err != nil {
		emit(stderr, "error: %v\n", err)
		return 1
	}
	if err := w.Finish(); err != nil {
		emit(stderr, "error: %v\n", err)
		return 1
	}
	st := w.Stats()
	if st.Recorded == 0 {
		emit(stderr, "error: no exchanges imported\n")
		return 1
	}
	if err := record.WriteFileAtomic(*out, buf.Bytes(), *force); err != nil {
		emit(stderr, "error: %v\n", err)
		return 1
	}
	emit(stderr, "imported %d exchanges, dropped %d login, skipped %d (unpaired/garbled), %d redaction failures\n",
		st.Recorded, st.DroppedLogin, len(diags), st.RedactFailed)
	return 0
}

func runRecordingLint(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("recording lint", flag.ContinueOnError)
	fs.SetOutput(stderr)
	if err := fs.Parse(args); err != nil || fs.NArg() != 1 {
		emit(stderr, "%s\n", recordingUsage)
		return 2
	}
	path := fs.Arg(0)
	rec, err := record.LoadFile(path)
	if err != nil {
		emit(stderr, "error: %v\n", err)
		return 1
	}
	findings := record.Lint(rec)
	if len(findings) == 0 {
		emit(stdout, "%s: ok (%d exchanges, redaction=%s)\n", path, len(rec.Exchanges), rec.Redaction)
		return 0
	}
	for _, f := range findings {
		emit(stderr, "error: %s\n", f)
	}
	if len(findings) == 1 {
		emit(stderr, "1 finding\n")
	} else {
		emit(stderr, "%d findings\n", len(findings))
	}
	return 1
}
