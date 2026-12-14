// Package proxy is the Phase 16 recording proxy (REC-03): it terminates the client's TLS locally, forwards every frame to one fixed upstream over verified TLS, passes the EPP login through unrecorded, and records all other exchanges with the shared redacting record.Writer. It never disables certificate verification and never writes a TLS key log.
package proxy
