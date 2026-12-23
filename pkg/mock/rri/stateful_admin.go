package rri

import (
	"context"
	"net"
	"net/http"

	"github.com/riftcell/epp-test/internal/adminhttp"
	"github.com/riftcell/epp-test/internal/rrisim"
	"github.com/riftcell/epp-test/internal/rrisim/rriadmin"
	"github.com/riftcell/epp-test/internal/rrisim/rrimetrics"
)

// statefulCtl adds the optional metrics route to the registry-backed Controller.
type statefulCtl struct {
	*rrisim.Registry
	s *Stateful
}

// MetricsHandler serves the Prometheus text, refreshing the registry gauges on each scrape.
func (c statefulCtl) MetricsHandler() http.Handler {
	return c.s.metrics.RefreshHandler(func(m *rrimetrics.Metrics) {
		domains, depth := 0, 0
		if st, err := c.s.reg.State(); err == nil && st != nil {
			domains = len(st.Domains)
			for _, q := range st.Queues {
				depth += len(q)
			}
		}
		m.SetGauges(domains, depth, c.s.reg.Now())
	})
}

// AdminServer is a running admin API listener of a Stateful server.
type AdminServer struct{ srv *adminhttp.Server }

// Addr returns the bound admin listen address.
func (a *AdminServer) Addr() string { return a.srv.Addr() }

// Shutdown stops the admin listener.
func (a *AdminServer) Shutdown(ctx context.Context) error { return a.srv.Shutdown(ctx) } //nolint:wrapcheck // thin delegate

// ServeAdmin starts the token-protected admin API on addr. A non-loopback bind needs a token.
func (s *Stateful) ServeAdmin(addr, token string) (*AdminServer, error) {
	ln, err := adminhttp.Listen(addr, token, "RRI_MOCK_ADMIN_TOKEN")
	if err != nil {
		return nil, err //nolint:wrapcheck // self-describing
	}
	return s.ServeAdminListener(ln, token), nil
}

// ServeAdminListener serves the admin API on an existing listener.
func (s *Stateful) ServeAdminListener(ln net.Listener, token string) *AdminServer {
	h := rriadmin.New(statefulCtl{Registry: s.reg, s: s}, adminhttp.Options{Token: token, Logf: s.logf})
	return &AdminServer{srv: adminhttp.Serve(ln, h, s.logf)}
}
