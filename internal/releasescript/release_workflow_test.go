//go:build unit

package releasescript_test

import (
	"fmt"
	"strings"
	"testing"
)

// jobText returns the raw text of one top-level job in release.yml: from its
// "  name:" line to the next two-space-indented key (or end of file).
func jobText(t *testing.T, raw, name string) string {
	t.Helper()
	lines := strings.Split(raw, "\n")
	start := -1
	for i, l := range lines {
		if l == "  "+name+":" {
			start = i
			break
		}
	}
	if start < 0 {
		t.Fatalf("job %s not found in release.yml", name)
	}
	end := len(lines)
	for i := start + 1; i < len(lines); i++ {
		l := lines[i]
		if strings.HasPrefix(l, "  ") && !strings.HasPrefix(l, "   ") && !strings.HasPrefix(l, "  #") && strings.HasSuffix(strings.TrimSpace(l), ":") {
			end = i
			break
		}
	}
	return strings.Join(lines[start:end], "\n")
}

func hasAll(got []string, want ...string) bool {
	set := map[string]bool{}
	for _, g := range got {
		set[g] = true
	}
	for _, w := range want {
		if !set[w] {
			return false
		}
	}
	return true
}

func envName(j wfJob) string {
	switch v := j.Environment.(type) {
	case string:
		return v
	case map[string]any:
		if s, ok := v["name"].(string); ok {
			return s
		}
	}
	return ""
}

func TestReleaseTriggers(t *testing.T) {
	wf, raw := loadWorkflow(t, "release.yml")
	if wf.Name != "Release" {
		t.Fatalf("name = %q, want Release", wf.Name)
	}
	push, ok := wf.On["push"].(map[string]any)
	if !ok {
		t.Fatalf("on.push missing")
	}
	var tags []string
	for _, e := range push["tags"].([]any) {
		tags = append(tags, e.(string))
	}
	if !hasAll(tags, "v[0-9]+.[0-9]+.[0-9]+", "v[0-9]+.[0-9]+.[0-9]+-rc.[0-9]+") {
		t.Fatalf("tag patterns = %v", tags)
	}
	for _, p := range tags {
		if strings.Contains(p, "testcontainers") || strings.Contains(p, "*") {
			t.Fatalf("tag pattern %q could match module tags", p)
		}
	}
	disp, ok := wf.On["workflow_dispatch"].(map[string]any)
	if !ok {
		t.Fatalf("workflow_dispatch missing")
	}
	inputs, _ := disp["inputs"].(map[string]any)
	if _, ok := inputs["overview_write"]; !ok {
		t.Fatalf("workflow_dispatch input overview_write missing")
	}
	if !strings.Contains(raw, "workflow_dispatch") {
		t.Fatal("raw text lacks workflow_dispatch")
	}
}

func TestReleaseJobChain(t *testing.T) {
	wf, _ := loadWorkflow(t, "release.yml")
	needs := func(n string) []string { return jobNeeds(wf.Jobs[n]) }
	if got := needs("checks"); len(got) != 1 || got[0] != "resolve" {
		t.Fatalf("checks needs = %v, want [resolve]", got)
	}
	cases := map[string][]string{
		"publish":    {"resolve", "checks"},
		"verify":     {"resolve", "publish"},
		"promote":    {"verify"},
		"module-tag": {"verify", "promote"},
		"gh-release": {"verify", "module-tag"},
		"overview":   {"gh-release"},
	}
	for job, want := range cases {
		if !hasAll(needs(job), want...) {
			t.Errorf("%s needs = %v, want superset of %v", job, needs(job), want)
		}
	}
	// transitive reachability
	var reaches func(from, target string, seen map[string]bool) bool
	reaches = func(from, target string, seen map[string]bool) bool {
		if seen[from] {
			return false
		}
		seen[from] = true
		for _, n := range needs(from) {
			if n == target || reaches(n, target, seen) {
				return true
			}
		}
		return false
	}
	for _, c := range [][2]string{
		{"module-tag", "verify"}, {"gh-release", "module-tag"}, {"promote", "verify"},
		{"verify", "publish"}, {"publish", "checks"}, {"overview", "gh-release"},
	} {
		if !reaches(c[0], c[1], map[string]bool{}) {
			t.Errorf("%s does not transitively need %s", c[0], c[1])
		}
	}
}

func TestReleaseChecksCallsCI(t *testing.T) {
	wf, _ := loadWorkflow(t, "release.yml")
	if got := wf.Jobs["checks"].Uses; got != "./.github/workflows/ci.yml" {
		t.Fatalf("checks.uses = %q", got)
	}
}

func TestReleaseLatestOnlyInPromote(t *testing.T) {
	wf, raw := loadWorkflow(t, "release.yml")
	promote := jobText(t, raw, "promote")
	for _, tok := range []string{":latest", "imagetools create"} {
		if strings.Count(raw, tok) != strings.Count(promote, tok) || !strings.Contains(promote, tok) {
			t.Errorf("%q must appear only inside the promote job", tok)
		}
	}
	if !strings.Contains(wf.Jobs["promote"].If, "is_rc == 'false'") {
		t.Errorf("promote if = %q", wf.Jobs["promote"].If)
	}
	found := false
	for _, s := range wf.Jobs["publish"].Steps {
		uses, _ := s["uses"].(string)
		if !strings.HasPrefix(uses, "docker/build-push-action") {
			continue
		}
		found = true
		with, _ := s["with"].(map[string]any)
		tags := fmt.Sprint(with["tags"])
		if strings.Contains(tags, "latest") {
			t.Errorf("build tags contain latest: %s", tags)
		}
	}
	if !found {
		t.Error("no build-push step in publish")
	}
}

