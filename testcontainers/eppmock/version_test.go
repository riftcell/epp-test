package eppmock

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestParseVersion(t *testing.T) {
	good := map[string][3]int{
		"1.3.0": {1, 3, 0}, "v1.3.0": {1, 3, 0}, "1.3.0-dev+abc123": {1, 3, 0},
		"1.3.0+abc": {1, 3, 0}, "1.10.2": {1, 10, 2},
	}
	for in, want := range good {
		a, b, c, ok := parseVersion(in)
		if !ok || [3]int{a, b, c} != want {
			t.Errorf("parseVersion(%q) = %d.%d.%d ok=%v", in, a, b, c, ok)
		}
	}
	for _, in := range []string{"", "dev", "1.3", "1.3.x", "1.3.0.1", "1.-3.0"} {
		if _, _, _, ok := parseVersion(in); ok {
			t.Errorf("parseVersion(%q) ok, want not ok", in)
		}
	}
}

func TestCheckImageVersion(t *testing.T) {
	const img = "riftcell/epp-mock:v1.2.2"
	if err := checkImageVersion(img, "", nil); err != nil {
		t.Errorf("no requires: %v", err)
	}
	for _, l := range []string{"1.3.0", "1.3.0-dev+abc", "v1.3.0", "1.4.0", "2.0.0"} {
		if err := checkImageVersion(img, l, []string{"WithProfile"}); err != nil {
			t.Errorf("label %q: %v", l, err)
		}
	}
	cases := []struct {
		label, want string
		requires    []string
	}{
		{"", "WithProfile requires image >= 1.3.0, image riftcell/epp-mock:v1.2.2 reports none", []string{"WithProfile"}},
		{"1.2.2", "reports 1.2.2", []string{"WithProfile"}},
		{"dev", "reports dev (unparsable)", []string{"WithProfile"}},
		{"", "WithMode requires", []string{"WithMode", "WithSeed"}},
	}
	for _, c := range cases {
		err := checkImageVersion(img, c.label, c.requires)
		if err == nil || !errors.Is(err, ErrImageTooOld) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("label %q: err = %v, want contains %q", c.label, err, c.want)
		}
	}
}

