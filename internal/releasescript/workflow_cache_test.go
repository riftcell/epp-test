//go:build unit

package releasescript_test

import (
	"fmt"
	"strings"
	"testing"
)

func cacheEnabled(st map[string]any) bool {
	uses, _ := st["uses"].(string)
	if !strings.HasPrefix(uses, "actions/setup-go@") {
		return false
	}
	with, _ := st["with"].(map[string]any)
	v, ok := with["cache"]
	if !ok {
		return true
	}
	return !strings.EqualFold(fmt.Sprint(v), "false")
}

func TestWorkflowSetupGoCacheAtMostOnePerJob(t *testing.T) {
	for _, name := range []string{"release.yml", "nightly.yml", "ci.yml"} {
		wf, _ := loadWorkflow(t, name)
		for jn, j := range wf.Jobs {
			n := 0
			for _, st := range j.Steps {
				if cacheEnabled(st) {
					n++
				}
			}
			if n > 1 {
				t.Errorf("%s job %s restores the setup-go cache %d times", name, jn, n)
			}
		}
	}
}

func TestWorkflowSetupGoCacheDisabledInVerifyJobs(t *testing.T) {
	for name, job := range map[string]string{"release.yml": "verify", "nightly.yml": "test"} {
		wf, _ := loadWorkflow(t, name)
		found := 0
		for _, st := range wf.Jobs[job].Steps {
			if uses, _ := st["uses"].(string); strings.HasPrefix(uses, "actions/setup-go@") {
				found++
				if cacheEnabled(st) {
					t.Errorf("%s job %s: setup-go must set cache: false", name, job)
				}
			}
		}
		if found == 0 {
			t.Errorf("%s job %s has no setup-go step", name, job)
		}
	}
}
