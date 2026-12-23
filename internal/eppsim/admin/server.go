package admin

import (
	"net"

	"github.com/riftcell/epp-test/internal/adminhttp"
)

const tokenEnvHint = "EPP_MOCK_ADMIN_TOKEN"

// ValidateBind enforces D-14: loopback (localhost, 127.0.0.0/8, ::1) works with or without a token; any other
// host, including "" and unspecified addresses, needs a token. No DNS lookups.
func ValidateBind(addr, token string) error { return adminhttp.ValidateBind(addr, token, tokenEnvHint) } //nolint:wrapcheck // thin delegate; the message is already descriptive and user-facing

// Server is a running admin listener.
type Server struct{ *adminhttp.Server }

// Listen validates the bind (ValidateBind) and binds addr, failing fast. Callers that must claim the port before
// doing other work pair it with Serve.
func Listen(addr, token string) (net.Listener, error) {
	return adminhttp.Listen(addr, token, tokenEnvHint) //nolint:wrapcheck // thin delegate; the message is already descriptive and user-facing
}

// Serve serves New(c, o) on ln in a goroutine; the returned Server owns ln.
func Serve(ln net.Listener, c Controller, o Options) *Server {
	return &Server{adminhttp.Serve(ln, New(c, o), o.Logf)}
}

// Start is Listen followed by Serve.
func Start(addr string, c Controller, o Options) (*Server, error) {
	ln, err := Listen(addr, o.Token)
	if err != nil {
		return nil, err
	}
	return Serve(ln, c, o), nil
}
