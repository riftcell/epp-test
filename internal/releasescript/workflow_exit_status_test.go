//go:build unit

package releasescript_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var exitStatusWorkflows = []string{"nightly.yml", "release.yml", "ci.yml"}

// runSnippets returns every step `run` script of the workflow, keyed by job/index.
func runSnippets(t *testing.T, name string) map[string]string {
	t.Helper()
	wf, _ := loadWorkflow(t, name)
	out := map[string]string{}
	for jn, j := range wf.Jobs {
		for i, st := range j.Steps {
			if s, ok := st["run"].(string); ok {
				out[jn+"#"+string(rune('0'+i%10))+"/"+name] = s
			}
		}
	}
	return out
}

func failShim(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "make"), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func runWith(t *testing.T, script, shimDir string) (string, error) {
	t.Helper()
	out := filepath.Join(t.TempDir(), "github_output")
	if err := os.WriteFile(out, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("bash", "-e", "-c", script)
	cmd.Env = append(os.Environ(), "PATH="+shimDir+string(os.PathListSeparator)+os.Getenv("PATH"),
		"GITHUB_OUTPUT="+out, "TAG=v0.0.0")
	err := cmd.Run()
	b, _ := os.ReadFile(out)
	return string(b), err
}

func makeSnippets(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, name := range exitStatusWorkflows {
		for k, s := range runSnippets(t, name) {
			if strings.Contains(s, "make -s print-image") || strings.Contains(s, "make -s print-version") {
				out[k] = s
			}
		}
	}
	return out
}

func TestWorkflowExitStatusStatic(t *testing.T) {
	echoMake := regexp.MustCompile(`echo\s+"[^"]*\$\(make `)
	for _, name := range exitStatusWorkflows {
		for k, s := range runSnippets(t, name) {
			if echoMake.MatchString(s) || strings.Contains(s, `--repo "$(make`) {
				t.Errorf("%s swallows make exit status in a command substitution", k)
			}
		}
	}
}

func TestWorkflowExitStatusFailingMake(t *testing.T) {
	snips := makeSnippets(t)
	if len(snips) < 4 {
		t.Fatalf("expected at least 4 make snippets, got %d", len(snips))
	}
	shim := failShim(t, "exit 1")
	for k, s := range snips {
		if _, err := runWith(t, s, shim); err == nil {
			t.Errorf("%s: failing make did not fail the step", k)
		}
	}
}

func TestWorkflowExitStatusPassingMake(t *testing.T) {
	shim := failShim(t, "echo riftcell/epp-mock")
	n := 0
	for k, s := range makeSnippets(t) {
		if !strings.Contains(s, "GITHUB_OUTPUT") {
			continue
		}
		n++
		got, err := runWith(t, s, shim)
		if err != nil {
			t.Errorf("%s: unexpected failure: %v", k, err)
			continue
		}
		if !strings.Contains(got, "=riftcell/epp-mock") {
			t.Errorf("%s: GITHUB_OUTPUT missing value: %q", k, got)
		}
	}
	if n == 0 {
		t.Fatal("no GITHUB_OUTPUT snippets found")
	}
}

func TestWorkflowExitStatusInjectFailure(t *testing.T) {
	wf, _ := loadWorkflow(t, "nightly.yml")
	wd, _ := wf.On["workflow_dispatch"].(map[string]any)
	inputs, _ := wd["inputs"].(map[string]any)
	inj, _ := inputs["inject_failure"].(map[string]any)
	if inj == nil || inj["type"] != "boolean" || inj["default"] != false {
		t.Fatalf("inject_failure input missing or wrong: %v", inj)
	}
	found := false
	for _, st := range wf.Jobs["test"].Steps {
		if st["if"] == "${{ inputs.inject_failure }}" {
			run, _ := st["run"].(string)
			if !strings.Contains(run, "no-such-target-for-self-test") {
				t.Errorf("injected step does not call a missing make target: %q", run)
			}
			found = true
		}
	}
	if !found {
		t.Fatal("no inject_failure step in job test")
	}
}
