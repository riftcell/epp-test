//go:build unit

package releasescript_test

import (
	"os"
	"path/filepath"
	"testing"

	"gopkg.in/yaml.v3"
)

// wfJob holds the workflow job fields the structure tests inspect.
type wfJob struct {
	Needs       any               `yaml:"needs"`
	If          string            `yaml:"if"`
	Environment any               `yaml:"environment"`
	Permissions map[string]string `yaml:"permissions"`
	Uses        string            `yaml:"uses"`
	Steps       []map[string]any  `yaml:"steps"`
	Services    map[string]any    `yaml:"services"`
}

// wfFile is the top level of a GitHub Actions workflow file. yaml.v3 decodes the
// bare key `on` as the string "on" (YAML 1.2), so a plain map key works.
type wfFile struct {
	Name        string            `yaml:"name"`
	On          map[string]any    `yaml:"on"`
	Permissions map[string]string `yaml:"permissions"`
	Concurrency map[string]any    `yaml:"concurrency"`
	Jobs        map[string]wfJob  `yaml:"jobs"`
}

// loadWorkflow parses .github/workflows/<name> and also returns the raw text.
func loadWorkflow(t *testing.T, name string) (wfFile, string) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", ".github", "workflows", name))
	if err != nil {
		t.Fatalf("read workflow %s: %v", name, err)
	}
	var wf wfFile
	if err := yaml.Unmarshal(raw, &wf); err != nil {
		t.Fatalf("parse workflow %s: %v", name, err)
	}
	return wf, string(raw)
}

// jobNeeds normalises a job's `needs` (string or list) to a slice.
func jobNeeds(j wfJob) []string {
	switch v := j.Needs.(type) {
	case string:
		return []string{v}
	case []any:
		out := make([]string, 0, len(v))
		for _, e := range v {
			if s, ok := e.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}
