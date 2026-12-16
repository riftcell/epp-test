package eppmock

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// readRepoFile reads a file at the repository root from the module directory.
func readRepoFile(t *testing.T, rel string) string {
	t.Helper()
	b, err := os.ReadFile("../../" + rel)
	if err != nil {
		t.Fatalf("release artifact %s is missing: %v", rel, err)
	}
	return string(b)
}

func requireContains(t *testing.T, file, body, want string) {
	t.Helper()
	if !strings.Contains(body, want) {
		t.Errorf("%s does not contain %q (ReleaseVersion %s): update it for this release", file, want, ReleaseVersion)
	}
}

// changelogHeadingRE accepts a dated release heading or the Unreleased (vX) heading.
// D-09 dates CHANGELOG only in a separate PR after a green rc, so the bump PR must
// pass with the Unreleased form; stable dating is enforced by scripts/release-info.sh.
func changelogHeadingRE() *regexp.Regexp {
	v := regexp.QuoteMeta(ReleaseVersion)
	return regexp.MustCompile(`(?m)^## (v` + v + ` - \d{4}-\d{2}-\d{2}|Unreleased \(v` + v + `\))$`)
}

func TestChangelogHasRelease(t *testing.T) {
	body := readRepoFile(t, "CHANGELOG.md")
	if !changelogHeadingRE().MatchString(body) {
		t.Errorf("CHANGELOG.md needs heading %q or %q", "## v"+ReleaseVersion+" - YYYY-MM-DD", "## Unreleased (v"+ReleaseVersion+")")
	}
	requireContains(t, "CHANGELOG.md", body, "docs/release-notes/v"+ReleaseVersion+".md")
}

func TestReleaseNotesExist(t *testing.T) {
	rel := "docs/release-notes/v" + ReleaseVersion + ".md"
	body := readRepoFile(t, rel)
	if ReleaseVersion != "1.3.0" {
		if !strings.HasPrefix(body, "# v"+ReleaseVersion) {
			t.Errorf("%s must start with %q", rel, "# v"+ReleaseVersion)
		}
		return
	}
	for _, line := range strings.Split(body, "\n") {
		if strings.HasPrefix(line, "## ") {
			if line != "## Behaviour changes from v1.2.x" {
				t.Errorf("%s: first %q heading is %q, want %q", rel, "## ", line, "## Behaviour changes from v1.2.x")
			}
			return
		}
	}
	t.Errorf("%s has no %q heading", rel, "## ")
}

func TestReleasingMentionsVersion(t *testing.T) {
	body := readRepoFile(t, "RELEASING.md")
	requireContains(t, "RELEASING.md", body, "make docker-release VERSION="+ReleaseVersion)
	requireContains(t, "RELEASING.md", body, "riftcell/epp-mock:v"+ReleaseVersion)
}

func TestModuleVersionDocumented(t *testing.T) {
	want := "testcontainers/eppmock/v" + ModuleVersion
	requireContains(t, "RELEASING.md", readRepoFile(t, "RELEASING.md"), want)
	requireContains(t, "CHANGELOG.md", readRepoFile(t, "CHANGELOG.md"), want)
}

func TestChangelogDated(t *testing.T) {
	if !changelogHeadingRE().MatchString(readRepoFile(t, "CHANGELOG.md")) {
		t.Errorf("CHANGELOG.md needs a dated heading or Unreleased (v%s) heading; stable dating is enforced by scripts/release-info.sh", ReleaseVersion)
	}
}
