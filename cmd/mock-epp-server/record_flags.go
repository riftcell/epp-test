package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"time"

	"github.com/riftcell/epp-test/pkg/epp/record"
)

const (
	envRecord = "EPP_MOCK_RECORD"
	envRedact = "EPP_MOCK_REDACT"
)

// openRecorder opens the self-tap recording (D-18) as a fresh 0600 file. The returned finish func completes the
// document, closes the file and returns the stats line for the shutdown log.
func openRecorder(path, level string, started time.Time, stderr io.Writer) (*record.Writer, func() (string, error), error) {
	return openRecorderSource(path, level, record.SourceMockTap, started, stderr)
}

// openProxyRecorder opens the recording-proxy recording (Source proxy; started is the real wall clock).
func openProxyRecorder(path, level string, started time.Time, stderr io.Writer) (*record.Writer, func() (string, error), error) {
	return openRecorderSource(path, level, record.SourceProxy, started, stderr)
}

func openRecorderSource(path, level, source string, started time.Time, stderr io.Writer) (*record.Writer, func() (string, error), error) {
	if path == "" {
		return nil, nil, nil
	}
	lvl, err := record.ParseLevel(level)
	if err != nil {
		return nil, nil, fmt.Errorf("--redact: %w", err)
	}
	f, err := record.CreateFile(path, false)
	if err != nil {
		return nil, nil, fmt.Errorf("record: %w", err)
	}
	if lvl == record.LevelNone {
		fmt.Fprintf(stderr, "WARNING: --redact=none: %s will contain UNREDACTED credentials and personal data. Use it only for local debugging and never commit it.\n", path) //nolint:errcheck // best-effort warning
	}
	w, err := record.NewWriter(f, record.Options{
		Level: lvl, Source: source, Tool: "mock-epp-server", Started: started,
		Warn: func(m string) { log.Printf("mock-epp-server: %s", m) },
	})
	if err != nil {
		_ = f.Close() //nolint:errcheck // already failing
		return nil, nil, fmt.Errorf("record: %w", err)
	}
	finish := func() (string, error) {
		ferr := w.Finish()
		cerr := f.Close()
		st := w.Stats()
		line := fmt.Sprintf("record=%s (%d exchanges, %d login dropped, %d skipped, %d redaction failures)",
			path, st.Recorded, st.DroppedLogin, st.Skipped, st.RedactFailed)
		if ferr != nil {
			return line, fmt.Errorf("record: finish: %w", ferr)
		}
		if cerr != nil {
			return line, fmt.Errorf("record: close: %w", cerr)
		}
		return line, nil
	}
	return w, finish, nil
}

// discardRecorder closes and removes a recording created by openRecorder/openProxyRecorder. Use it only when startup
// fails before serving, so a rerun without --force does not hit "file exists". Never call it on a normal shutdown,
// where the recording is the product. No-op when recording is off.
func discardRecorder(path string, finish func() (string, error)) {
	if path == "" || finish == nil {
		return
	}
	_, _ = finish() //nolint:errcheck // discarding; only closes the file
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		log.Printf("mock-epp-server: remove %s: %v", path, err)
	}
}
