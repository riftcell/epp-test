package fixture

import (
	"errors"
	"fmt"
)

// RawFixture is a programmatic sequence fixture with raw xml: steps (Phase 16 replay).
type RawFixture struct {
	Name    string
	Command string   // exact command name
	ID      string   // path.Match glob, already escaped; "" = any
	Steps   []string // full <epp> documents (templates), served in order
}

// NewRawSet validates and compiles raw sequence fixtures with the same validator as Parse; source labels errors.
func NewRawSet(source string, fx []RawFixture) (*Set, []string, error) {
	if len(fx) == 0 {
		return nil, nil, fmt.Errorf("%s: no fixtures", source)
	}
	fs := make([]Fixture, len(fx))
	for i, r := range fx {
		resp := make([]Response, len(r.Steps))
		for j, s := range r.Steps {
			resp[j] = Response{XML: s}
		}
		fs[i] = Fixture{Name: r.Name, Match: Match{Command: r.Command, ID: r.ID}, Responses: resp}
	}
	return compileFixtures(source, fs, nil, "", false)
}

// Combine layers replay fixtures after user fixtures (Phase 16 D-09: fixtures -> replay). One Set means one
// Counters index space, so Reset and per-scope counters cover both.
func Combine(user, replay *Set) (*Set, error) {
	if user == nil {
		return replay, nil
	}
	if replay == nil {
		return user, nil
	}
	seen := map[string]bool{}
	for _, c := range user.fixtures {
		seen[c.name] = true
	}
	var errs []error
	for _, c := range replay.fixtures {
		if seen[c.name] {
			errs = append(errs, fmt.Errorf("fixture %q is defined in both %s and %s", c.name, user.source, replay.source))
		}
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	return &Set{
		source:   user.source + "+" + replay.source,
		fixtures: append(append([]compiled{}, user.fixtures...), replay.fixtures...),
	}, nil
}
