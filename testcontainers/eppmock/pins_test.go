package eppmock

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
)

// These tests guard D-07: when ReleaseVersion or ModuleVersion is bumped, any
// documentation that still names the previous version as current fails CI until
// it is swept.

var imagePinRE = regexp.MustCompile(`riftcell/epp-mock:v(\d+\.\d+\.\d+(?:-rc\.\d+)?)`)
var modulePinRE = regexp.MustCompile(`testcontainers/eppmock[@/]v(\d+\.\d+\.\d+)`)

// pinAllowMarkers mark a line as historical, so an older pin on it is allowed.
var pinAllowMarkers = []string{"since v", "older", "ErrImageTooOld", "earlier", "prior", "<=", "before", "image too old"}

func pinLineAllowed(line string) bool {
	for _, m := range pinAllowMarkers {
		if strings.Contains(line, m) {
			return true
		}
	}
	return false
}

// findStalePins reports image and module pins in body that differ from the
// current versions, unless the line carries an allowlist marker.
func findStalePins(file, body, imageVersion, moduleVersion string) []string {
	var out []string
	for i, line := range strings.Split(body, "\n") {
		if pinLineAllowed(line) {
			continue
		}
		for _, m := range imagePinRE.FindAllStringSubmatch(line, -1) {
			if m[1] != imageVersion {
				out = append(out, fmt.Sprintf("%s:%d: stale image pin v%s (current v%s); allowed markers: %v", file, i+1, m[1], imageVersion, pinAllowMarkers))
			}
		}
		for _, m := range modulePinRE.FindAllStringSubmatch(line, -1) {
			if m[1] != moduleVersion {
				out = append(out, fmt.Sprintf("%s:%d: stale module pin v%s (current v%s); allowed markers: %v", file, i+1, m[1], moduleVersion, pinAllowMarkers))
			}
		}
	}
	return out
}

func TestFindStalePins(t *testing.T) {
	body := strings.Join([]string{
		"docker run riftcell/epp-mock:v1.3.0 --version",
		"older images such as riftcell/epp-mock:v1.3.0 return ErrImageTooOld",
		"docker run riftcell/epp-mock:v1.4.0 --version",
		"go get github.com/riftcell/epp-test/testcontainers/eppmock@v0.2.0",
		"go get github.com/riftcell/epp-test/testcontainers/eppmock@v0.3.0",
		"git tag testcontainers/eppmock/v0.3.0",
	}, "\n")
	got := findStalePins("x.md", body, "1.4.0", "0.3.0")
	if len(got) != 2 {
		t.Fatalf("want 2 stale pins, got %d: %v", len(got), got)
	}
	tag := findStalePins("x.md", "git tag testcontainers/eppmock/v0.3.0", "1.4.0", "0.4.0")
	if len(tag) != 1 {
		t.Fatalf("tag form must be reported stale, got %v", tag)
	}
	if !strings.Contains(got[0], "x.md:1:") || !strings.Contains(got[1], "x.md:4:") {
		t.Fatalf("wrong lines reported: %v", got)
	}
}

func TestNoStaleImagePins(t *testing.T) {
	files := []string{
		"README.md",
		"docs/dockerhub.md",
		"docs/how-to-docker-mock.md",
		"docs/how-to-testcontainers.md",
		"docs/uat/testcontainers-local-image/readme.txt",
		"testcontainers/eppmock/doc.go",
	}
	bodies := map[string]string{}
	for _, f := range files {
		bodies[f] = readRepoFile(t, f)
		for _, msg := range findStalePins(f, bodies[f], ReleaseVersion, ModuleVersion) {
			t.Error(msg)
		}
	}
	image := "riftcell/epp-mock:v" + ReleaseVersion
	for _, f := range []string{"README.md", "docs/dockerhub.md", "docs/how-to-testcontainers.md"} {
		requireContains(t, f, bodies[f], image)
	}
	requireContains(t, "README.md", bodies["README.md"], "testcontainers/eppmock/v"+ModuleVersion)
	requireContains(t, "docs/how-to-testcontainers.md", bodies["docs/how-to-testcontainers.md"], "testcontainers/eppmock@v"+ModuleVersion)
}
