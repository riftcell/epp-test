package eppmock

import (
	"context"
	"encoding/json"
	"net/http"
)

// Metrics returns the raw Prometheus text from GET /metrics on the admin listener (OBS-04, D-10). It needs WithAdmin and an image >= 1.4.0 and returns the body unparsed. The body is capped at 1 MiB by the shared admin client.
func (c *EPPContainer) Metrics(ctx context.Context) ([]byte, error) {
	if c == nil || !c.admin {
		return nil, ErrAdminDisabled
	}
	if c.labelKnown {
		if err := checkImageVersion(c.image, c.imageLabel, []string{"Metrics"}); err != nil {
			return nil, err
		}
	}
	var raw json.RawMessage
	if err := c.adminDo(ctx, http.MethodGet, "/metrics", nil, nil, &raw); err != nil {
		return nil, err
	}
	return []byte(raw), nil
}
