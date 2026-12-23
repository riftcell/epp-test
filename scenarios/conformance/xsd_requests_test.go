//go:build unit

package conformance_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	epp_mock "github.com/riftcell/epp-test/pkg/mock/epp"
	"github.com/riftcell/epp-test/pkg/registrar"
	epp "github.com/riftcell/epp-test/pkg/registrar/epp"
	"github.com/riftcell/epp-test/pkg/runner"
)

// XSD-09: every request the Go client emits in the conformance scenarios must validate against the embedded
// schemas. The client runs in reject mode, so a schema-invalid frame is never written and fails the step.
// denic_rri*.yaml is excluded: RRI is a text protocol with no XML schema (simRows lists only the EPP scenarios).

// The scenarios run on the default sim profile, as TestSimConformance does. Registrar profiles add server-side
// policy (for example required voice or contact type) that the scenario data does not satisfy; the frames the
// generic client emits do not depend on the profile.

func TestConformanceRequestsValidate(t *testing.T) {
	strict := registrar.Validation{Requests: registrar.ValidateReject, Responses: registrar.ValidateReject}
	{
		for _, row := range simRows {
			t.Run(row.file, func(t *testing.T) {
				opts := []epp_mock.SimOption{epp_mock.WithValidateResponses(t)}
				if row.seed != "" {
					opts = append(opts, epp_mock.WithSeedYAML([]byte(row.seed)))
				}
				if row.rgp {
					opts = append(opts, epp_mock.WithRGP(true))
				}
				sim := epp_mock.NewSimServer(t, opts...)
				for _, m := range row.enqueue {
					_, err := sim.Enqueue("usr", m)
					require.NoError(t, err)
				}
				var exts []string
				if row.ext {
					exts = []string{registrar.SecDNSNS, registrar.RGPNS}
				}
				adapter := newSimAdapterExt(t, sim, exts, epp.WithValidation(strict))
				runner.RunScenarioWithOptions(t, row.file, adapter, runner.Options{NoRunIDPrefix: true, ResultName: "xsd " + row.file})
			})
		}
	}
}

// TestConformanceRequestValidationNegativeControl proves the harness would notice an invalid request.
func TestConformanceRequestValidationNegativeControl(t *testing.T) {
	sim := epp_mock.NewSimServer(t, epp_mock.WithValidateResponses(t))
	adapter := newSimAdapterExt(t, sim, nil, epp.WithValidation(registrar.Validation{Requests: registrar.ValidateReject}))
	// An empty host name is below the schema minimum; NormalizeToACE passes it through.
	_, err := adapter.CreateHost(context.Background(), registrar.HostCreateRequest{Name: ""})
	var se *registrar.SchemaError
	require.True(t, errors.As(err, &se), "got %v", err)
	assert.Equal(t, "request", se.Direction)
	// Connection remains usable.
	_, err = adapter.CheckDomain(context.Background(), "still-works.example")
	require.NoError(t, err)
}
