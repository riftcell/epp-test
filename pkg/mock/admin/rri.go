package admin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"
)

// ErrAuthInfo2NotFound is returned by RRIAuthInfo2 when the domain or its AuthInfo2 does not exist (or has expired).
var ErrAuthInfo2NotFound = errors.New("admin: no AuthInfo2 for domain")

// AuthInfo2 is the one-time transfer code of a domain in the stateful RRI mock.
type AuthInfo2 struct {
	Code    string
	Expires time.Time
}

// RRIAuthInfo2 reads the AuthInfo2 code of domain (GET /domains/{name}/authinfo2 on the RRI admin API).
func (c *Client) RRIAuthInfo2(ctx context.Context, domain string) (AuthInfo2, error) {
	b, err := c.do(ctx, http.MethodGet, "/domains/"+url.PathEscape(domain)+"/authinfo2", nil, "", nil)
	if err != nil {
		var se *StatusError
		if errors.As(err, &se) && se.Status == http.StatusNotFound {
			return AuthInfo2{}, fmt.Errorf("%w: %s", ErrAuthInfo2NotFound, domain)
		}
		return AuthInfo2{}, err
	}
	var out struct {
		Code    string `json:"code"`
		Expires string `json:"expires"`
	}
	if err := json.Unmarshal(b, &out); err != nil {
		return AuthInfo2{}, fmt.Errorf("admin: decode authinfo2: %w", err)
	}
	exp, err := time.Parse(time.RFC3339, out.Expires)
	if err != nil {
		return AuthInfo2{}, fmt.Errorf("admin: authinfo2 expires: %w", err)
	}
	return AuthInfo2{Code: out.Code, Expires: exp}, nil
}
