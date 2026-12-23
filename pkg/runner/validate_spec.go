package runner

import (
	"fmt"

	"gopkg.in/yaml.v3"

	"github.com/riftcell/epp-test/pkg/registrar"
)

// ValidateSpec is the YAML `validate:` key. It is either a scalar mode applied to
// both directions (`validate: warn`) or a map (`validate: {requests: reject,
// responses: warn}`). Modes are off, warn or reject.
type ValidateSpec struct {
	Requests  registrar.ValidateMode
	Responses registrar.ValidateMode
}

func parseMode(s string) (registrar.ValidateMode, error) {
	switch registrar.ValidateMode(s) {
	case registrar.ValidateOff, registrar.ValidateWarn, registrar.ValidateReject:
		return registrar.ValidateMode(s), nil
	}
	return "", fmt.Errorf("validate: unknown mode %q (want off, warn or reject)", s)
}

// UnmarshalYAML implements yaml.Unmarshaler for the scalar-or-map form.
func (v *ValidateSpec) UnmarshalYAML(n *yaml.Node) error {
	switch n.Kind {
	case yaml.ScalarNode:
		m, err := parseMode(n.Value)
		if err != nil {
			return err
		}
		v.Requests, v.Responses = m, m
		return nil
	case yaml.MappingNode:
		// A key that is absent leaves that direction off: an explicit map only enables what it names.
		v.Requests, v.Responses = registrar.ValidateOff, registrar.ValidateOff
		for i := 0; i+1 < len(n.Content); i += 2 {
			key, val := n.Content[i].Value, n.Content[i+1]
			if val.Kind != yaml.ScalarNode {
				return fmt.Errorf("validate: %s must be a mode string", key)
			}
			m, err := parseMode(val.Value)
			if err != nil {
				return err
			}
			switch key {
			case "requests":
				v.Requests = m
			case "responses":
				v.Responses = m
			default:
				return fmt.Errorf("validate: unknown key %q (want requests or responses)", key)
			}
		}
		return nil
	case yaml.DocumentNode, yaml.SequenceNode, yaml.AliasNode:
		// not a valid shape; reported below
	}
	return fmt.Errorf("validate: want a mode or a {requests:, responses:} map")
}

// Validation converts the spec to the registrar form.
func (v *ValidateSpec) Validation() registrar.Validation {
	return registrar.Validation{Requests: v.Requests, Responses: v.Responses}
}
