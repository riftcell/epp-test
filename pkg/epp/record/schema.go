package record

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"

	"gopkg.in/yaml.v3"
)

// Version is the recording format version.
const Version = 1

// Level is a redaction level.
type Level string

// Redaction levels.
const (
	LevelStrict Level = "strict"
	LevelNames  Level = "names"
	LevelNone   Level = "none"
)

// ParseLevel parses a redaction level; the empty string means strict.
func ParseLevel(s string) (Level, error) {
	switch Level(s) {
	case "", LevelStrict:
		return LevelStrict, nil
	case LevelNames:
		return LevelNames, nil
	case LevelNone:
		return LevelNone, nil
	}
	return "", fmt.Errorf("redact level %q: must be strict, names or none", s)
}

// Recording sources.
const (
	SourceImport     = "import"
	SourceMockTap    = "mock-tap"
	SourceAdapterTap = "adapter-tap"
	SourceProxy      = "proxy"
)

func validSource(s string) bool {
	switch s {
	case SourceImport, SourceMockTap, SourceAdapterTap, SourceProxy:
		return true
	}
	return false
}

// Header is the recording header.
type Header struct {
	Version       int      `yaml:"version"`
	Started       string   `yaml:"started,omitempty"`
	Source        string   `yaml:"source"`
	Tool          string   `yaml:"tool"`
	Redacted      bool     `yaml:"redacted"`
	Redaction     Level    `yaml:"redaction"`
	Pseudonymised []string `yaml:"pseudonymised,omitempty"`
	ExtURIs       []string `yaml:"ext_uris,omitempty"`
}

// Exchange is one request/response pair.
type Exchange struct {
	Seq        int    `yaml:"seq"`
	Command    string `yaml:"command"`
	ID         string `yaml:"id,omitempty"`
	IDRedacted bool   `yaml:"id_redacted,omitempty"`
	Request    string `yaml:"request"`
	Response   string `yaml:"response"`
}

// Recording is a whole recording document.
type Recording struct {
	Header    `yaml:",inline"`
	Exchanges []Exchange `yaml:"exchanges"`
}

// Parse decodes and validates a recording, reporting every problem.
func Parse(name string, data []byte) (*Recording, error) {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	var rec Recording
	if err := dec.Decode(&rec); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("%s: empty recording", name)
		}
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	var errs []error
	bad := func(prefix, format string, args ...any) {
		errs = append(errs, errors.New(prefix+fmt.Sprintf(format, args...)))
	}
	hp := name + ": "
	if rec.Version != Version {
		bad(hp, "version must be 1")
	}
	if !validSource(rec.Source) {
		bad(hp, "source must be import, mock-tap, adapter-tap or proxy")
	}
	switch rec.Redaction {
	case LevelNone:
		if rec.Redacted {
			bad(hp, "redaction none requires redacted: false")
		}
	case LevelStrict, LevelNames:
		if !rec.Redacted {
			bad(hp, "redaction strict|names requires redacted: true")
		}
	default:
		bad(hp, "redaction must be strict, names or none")
	}
	lines := exchangeLines(data)
	seen := map[int]bool{}
	for i, ex := range rec.Exchanges {
		line := 0
		if i < len(lines) {
			line = lines[i]
		}
		p := fmt.Sprintf("%s:%d: exchange seq %d: ", name, line, ex.Seq)
		if ex.Seq <= 0 {
			bad(p, "seq must be > 0")
		} else if seen[ex.Seq] {
			bad(p, "duplicate seq")
		}
		seen[ex.Seq] = true
		if ex.Command == "" {
			bad(p, "command is required")
		}
		if ex.Request == "" {
			bad(p, "request is required")
		}
		if ex.Response == "" {
			bad(p, "response is required")
		}
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	return &rec, nil
}

// LoadFile reads and parses a recording file.
func LoadFile(path string) (*Recording, error) {
	data, err := os.ReadFile(path) //nolint:gosec // operator-supplied recording path
	if err != nil {
		return nil, fmt.Errorf("record: read %s: %w", path, err)
	}
	return Parse(path, data)
}

// exchangeLines returns the YAML line of each item under the top-level exchanges key.
func exchangeLines(data []byte) []int {
	var root yaml.Node
	if err := yaml.Unmarshal(data, &root); err != nil || root.Kind != yaml.DocumentNode || len(root.Content) == 0 {
		return nil
	}
	m := root.Content[0]
	if m.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(m.Content); i += 2 {
		if m.Content[i].Value == "exchanges" && m.Content[i+1].Kind == yaml.SequenceNode {
			seq := m.Content[i+1]
			out := make([]int, len(seq.Content))
			for j, n := range seq.Content {
				out[j] = n.Line
			}
			return out
		}
	}
	return nil
}
