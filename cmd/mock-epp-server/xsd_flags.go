package main

import (
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"strings"

	"github.com/riftcell/epp-test/internal/eppsim"
	"github.com/riftcell/epp-test/internal/eppxsd"
)

// Phase 37 schema-validation settings. Every default is off so a bare start keeps v1.4 behaviour.
const (
	envValidateResponses     = "EPP_MOCK_VALIDATE_RESPONSES"
	envValidateResponsesPlay = "EPP_MOCK_VALIDATE_RESPONSES_INCLUDE_REPLAY"
	envValidateRequests      = "EPP_MOCK_VALIDATE_REQUESTS"
	envXSDDir                = "EPP_MOCK_XSD_DIR"
)

// xsdOpts holds the schema-validation flag values and any environment parse error.
type xsdOpts struct {
	validateResponses *bool
	includeReplay     *bool
	validateRequests  *string
	xsdDir            *string
	envErr            error
}

// registerXSDFlags registers the schema-validation flags on fs; defaults come from the environment.
// A malformed environment value is kept in envErr and reported by validate (exit 2).
func registerXSDFlags(fs *flag.FlagSet) xsdOpts {
	var o xsdOpts
	vr, err := envBool(envValidateResponses, false)
	o.envErr = err
	ir, err2 := envBool(envValidateResponsesPlay, false)
	if o.envErr == nil {
		o.envErr = err2
	}
	o.validateResponses = fs.Bool("validate-responses", vr, "check every generated response against the embedded EPP schemas; failures are logged and counted, wire bytes never change; default from $EPP_MOCK_VALIDATE_RESPONSES, else false")
	o.includeReplay = fs.Bool("validate-responses-include-replay", ir, "also check replayed and fixture responses; needs --validate-responses; default from $EPP_MOCK_VALIDATE_RESPONSES_INCLUDE_REPLAY, else false")
	reqDefault := strings.TrimSpace(os.Getenv(envValidateRequests))
	if reqDefault == "" {
		reqDefault = "off"
	}
	o.validateRequests = fs.String("validate-requests", reqDefault, "check every request against the embedded EPP schemas: off, warn (log and count) or reject (answer 2001); default from $EPP_MOCK_VALIDATE_REQUESTS, else off")
	o.xsdDir = fs.String("xsd-dir", strings.TrimSpace(os.Getenv(envXSDDir)), "load every *.xsd in this directory as extra schemas for --validate-responses and --validate-requests; a file whose targetNamespace matches a bundled schema replaces it; an unloadable schema exits 2; default from $EPP_MOCK_XSD_DIR, else none")
	return o
}

// loadExtra builds the validator for --xsd-dir. It returns a nil validator when the flag is unset.
// Every overridden bundled namespace is logged.
func (o xsdOpts) loadExtra() (eppxsd.Validator, error) {
	dir := *o.xsdDir
	if dir == "" {
		return nil, nil //nolint:nilnil // nil validator means --xsd-dir is unset; callers test for nil
	}
	st, err := os.Stat(dir)
	if err != nil {
		return nil, fmt.Errorf("--xsd-dir: %w", err)
	}
	if !st.IsDir() {
		return nil, fmt.Errorf("--xsd-dir: %s is not a directory", dir)
	}
	v, over, err := eppxsd.NewWithExtra(os.DirFS(dir))
	if err != nil {
		return nil, fmt.Errorf("--xsd-dir: %w", err)
	}
	for _, ns := range over {
		log.Printf("mock-epp-server: --xsd-dir: %s overrides the bundled schema for namespace %s", dir, ns)
	}
	return v, nil
}

// validate rejects a malformed environment value and --validate-responses-include-replay without --validate-responses.
func (o xsdOpts) validate() error {
	if o.envErr != nil {
		return o.envErr
	}
	if _, err := eppsim.ParseValidateMode(*o.validateRequests); err != nil {
		return fmt.Errorf("invalid --validate-requests: %w", err)
	}
	if *o.includeReplay && !*o.validateResponses {
		return errors.New("--validate-responses-include-replay needs --validate-responses")
	}
	return nil
}

// apply copies the schema-validation settings into cfg.
func (o xsdOpts) apply(cfg *eppsim.Config) {
	cfg.ValidateResponses = *o.validateResponses
	cfg.ValidateReplayed = *o.includeReplay
	m, err := eppsim.ParseValidateMode(*o.validateRequests)
	if err != nil {
		m = eppsim.ValidateOff // unreachable after validate(); fail closed to no request checking
	}
	cfg.ValidateRequests = m
}

// source labels where a setting came from for the startup log: "flag", "env" or "default".
func xsdSource(given map[string]bool, name, env string) string {
	switch {
	case given[name]:
		return "flag"
	case strings.TrimSpace(os.Getenv(env)) != "":
		return "env"
	}
	return "default"
}
