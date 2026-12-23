package eppmock

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

const (
	// ReleaseVersion is the epp-mock release this module version targets. It must equal the repo VERSION file (tested).
	ReleaseVersion = "1.5.0"
	// ModuleVersion is this module's own release version, tagged testcontainers/eppmock/v<ModuleVersion>. scripts/release.sh reads it with grep/sed, so keep it a plain string literal on one line.
	ModuleVersion = "0.4.0"
	// DefaultImage is the image reference used when WithImage is not given: the exact release tag.
	DefaultImage = "riftcell/epp-mock:v" + ReleaseVersion
	// VersionLabel is the OCI image label the module reads to gate options by minimum image version.
	VersionLabel = "org.opencontainers.image.version"
)

// ErrImageTooOld is returned when the image's version label is missing or below the minimum an option needs.
var ErrImageTooOld = errors.New("eppmock: image too old")

// minVersion is the minimum image version per option.
//
// Gate rule: an option is gated at the first release whose SERVER understands the flag, env var, admin endpoint or feature it uses. Options for flags/endpoints that exist in v1.3.0 stay at 1.3.0; anything first shipped in v1.4 gets 1.4.0 and returns ErrImageTooOld against older images. Every o.require call needs an entry here (TestMinVersionCoversRequires), because checkImageVersion silently skips names without one. Phases 21 and 23 add more 1.4.0 entries.
var minVersion = map[string]string{
	"WithMode":         "1.3.0",
	"WithProfile":      "1.3.0",
	"WithSeed":         "1.3.0",
	"WithFixtures":     "1.3.0",
	"WithReplay":       "1.3.0",
	"WithReplayStrict": "1.3.0",
	"WithClockStart":   "1.3.0",
	"WithStateScope":   "1.3.0",
	"WithAdmin":        "1.3.0",
	"WithAdminToken":   "1.3.0",

	"WithRGP":            "1.3.0",
	"WithClock":          "1.3.0",
	"WithTransferWindow": "1.3.0",
	"WithDeleteGrace":    "1.3.0",

	"WithSeedBytes":     "1.3.0",
	"WithFixturesBytes": "1.3.0",
	"WithReplayBytes":   "1.3.0",

	// WithRecord needs the 1.4.0 recording directory and server pre-bind fix; DefaultImage (v1.5.0) satisfies this gate; older images are refused.
	"WithRecord": "1.4.0",

	// Phase 21 lifecycle options: the server flags first ship in 1.4.0.
	"WithGrace":           "1.4.0",
	"WithExdateMode":      "1.4.0",
	"WithTransferLock":    "1.4.0",
	"WithContactTransfer": "1.4.0",
	"WithPollEvents":      "1.4.0",

	// Phase 23: user profile files first ship in 1.4.0.
	"WithProfileFile":      "1.4.0",
	"WithProfileFileBytes": "1.4.0",

	// Phase 23: Metrics is a call-time gate (GET /metrics first ships in 1.4.0).
	"Metrics": "1.4.0",

	// Phase 27: fault engine, inline YAML, split writes, malformed frames and fixed TLS files first ship in 1.5.0.
	"WithFaultProfileYAML": "1.5.0",
	"WithSeedYAML":         "1.5.0",
	"WithSplitWrites":      "1.5.0",
	"WithMalformedFrame":   "1.5.0",
	"WithTLSFiles":         "1.5.0",

	// Phase 29: the lifecycle-defaults flag and the none literal first ship in 1.5.0.
	"WithLifecycleDefaults": "1.5.0",
	"GraceNone":             "1.5.0",

	// Phase 33: inline nameservers and restore-on-request first ship in 1.5.0.
	"WithHostAttr":    "1.5.0",
	"WithRestoreMode": "1.5.0",
	"WithPollFormat":  "1.5.0",

	// Phase 37: the response self-check first ships in 1.5.0.
	"WithValidateResponses":         "1.5.0",
	"WithValidateReplayedResponses": "1.5.0",
	"WithValidateRequests":          "1.5.0",
	"WithXSDDir":                    "1.5.0",

	// Phase 30: Latency is a call-time gate (the histogram first ships in 1.5.0).
	"Latency": "1.5.0",

	// Phase 31: EnqueueMessage is a call-time gate (payload fields on POST /poll/enqueue first ship in 1.5.0).
	"EnqueueMessage": "1.5.0",

	// Phase 31: registry lock and suspend admin routes first ship in 1.5.0 (call-time gates).
	"LockDomain":      "1.5.0",
	"CleanupContacts": "1.5.0",
	"UnlockDomain":    "1.5.0",
	"SuspendDomain":   "1.5.0",
	"ReinstateDomain": "1.5.0",
	"ApprovePending":  "1.5.0",

	// Phase 38: Domain, Contact and Host read GET /state and are a 1.5.0 feature.
	"StateLookup": "1.5.0",

	// Verification case admin routes first ship in 1.5.0 (call-time gates).
	"OpenVerificationCase":   "1.5.0",
	"ReportVerificationCase": "1.5.0",

	"DenyPending": "1.5.0",

	// Phase 31: the registry event poll classes and the panData switch first ship in 1.5.0.
	"WithPollEventClasses": "1.5.0",
	"WithPollEventPanData": "1.5.0",

	// Phase 31: the opt-in contact cleanup trigger first ships in 1.5.0.
	"WithContactCleanupInterval": "1.5.0",
	"WithPendingActions":         "1.5.0",
	"WithQuarantine":             "1.5.0",

	// Phase 35: stateful RRI mode, preset and mismatch fault first ship in 1.5.0.
	"WithRRIStateful":      "1.5.0",
	"WithRRIPreset":        "1.5.0",
	"WithRRIFaultMismatch": "1.5.0",

	// Phase 36: RRI AuthInfo2 readback and metrics routes first ship in 1.5.0 (call-time gates).
	"RRIAuthInfo2": "1.5.0",
	"RRIMetrics":   "1.5.0",

	// Admin helpers whose routes (/faults, /ca.pem, /settle, /sessions, /auth/{id}, /reset?registrar=) are absent from v1.4.0 (call-time gates).
	"Faults":         "1.5.0",
	"SetFaults":      "1.5.0",
	"SetFaultsYAML":  "1.5.0",
	"ClearFaults":    "1.5.0",
	"CA":             "1.5.0",
	"Settle":         "1.5.0",
	"SetPassword":    "1.5.0",
	"Sessions":       "1.5.0",
	"ResetRegistrar": "1.5.0",
}

