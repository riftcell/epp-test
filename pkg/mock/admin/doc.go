// Package admin is a standard-library-only Go client for the mock server admin
// HTTP API (reset, clock, state, metrics, poll, status, faults, CA).
//
// Later phases add one method per new endpoint; a drift test fails when the
// server exposes a route that has no client method.
package admin
