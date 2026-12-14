package eppmock

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// ErrAdminNotEnabled is returned by AdminAddr and Reset when the container was started without WithAdmin.
var ErrAdminNotEnabled = errors.New("eppmock: admin listener not enabled; start the container with WithAdmin")

// newToken returns a random 128-bit hex token (crypto/rand).
func newToken() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("eppmock: generate admin token: %w", err)
	}
	return hex.EncodeToString(b[:]), nil
}

// AdminAddr returns the host:port of the admin HTTP listener (API: /healthz,
// /reset, /clock/advance, /clock/set, /state, /info, /poll/enqueue, /status).
// A randomly generated token is not exposed; callers that need endpoints other
// than Reset should start the container with WithAdminToken.
func (c *EPPContainer) AdminAddr(ctx context.Context) (string, error) {
	if c == nil || !c.admin || c.DockerContainer == nil {
		return "", ErrAdminNotEnabled
	}
	addr, err := c.PortEndpoint(ctx, AdminPort, "")
	if err != nil {
		return "", fmt.Errorf("eppmock: admin endpoint: %w", err)
	}
	return addr, nil
}

// Reset restores the registry to the startup seed via POST /reset.
func (c *EPPContainer) Reset(ctx context.Context) (err error) {
	addr, err := c.AdminAddr(ctx)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+addr+"/reset", http.NoBody)
	if err != nil {
		return fmt.Errorf("eppmock: reset: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.adminToken)
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("eppmock: reset: %w", err)
	}
	defer func() {
		if cerr := resp.Body.Close(); cerr != nil {
			err = errors.Join(err, fmt.Errorf("eppmock: reset: close body: %w", cerr))
		}
	}()
	if resp.StatusCode != http.StatusOK {
		body, rerr := io.ReadAll(io.LimitReader(resp.Body, 512))
		if rerr != nil {
			body = []byte("<unreadable body>")
		}
		return fmt.Errorf("eppmock: reset: status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return nil
}