func TestMinVersion(t *testing.T) {
	want := []string{"WithMode", "WithProfile", "WithSeed", "WithFixtures", "WithReplay", "WithReplayStrict", "WithClockStart", "WithStateScope", "WithAdmin", "WithAdminToken", "WithRGP", "WithClock", "WithTransferWindow", "WithDeleteGrace", "WithSeedBytes", "WithFixturesBytes", "WithReplayBytes", "WithRecord", "WithGrace", "WithExdateMode", "WithTransferLock", "WithContactTransfer", "WithPollEvents", "WithProfileFile", "WithProfileFileBytes", "Metrics", "WithFaultProfileYAML", "WithSeedYAML", "WithSplitWrites", "WithMalformedFrame", "WithTLSFiles", "WithLifecycleDefaults", "GraceNone", "Latency", "EnqueueMessage", "WithPollEventClasses", "WithPollEventPanData", "WithContactCleanupInterval", "WithHostAttr", "WithRestoreMode", "WithPollFormat", "WithValidateResponses", "WithValidateReplayedResponses", "WithValidateRequests", "WithXSDDir", "WithPendingActions", "WithQuarantine", "LockDomain", "UnlockDomain", "SuspendDomain", "ReinstateDomain", "CleanupContacts", "ApprovePending", "DenyPending", "OpenVerificationCase", "ReportVerificationCase", "WithRRIStateful", "WithRRIPreset", "WithRRIFaultMismatch", "RRIAuthInfo2", "RRIMetrics", "StateLookup", "Faults", "SetFaults", "SetFaultsYAML", "ClearFaults", "CA", "Settle", "SetPassword", "Sessions", "ResetRegistrar"}
	if len(minVersion) != len(want) {
		t.Errorf("minVersion has %d keys, want %d", len(minVersion), len(want))
	}
	for _, k := range want {
		wantV := "1.3.0"
		if k == "WithRecord" || strings.HasPrefix(k, "WithGrace") || k == "WithExdateMode" || k == "WithTransferLock" || k == "WithContactTransfer" || k == "WithPollEvents" || k == "WithProfileFile" || k == "WithProfileFileBytes" || k == "Metrics" {
			wantV = "1.4.0"
		}
		if k == "WithFaultProfileYAML" || k == "WithSeedYAML" || k == "WithSplitWrites" || k == "WithMalformedFrame" || k == "WithTLSFiles" || k == "WithLifecycleDefaults" || k == "GraceNone" || k == "Latency" || k == "EnqueueMessage" || k == "WithPollEventClasses" || k == "WithPollEventPanData" || k == "WithContactCleanupInterval" || k == "WithPendingActions" || k == "WithHostAttr" || k == "WithRestoreMode" || k == "WithPollFormat" || k == "WithValidateResponses" || k == "WithValidateReplayedResponses" || k == "WithValidateRequests" || k == "WithXSDDir" || k == "WithQuarantine" || k == "LockDomain" || k == "UnlockDomain" || k == "SuspendDomain" || k == "ReinstateDomain" || k == "CleanupContacts" || k == "ApprovePending" || k == "DenyPending" || k == "OpenVerificationCase" || k == "ReportVerificationCase" || k == "StateLookup" || k == "Faults" || k == "SetFaults" || k == "SetFaultsYAML" || k == "ClearFaults" || k == "CA" || k == "Settle" || k == "SetPassword" || k == "Sessions" || k == "ResetRegistrar" || strings.HasPrefix(k, "WithRRI") || strings.HasPrefix(k, "RRI") {
			wantV = "1.5.0"
		}
		if minVersion[k] != wantV {
			t.Errorf("minVersion[%s] = %q", k, minVersion[k])
		}
	}
}

func TestReleaseVersionMatchesVersionFile(t *testing.T) {
	b, err := os.ReadFile("../../VERSION")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(b)); got != ReleaseVersion {
		t.Errorf("VERSION file = %q, ReleaseVersion = %q", got, ReleaseVersion)
	}
}

func TestDefaultImagePinned(t *testing.T) {
	got := DefaultImage
	if got != "riftcell/epp-mock:v"+ReleaseVersion {
		t.Errorf("DefaultImage = %q, not derived from ReleaseVersion", got)
	}
	if want := "riftcell/epp-mock:v1.5.0"; got != want {
		t.Errorf("DefaultImage = %q, want %q", got, want)
	}
}

func TestMinVersionCoversRequires(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	pats := []*regexp.Regexp{
		regexp.MustCompile(`require\("([A-Za-z0-9]+)"\)`),
		regexp.MustCompile(`checkImageVersion\([^)]*\[\]string\{"([A-Za-z0-9]+)"\}`),
		regexp.MustCompile(`\bgate\("([A-Za-z0-9]+)"\)`),
		regexp.MustCompile(`\bdomainAction\(ctx, "([A-Za-z0-9]+)"`),
		regexp.MustCompile(`\bgateRRI\("([A-Za-z0-9]+)"\)`),
	}
	names := map[string]bool{}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range pats {
			for _, x := range p.FindAllStringSubmatch(string(src), -1) {
				names[x[1]] = true
			}
		}
	}
	if len(names) < 40 {
		t.Fatalf("found only %d gate names; regexps stale?", len(names))
	}
	for n := range names {
		if _, ok := minVersion[n]; !ok {
			t.Errorf("minVersion has no entry for %s", n)
		}
	}
}

func TestLifecycleGate(t *testing.T) {
	if err := checkImageVersion("img", "1.3.0", []string{"WithRGP"}); err != nil {
		t.Errorf("1.3.0: %v", err)
	}
	if err := checkImageVersion("img", "", []string{"WithRGP"}); !errors.Is(err, ErrImageTooOld) {
		t.Errorf("empty label: %v", err)
	}
}
