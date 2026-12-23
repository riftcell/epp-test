//go:build unit

package releasescript_test

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
)

func TestCIHasWorkflowCall(t *testing.T) {
	wf, _ := loadWorkflow(t, "ci.yml")
	for _, k := range []string{"workflow_call", "push", "pull_request"} {
		if _, ok := wf.On[k]; !ok {
			t.Errorf("ci.yml on: is missing %q (keys: %v)", k, wf.On)
		}
	}
}

func TestCIConcurrencyGroupPrefixed(t *testing.T) {
	wf, _ := loadWorkflow(t, "ci.yml")
	group, _ := wf.Concurrency["group"].(string)
	if !strings.HasPrefix(group, "ci-") {
		t.Errorf("concurrency group %q must start with ci-", group)
	}
	cancel := fmt.Sprint(wf.Concurrency["cancel-in-progress"])
	if !strings.Contains(cancel, "pull_request") {
		t.Errorf("cancel-in-progress %q must depend on pull_request", cancel)
	}
}

func TestCILintRunsOverviewCheckAndShellcheck(t *testing.T) {
	_, raw := loadWorkflow(t, "ci.yml")
	for _, want := range []string{"make check-overview", "Install shellcheck"} {
		if !strings.Contains(raw, want) {
			t.Errorf("ci.yml missing %q", want)
		}
	}
}

// pullSecrets are the only secrets ci.yml may read: a read-only Docker Hub token that keeps
// base-image and ryuk pulls from being throttled on shared runner IPs. Push credentials
// (DOCKERHUB_USERNAME/DOCKERHUB_TOKEN) live only in the release environment.
var pullSecrets = map[string]bool{"DOCKERHUB_PULL_USERNAME": true, "DOCKERHUB_PULL_TOKEN": true}

var secretRef = regexp.MustCompile(`secrets\.([A-Za-z0-9_]+)`)

func TestCINoRegistrySecrets(t *testing.T) {
	_, raw := loadWorkflow(t, "ci.yml")
	for _, m := range secretRef.FindAllStringSubmatch(raw, -1) {
		if !pullSecrets[m[1]] {
			t.Errorf("ci.yml must not use secrets.%s (only the read-only pull token is allowed)", m[1])
		}
	}
	for _, bad := range []string{"docker push", "push: true", "imagetools create"} {
		if strings.Contains(raw, bad) {
			t.Errorf("ci.yml must not contain %q", bad)
		}
	}
}

// jobSection returns the text of one top-level job in ci.yml (up to the next job).
func jobSection(t *testing.T, raw, job string) string {
	t.Helper()
	re := regexp.MustCompile(`(?m)^  ` + regexp.QuoteMeta(job) + `:\n((?:(?:    .*)?\n)*)`)
	m := re.FindStringSubmatch(raw)
	if m == nil {
		t.Fatalf("ci.yml has no job %q", job)
	}
	return m[1]
}

func TestCIGoFloorJob(t *testing.T) {
	_, raw := loadWorkflow(t, "ci.yml")
	sec := jobSection(t, raw, "go-floor")
	for _, want := range []string{
		"GOTOOLCHAIN: local",
		"go-version: '1.26.0'",
		"cache: false",
		`"$(go env GOVERSION)" = go1.26.0`,
		"go build ./pkg/mock/epp/...",
		"go test -tags unit -count=1 ./pkg/mock/epp/...",
	} {
		if !strings.Contains(sec, want) {
			t.Errorf("go-floor job missing %q", want)
		}
	}
	if strings.Contains(sec, "govulncheck") {
		t.Error("go-floor job must not run govulncheck (go1.26.0 stdlib has known vulnerabilities)")
	}
}

func TestCIToolchainPinJob(t *testing.T) {
	_, raw := loadWorkflow(t, "ci.yml")
	sec := jobSection(t, raw, "toolchain-pin")
	for _, want := range []string{"go-version-file: go.mod", "cache: false", "go env GOVERSION", `$1=="toolchain"`} {
		if !strings.Contains(sec, want) {
			t.Errorf("toolchain-pin job missing %q", want)
		}
	}
}
