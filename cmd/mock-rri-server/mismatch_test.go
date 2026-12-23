//go:build unit

package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/riftcell/epp-test/pkg/fault"
	"github.com/riftcell/epp-test/pkg/mock/rri"
)

func roundTrip(t *testing.T, profile fault.FaultProfile, frame string) string {
	t.Helper()
	c := startRRI(t, profile, 1)
	require.NoError(t, rri.WriteRRIFrame(c, []byte(frame)))
	return string(readFrame(t, c))
}

func TestScriptedMismatchUnsetIsV14(t *testing.T) {
	got := roundTrip(t, fault.FaultProfile{}, "version: 5.0\naction: CHECK\nobject: domain\ndomain: example.de\n")
	assert.Regexp(t, `^RESULT: success\nSTID: \d+\n$`, got)
}

func TestScriptedMismatchSelector(t *testing.T) {
	p := fault.FaultProfile{FaultMismatch: "domain:info"}
	got := roundTrip(t, p, "version: 5.0\naction: INFO\nobject: domain\ndomain: example.de\n")
	assert.Regexp(t, `^RESULT: success\nSTID: \d+\nDomain: mismatch-example.de\nDomain-Ace: mismatch-example.de\n$`, got)

	got = roundTrip(t, p, "version: 5.0\naction: CHECK\nobject: domain\ndomain: example.de\n")
	assert.NotContains(t, got, "mismatch-")

	got = roundTrip(t, fault.FaultProfile{FaultMismatch: "contact:*"}, "version: 5.0\naction: INFO\nobject: contact\nhandle: DENIC-1-X\n")
	assert.Contains(t, got, "Handle: mismatch-DENIC-1-X\n")

	got = roundTrip(t, fault.FaultProfile{FaultMismatch: "*"}, "version: 5.0\naction: CREATE\nobject: domain\ndomain: example.de\n")
	assert.NotContains(t, got, "mismatch-")

	got = roundTrip(t, fault.FaultProfile{FaultMismatch: "*"}, "version: 5.0\naction: CHECK\nobject: domain\n")
	assert.Regexp(t, `^RESULT: success\nSTID: \d+\n$`, got)
}
