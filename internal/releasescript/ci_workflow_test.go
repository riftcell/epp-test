//go:build unit

package releasescript_test

import (
	"fmt"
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

func TestCINoRegistrySecrets(t *testing.T) {
	_, raw := loadWorkflow(t, "ci.yml")
	for _, bad := range []string{"docker/login-action", "secrets."} {
		if strings.Contains(raw, bad) {
			t.Errorf("ci.yml must not contain %q", bad)
		}
	}
}
