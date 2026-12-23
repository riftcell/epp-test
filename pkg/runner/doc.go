// Package runner executes YAML scenario files against a Registrar.
//
// A scenario file describes an ordered sequence of EPP or RRI operations
// with expected results. The runner drives a registrar.Registrar instance,
// captures response fields for variable interpolation, and handles t.Cleanup
// teardown in reverse dependency order.
//
// The advance_clock op (params.by, a seed offset such as "+30d" or "+1y") moves the
// registry's virtual clock through Options.Clock; without that hook the step fails
// rather than passing silently. A scenario may list the ledger rules it exercises
// under a top-level covers key.
package runner