func TestReleaseModuleTagStableOnly(t *testing.T) {
	wf, _ := loadWorkflow(t, "release.yml")
	if !strings.Contains(wf.Jobs["module-tag"].If, "is_rc == 'false'") {
		t.Fatalf("module-tag if = %q", wf.Jobs["module-tag"].If)
	}
}

func TestReleaseConcurrencyDistinct(t *testing.T) {
	rel, _ := loadWorkflow(t, "release.yml")
	ci, _ := loadWorkflow(t, "ci.yml")
	rg := fmt.Sprint(rel.Concurrency["group"])
	cg := fmt.Sprint(ci.Concurrency["group"])
	if !strings.HasPrefix(rg, "publish-") {
		t.Errorf("release group = %q", rg)
	}
	if !strings.HasPrefix(cg, "ci-") || strings.HasPrefix(rg, "ci-") {
		t.Errorf("groups not distinct: release=%q ci=%q", rg, cg)
	}
	if v, ok := rel.Concurrency["cancel-in-progress"].(bool); !ok || v {
		t.Errorf("cancel-in-progress = %v, want false", rel.Concurrency["cancel-in-progress"])
	}
}

func TestReleaseSecretsScoped(t *testing.T) {
	wf, raw := loadWorkflow(t, "release.yml")
	// checks (the ci.yml call) and verify may use only the read-only pull token; see pullSecrets.
	text := func(name string) string {
		s := jobText(t, raw, name)
		if name == "checks" || name == "verify" {
			s = stripPullSecrets(s)
		}
		return s
	}
	for name, job := range wf.Jobs {
		if strings.Contains(text(name), "secrets.") && envName(job) != "release" {
			t.Errorf("job %s uses secrets without environment release", name)
		}
	}
	for _, name := range []string{"resolve", "checks", "verify", "module-tag", "gh-release"} {
		if strings.Contains(text(name), "secrets.") {
			t.Errorf("job %s must not reference secrets", name)
		}
	}
	if strings.Contains(raw, "set -x") {
		t.Error("set -x must not be used")
	}
}

// stripPullSecrets removes references to the read-only pull token, leaving any other secret.
func stripPullSecrets(s string) string {
	return secretRef.ReplaceAllStringFunc(s, func(m string) string {
		if pullSecrets[strings.TrimPrefix(m, "secrets.")] {
			return ""
		}
		return m
	})
}

// Docker Hub refuses anonymous pulls from shared runner IPs, so in every job that logs in,
// the login must come before setup-qemu/setup-buildx (they pull binfmt and buildkit) and
// before any docker pull or imagetools call.
func TestReleaseLoginBeforeDockerHubPulls(t *testing.T) {
	for _, file := range []string{"release.yml", "nightly.yml"} {
		wf, raw := loadWorkflow(t, file)
		for name := range wf.Jobs {
			text := jobText(t, raw, name)
			login := strings.Index(text, "docker/login-action")
			for _, pull := range []string{"docker/setup-qemu-action", "docker/setup-buildx-action", "docker pull", "imagetools", "docker/build-push-action"} {
				i := strings.Index(text, pull)
				if i < 0 {
					continue
				}
				if login < 0 || login > i {
					t.Errorf("%s job %s: %s before docker/login-action", file, name, pull)
				}
			}
		}
	}
}

func TestReleasePermissions(t *testing.T) {
	wf, _ := loadWorkflow(t, "release.yml")
	if wf.Permissions["contents"] != "read" {
		t.Fatalf("top-level permissions = %v", wf.Permissions)
	}
	for name, job := range wf.Jobs {
		w := job.Permissions["contents"] == "write"
		want := name == "module-tag" || name == "gh-release"
		if w != want {
			t.Errorf("job %s contents write = %v, want %v", name, w, want)
		}
	}
}

func TestReleaseGatesHandleSkipped(t *testing.T) {
	wf, _ := loadWorkflow(t, "release.yml")
	for _, name := range []string{"gh-release", "overview"} {
		c := wf.Jobs[name].If
		if !strings.Contains(c, "!cancelled()") || !strings.Contains(c, "skipped") {
			t.Errorf("%s if = %q", name, c)
		}
	}
}

func TestReleaseRCIsPrereleaseFlag(t *testing.T) {
	_, raw := loadWorkflow(t, "release.yml")
	text := jobText(t, raw, "gh-release")
	if !strings.Contains(text, "--prerelease") || !strings.Contains(text, "gh release view") {
		t.Fatal("gh-release must view existing release and pass --prerelease for rc")
	}
	if !strings.Contains(text, `"$IS_RC" = true`) {
		t.Fatal("prerelease must be conditional on IS_RC = true")
	}
}

func TestReleaseModuleTagRunsGuardFirst(t *testing.T) {
	_, raw := loadWorkflow(t, "release.yml")
	text := jobText(t, raw, "module-tag")
	guard := strings.Index(text, "eppmock-tag-guard.sh")
	tag := strings.Index(text, "git tag")
	if guard < 0 || tag < 0 || guard > tag {
		t.Fatalf("module-tag must run eppmock-tag-guard.sh before git tag (guard=%d tag=%d)", guard, tag)
	}
	if !strings.Contains(text, "::notice::") {
		t.Fatal("module-tag skip must log a ::notice::")
	}
}
