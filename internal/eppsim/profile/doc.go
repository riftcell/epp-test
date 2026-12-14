// Package profile holds the registry profiles of the stateful simulator (Phase 15): Go hooks plus embedded YAML
// data and an evidence ledger per profile. Named profiles are modelled on public registry documentation:
// documentation-based, not OT&E-verified.
package profile

// Regenerates the ledger tables in docs/profiles/<name>.md (D-05).
//go:generate go run ./gen
