package eppsim

import (
	"crypto/subtle"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"

	"gopkg.in/yaml.v3"
)

// AuthConfig configures login credential checking.
type AuthConfig struct {
	Strict bool
	Users  map[string]string // login ID -> password; copied by New
}

// Validate reports an error when strict auth has no users.
func (a AuthConfig) Validate() error {
	if a.Strict && len(a.Users) == 0 {
		return errors.New("strict auth needs at least one user: set --auth-file or EPP_MOCK_AUTH_USERS")
	}
	return nil
}

// ParseAuthMode parses the auth mode: "" or "any" is permissive, "strict" is strict.
func ParseAuthMode(s string) (bool, error) {
	switch strings.TrimSpace(s) {
	case "", "any":
		return false, nil
	case "strict":
		return true, nil
	}
	return false, fmt.Errorf("invalid auth mode %q: must be any or strict", s)
}

func addUser(users map[string]string, source string, idx int, id, pw string) error {
	if id == "" {
		return fmt.Errorf("%s entry %d: empty id", source, idx)
	}
	if pw == "" {
		return fmt.Errorf("%s entry %d: empty password", source, idx)
	}
	if _, dup := users[id]; dup {
		return fmt.Errorf("%s entry %d: duplicate id %q", source, idx, id)
	}
	users[id] = pw
	return nil
}

// ParseAuthUsers parses "id:pw,id2:pw2". The split is on the first colon of each
// entry. Passwords cannot contain ","; use --auth-file for those.
func ParseAuthUsers(source, v string) (map[string]string, error) {
	users := make(map[string]string)
	for i, entry := range strings.Split(v, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		id, pw, ok := strings.Cut(entry, ":")
		if !ok {
			return nil, fmt.Errorf("%s entry %d: missing ':' separator", source, i+1)
		}
		if err := addUser(users, source, i+1, strings.TrimSpace(id), strings.TrimSpace(pw)); err != nil {
			return nil, err
		}
	}
	return users, nil
}

type authFile struct {
	Users []struct {
		ID       string `yaml:"id"`
		Password string `yaml:"password"`
	} `yaml:"users"`
}

// LoadAuthFile reads users from a YAML file; unknown keys are rejected.
func LoadAuthFile(path string) (map[string]string, error) {
	f, err := os.Open(path) //nolint:gosec // path is operator-supplied CLI configuration
	if err != nil {
		return nil, fmt.Errorf("open auth file: %w", err)
	}
	defer f.Close() //nolint:errcheck // read-only file close, see CONVENTIONS.md §3
	dec := yaml.NewDecoder(f)
	dec.KnownFields(true)
	var af authFile
	if err := dec.Decode(&af); err != nil {
		return nil, fmt.Errorf("%s: decode: %w", path, err)
	}
	if len(af.Users) == 0 {
		return nil, fmt.Errorf("%s: no users", path)
	}
	users := make(map[string]string, len(af.Users))
	for i, u := range af.Users {
		if err := addUser(users, path, i+1, u.ID, u.Password); err != nil {
			return nil, err
		}
	}
	return users, nil
}

// MergeAuthUsers returns the union of env and file; file wins per ID. Inputs are not mutated.
func MergeAuthUsers(env, file map[string]string) map[string]string {
	out := make(map[string]string, len(env)+len(file))
	for k, v := range env {
		out[k] = v
	}
	for k, v := range file {
		out[k] = v
	}
	return out
}

// authStore holds credentials. configured is kept untouched for a later Reset
// (Phase 12, D-14); current is what check compares against and change mutates.
type authStore struct {
	mu         sync.Mutex
	strict     bool
	configured map[string]string
	current    map[string]string
}

func newAuthStore(c AuthConfig) *authStore {
	a := &authStore{
		strict:     c.Strict,
		configured: make(map[string]string, len(c.Users)),
		current:    make(map[string]string, len(c.Users)),
	}
	for k, v := range c.Users {
		a.configured[k] = v
		a.current[k] = v
	}
	return a
}

// check reports whether id/pw are acceptable. Non-strict accepts anything.
func (a *authStore) check(id, pw string) bool {
	if !a.strict {
		return true
	}
	a.mu.Lock()
	stored, ok := a.current[id]
	a.mu.Unlock()
	if !ok {
		subtle.ConstantTimeCompare([]byte(pw), []byte{})
		return false
	}
	return subtle.ConstantTimeCompare([]byte(pw), []byte(stored)) == 1
}

// change sets a new in-memory password for id (newPW on login). No-op unless strict,
// newPW is non-empty and id is known.
func (a *authStore) change(id, newPW string) {
	if !a.strict || newPW == "" {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, ok := a.current[id]; ok {
		a.current[id] = newPW
	}
}

// reset restores the configured passwords (Phase 12 D-08).
func (a *authStore) reset() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.current = make(map[string]string, len(a.configured))
	for k, v := range a.configured {
		a.current[k] = v
	}
}

// isStrict reports whether credentials are enforced.
func (a *authStore) isStrict() bool { return a.strict }

// set adds or overwrites the current password for id; configured is untouched so a reset restores it.
func (a *authStore) set(id, pw string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.current[id] = pw
}

// resetOne restores one login to its configured password; a login that was only added at runtime disappears.
func (a *authStore) resetOne(id string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if pw, ok := a.configured[id]; ok {
		a.current[id] = pw
		return
	}
	delete(a.current, id)
}
