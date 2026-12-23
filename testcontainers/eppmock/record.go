package eppmock

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"
)

// containerRecordPath is the recording file inside the container. The image creates the
// directory in its writable layer (not a memory mount), so the file survives a container stop.
const containerRecordPath = "/var/lib/epp-mock/rec/recording.yaml"

// RedactLevel selects how much of a recording is redacted (--redact).
type RedactLevel string

// Redaction levels.
const (
	// RedactStrict redacts credentials and personal data (the server default).
	RedactStrict RedactLevel = "strict"
	// RedactNames redacts less than strict; see the server documentation.
	RedactNames RedactLevel = "names"
	// RedactNone stores everything unredacted; the server warns on stderr.
	RedactNone RedactLevel = "none"
)

// ErrRecordingNotEnabled is returned by Recording when the container was started without WithRecord.
var ErrRecordingNotEnabled = errors.New("eppmock: container was started without WithRecord")

type recordConfig struct{ redact RedactLevel }

// RecordOption customises WithRecord.
type RecordOption func(*recordConfig)

// RecordRedact sets the redaction level of the recording (default RedactStrict).
func RecordRedact(l RedactLevel) RecordOption {
	return func(c *recordConfig) { c.redact = l }
}

// WithRecord enables the server's recording self-tap. Redaction is strict unless
// RecordRedact says otherwise; RedactNone stores unredacted data. Fetch the result with
// EPPContainer.Recording. The option needs an image >= 1.4.0, so images older than
// 1.4.0 (for example v1.3.0) return ErrImageTooOld; the default image (v1.5.0) supports it.
func WithRecord(opts ...RecordOption) Option {
	return func(o *options) {
		cfg := recordConfig{redact: RedactStrict}
		for _, f := range opts {
			f(&cfg)
		}
		o.record = true
		o.redact = cfg.redact
		o.require("WithRecord")
	}
}

// Recording ends the container: it stops it so the server can write the recording header,
// then copies the file out; Addr and the admin helpers stop working afterwards. Call it
// last, then CleanupContainer still works. The recording is redacted strictly unless
// RecordRedact chose another level; RedactNone stores unredacted data. A second call returns
// the cached bytes without touching the container; after a failed call a retry is allowed.
func (c *EPPContainer) Recording(ctx context.Context) ([]byte, error) {
	if c == nil || !c.record {
		return nil, ErrRecordingNotEnabled
	}
	c.recMu.Lock()
	defer c.recMu.Unlock()
	if c.recCache != nil {
		return append([]byte{}, c.recCache...), nil
	}
	if c.DockerContainer == nil {
		return nil, errors.New("eppmock: no container")
	}
	timeout := 10 * time.Second
	if err := c.Stop(ctx, &timeout); err != nil {
		return nil, fmt.Errorf("eppmock: stop container for recording: %w", err)
	}
	c.stopped.Store(true)
	rc, err := c.CopyFileFromContainer(ctx, containerRecordPath)
	if err != nil {
		return nil, fmt.Errorf("eppmock: copy recording: %w", err)
	}
	data, err := io.ReadAll(rc)
	if cerr := rc.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return nil, fmt.Errorf("eppmock: read recording: %w", err)
	}
	if len(data) == 0 {
		return nil, errors.New("eppmock: recording is empty: the server may have been killed before writing the header")
	}
	c.recCache = data
	return append([]byte{}, data...), nil
}
