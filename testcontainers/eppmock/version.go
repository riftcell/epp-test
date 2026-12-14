package eppmock

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

const (
	// ReleaseVersion is the epp-mock release this module version targets. It must equal the repo VERSION file (tested).
	ReleaseVersion = "1.3.0"
	// ModuleVersion is this module's own release version, tagged testcontainers/eppmock/v<ModuleVersion>. scripts/release.sh reads it with grep/sed, so keep it a plain string literal on one line.
	ModuleVersion = "0.2.0"
	// DefaultImage is the image reference used when WithImage is not given: the exact release tag.
	DefaultImage = "riftcell/epp-mock:v" + ReleaseVersion
	// VersionLabel is the OCI image label the module reads to gate v1.3 options.
	VersionLabel = "org.opencontainers.image.version"
)

// ErrImageTooOld is returned when the image's version label is missing or below the minimum an option needs.
var ErrImageTooOld = errors.New("eppmock: image too old")

// minVersion is the minimum image version per option; every v1.3 option needs 1.3.0.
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
