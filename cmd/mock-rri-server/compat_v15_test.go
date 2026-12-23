//go:build unit

package main

import (
	"os"
	"strings"
	"testing"
)

// stripNewRRIEnv removes every v1.5 variable so the scripted binary runs as in v1.4.
func stripNewRRIEnv() {
	for _, kv := range os.Environ() {
		k, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(k, "RRI_MOCK_") {
			_ = os.Unsetenv(k)
		}
	}
}

func TestRRICompatV14_ScriptedUnaffectedByStatefulFlagsUnset(t *testing.T) {
	stripNewRRIEnv()
	bin := buildRRIBinary(t)
	transcript, banner := runRRITranscript(t, bin, false)
	checkGolden(t, "v1.4.0-rri-transcript.golden", transcript)
	checkGolden(t, "v1.4.0-rri-banner.golden", banner)
}
