package eppmock

import (
	_ "embed"
	"fmt"
	"strconv"
	"strings"
	"time"
)

//go:embed settings.txt
var settingsRaw string

type kind string

const (
	kindString   kind = "string"
	kindBool     kind = "bool"
	kindDuration kind = "duration"
	kindRFC3339  kind = "rfc3339"
	kindSecret   kind = "secret"
)

// setting is one row of settings.txt: a server flag, its env var and the typed option owning both.
type setting struct {
	flag, env, option string
	kind              kind
}

var (
	settings     = parseSettings(settingsRaw)
	settingsFlag = indexSettings(func(s setting) string { return s.flag })
	settingsEnv  = indexSettings(func(s setting) string { return s.env })
)

func parseSettings(raw string) []setting {
	var out []setting
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Fields(line)
		if len(f) != 4 {
			panic("eppmock: bad settings.txt row: " + line)
		}
		out = append(out, setting{flag: f[0], env: f[1], option: f[2], kind: kind(f[3])})
	}
	return out
}

func indexSettings(key func(setting) string) map[string]setting {
	m := map[string]setting{}
	for _, s := range settings {
		if k := key(s); k != "-" {
			m[k] = s
		}
	}
	return m
}

// source is one place a setting value came from.
type source struct{ label, value string }

// normalize returns a canonical form of raw for kind k; ok is false when raw does not parse.
func normalize(k kind, raw string) (string, bool) {
	switch k {
	case kindDuration:
		d, err := time.ParseDuration(strings.TrimSpace(raw))
		if err != nil {
			return raw, false
		}
		return d.String(), true
	case kindBool:
		b, err := strconv.ParseBool(strings.TrimSpace(raw))
		if err != nil {
			return raw, false
		}
		return strconv.FormatBool(b), true
	case kindRFC3339:
		t, err := time.Parse(time.RFC3339, strings.TrimSpace(raw))
		if err != nil {
			return raw, false
		}
		return t.UTC().Format(time.RFC3339), true
	default:
		return raw, true
	}
}

// parseArgs extracts the values of table flags from a server command line.
// Parsing stops at "--"; flags not in the table are ignored.
func parseArgs(args []string) map[string]source {
	out := map[string]source{}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			break
		}
		if !strings.HasPrefix(a, "-") || a == "-" {
			continue
		}
		name := strings.TrimPrefix(strings.TrimPrefix(a, "-"), "-")
		val, hasVal := "", false
		if j := strings.Index(name, "="); j >= 0 {
			name, val, hasVal = name[:j], name[j+1:], true
		}
		s, ok := settingsFlag[name]
		if !ok {
			continue
		}
		switch {
		case hasVal:
		case s.kind == kindBool:
			val = "true"
		case i+1 < len(args):
			i++
			val = args[i]
		}
		out[name] = source{label: "WithArgs -" + name, value: val}
	}
	return out
}

// conflictBetween compares every pair of sources after normalization and errors on the first difference.
func conflictBetween(k kind, srcs []source) error {
	for i := 0; i < len(srcs); i++ {
		for j := i + 1; j < len(srcs); j++ {
			a, b := srcs[i], srcs[j]
			av, aok := normalize(k, a.value)
			bv, bok := normalize(k, b.value)
			if aok && bok && av == bv {
				continue
			}
			if !aok || !bok {
				// Unparsable values never count as equal unless textually identical.
				if a.value == b.value {
					continue
				}
			}
			if k == kindSecret {
				return fmt.Errorf("%w: %s vs %s: values differ", ErrArgConflict, a.label, b.label)
			}
			return fmt.Errorf("%w: %s vs %s: %q != %q", ErrArgConflict, a.label, b.label, av, bv)
		}
	}
	return nil
}
