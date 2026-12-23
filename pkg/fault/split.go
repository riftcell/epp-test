package fault

import (
	"fmt"
	"io"
	"time"
)

// SplitWrite writes buf to w in pieces of s.Bytes, sleeping s.Delay between pieces (not after
// the last). Pass the whole assembled frame so a piece can straddle header and body.
func SplitWrite(w io.Writer, buf []byte, s SplitSpec) error {
	return SplitWriteFunc(w, buf, s, nil)
}

// SplitWriteFunc is SplitWrite with a hook run before each piece (for example to re-arm a
// write deadline).
func SplitWriteFunc(w io.Writer, buf []byte, s SplitSpec, beforeEach func() error) error {
	size := s.Bytes
	if size < 1 {
		size = len(buf)
	}
	for off := 0; off < len(buf); off += size {
		end := min(off+size, len(buf))
		if beforeEach != nil {
			if err := beforeEach(); err != nil {
				return err
			}
		}
		if _, err := w.Write(buf[off:end]); err != nil {
			return fmt.Errorf("split write: %w", err)
		}
		if s.Delay > 0 && end < len(buf) {
			time.Sleep(s.Delay)
		}
	}
	return nil
}

// SplitSpec returns the split_writes setting when configured and the current login is covered.
func (e *FaultEngine) SplitSpec() (SplitSpec, bool) {
	if !e.profile.splitSet || !e.loginMatches(e.profile.Logins) {
		return SplitSpec{}, false
	}
	return e.profile.split, true
}