// parseVersion parses major.minor.patch, ignoring a leading "v" and any "-prerelease" or "+build" suffix.
func parseVersion(s string) (major, minor, patch int, ok bool) {
	s = strings.TrimPrefix(s, "v")
	if i := strings.IndexAny(s, "-+"); i >= 0 {
		s = s[:i]
	}
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return 0, 0, 0, false
	}
	var n [3]int
	for i, p := range parts {
		v, err := strconv.Atoi(p)
		if err != nil || v < 0 || strings.HasPrefix(p, "+") {
			return 0, 0, 0, false
		}
		n[i] = v
	}
	return n[0], n[1], n[2], true
}

// checkImageVersion returns an ErrImageTooOld error for the first option in requires whose minimum the label does not meet.
//
// Only major.minor.patch is compared: a prerelease such as 1.3.0-dev+sha satisfies a 1.3.0 minimum,
// a deliberate deviation from semver precedence so branch and CI builds pass.
func checkImageVersion(image, label string, requires []string) error {
	for _, opt := range requires {
		minStr, ok := minVersion[opt]
		if !ok {
			continue
		}
		found := label
		if label == "" {
			found = "none"
		} else {
			maj, mnr, pat, parsed := parseVersion(label)
			if parsed {
				mmaj, mmnr, mpat, _ := parseVersion(minStr)
				if !versionLess(maj, mnr, pat, mmaj, mmnr, mpat) {
					continue
				}
			} else {
				found = label + " (unparsable)"
			}
		}
		return fmt.Errorf("%w: %s requires image >= %s, image %s reports %s", ErrImageTooOld, opt, minStr, image, found)
	}
	return nil
}

func versionLess(a1, a2, a3, b1, b2, b3 int) bool {
	if a1 != b1 {
		return a1 < b1
	}
	if a2 != b2 {
		return a2 < b2
	}
	return a3 < b3
}
