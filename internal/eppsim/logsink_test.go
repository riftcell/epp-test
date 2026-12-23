//go:build unit

package eppsim

import (
	"bytes"
	"fmt"
	"log"
	"os"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
)

type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) logf(format string, args ...any) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fmt.Fprintf(&s.b, format+"\n", args...)
}

func (s *syncBuf) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func captureGlobalLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	return &buf
}

func TestLogSinkNoCrossTalk(t *testing.T) {
	global := captureGlobalLog(t)
	var b1, b2 syncBuf
	cfg1, cfg2 := fixedCfg(t), fixedCfg(t)
	cfg1.Logf, cfg2.Logf = b1.logf, b2.logf
	a1 := startServer(t, New(cfg1))
	_ = startServer(t, New(cfg2))

	c := dialServer(t, a1)
	roundTrip(t, c, loginFrame("L1"))

	assert.Contains(t, b1.String(), "epp <- login clID=")
	assert.Empty(t, b2.String())
	assert.Empty(t, global.String())
}

func TestLogSinkProfileGuessRule(t *testing.T) {
	global := captureGlobalLog(t)
	var b syncBuf
	cfg := fixedCfg(t)
	cfg.Logf = b.logf
	cfg.RegistryProfile = "nicat"
	s := New(cfg)
	s.prof.Fire("no-such-rule")
	assert.Contains(t, b.String(), "profile=nicat: unknown rule id no-such-rule")
	assert.Empty(t, global.String())
}

func TestLogSinkDefaultIsGlobal(t *testing.T) {
	global := captureGlobalLog(t)
	cfg := fixedCfg(t)
	cfg.RegistryProfile = "nicat"
	s := New(cfg)
	s.prof.Fire("no-such-rule")
	assert.Contains(t, global.String(), "unknown rule id no-such-rule")
}
