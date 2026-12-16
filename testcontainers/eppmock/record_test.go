package eppmock

import (
	"bytes"
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

func TestWithRecordArgs(t *testing.T) {
	got := build(WithRecord()).eppArgs()
	want := []string{"-record", containerRecordPath, "-redact", "strict"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v want %v", got, want)
	}
	got = build(WithRecord(RecordRedact(RedactNames))).eppArgs()
	if got[3] != "names" {
		t.Errorf("redact = %q", got[3])
	}
}

func TestWithRecordUnknownRedact(t *testing.T) {
	_, err := RunEPP(context.Background(), WithRecord(RecordRedact("bogus")))
	if err == nil || !strings.Contains(err.Error(), "unknown redact level") {
		t.Errorf("err = %v", err)
	}
}

func TestWithRecordConflicts(t *testing.T) {
	_, err := RunEPP(context.Background(), WithEnv(map[string]string{"EPP_MOCK_REDACT": "none"}), WithRecord())
	if !errors.Is(err, ErrArgConflict) || !strings.Contains(err.Error(), "EPP_MOCK_REDACT (WithEnv)") || !strings.Contains(err.Error(), "WithRecord") {
		t.Errorf("env conflict: %v", err)
	}
	_, err = RunEPP(context.Background(), WithArgs("-record", "/x"), WithRecord())
	if !errors.Is(err, ErrArgConflict) {
		t.Errorf("args conflict: %v", err)
	}
}

func TestWithRecordRRIRefused(t *testing.T) {
	_, err := RunRRI(context.Background(), WithRecord())
	if !errors.Is(err, ErrEPPOnly) {
		t.Errorf("err = %v", err)
	}
}

func TestWithRecordGate(t *testing.T) {
	req := build(WithRecord()).requires
	if err := checkImageVersion("img", "1.3.0", req); !errors.Is(err, ErrImageTooOld) {
		t.Errorf("1.3.0: %v", err)
	}
	if err := checkImageVersion("img", "1.4.0-dev+abc", req); err != nil {
		t.Errorf("1.4.0-dev: %v", err)
	}
}

func TestRecordingNotEnabled(t *testing.T) {
	c := &EPPContainer{}
	if _, err := c.Recording(context.Background()); !errors.Is(err, ErrRecordingNotEnabled) {
		t.Errorf("err = %v", err)
	}
}

func TestRecordingCached(t *testing.T) {
	c := &EPPContainer{record: true, recCache: []byte("version: 1\n")}
	a, err := c.Recording(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	a[0] = 'X'
	b, err := c.Recording(context.Background())
	if err != nil || !bytes.Equal(b, []byte("version: 1\n")) {
		t.Errorf("b = %q err = %v", b, err)
	}
}

func TestAdminAfterRecordingStopped(t *testing.T) {
	c := &EPPContainer{admin: true, adminAddrOverride: "127.0.0.1:1"}
	c.stopped.Store(true)
	_, err := c.AdminAddr(context.Background())
	if err == nil || !strings.Contains(err.Error(), "stopped by Recording") {
		t.Errorf("err = %v", err)
	}
}
