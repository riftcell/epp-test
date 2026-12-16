package eppmock

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestMetricsRawBody(t *testing.T) {
	body := "epp_mock_build_info{version=\"1.4.0\"} 1\n"
	c, rec := adminServer(t, 200, body)
	got, err := c.Metrics(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != body {
		t.Fatalf("body = %q", got)
	}
	if rec.method != "GET" || rec.path != "/metrics" || rec.auth != "Bearer tok" {
		t.Fatalf("bad request: %+v", rec)
	}
}

func TestMetricsErrors(t *testing.T) {
	c, _ := adminServer(t, 401, "unauthorized")
	if _, err := c.Metrics(context.Background()); err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("401 err = %v", err)
	}
	c, _ = adminServer(t, 404, "not found")
	if _, err := c.Metrics(context.Background()); err == nil {
		t.Fatal("want 404 error")
	}
}

func TestMetricsImageGate(t *testing.T) {
	c, rec := adminServer(t, 200, "x")
	c.image, c.imageLabel, c.labelKnown = "img", "1.3.0", true
	if _, err := c.Metrics(context.Background()); !errors.Is(err, ErrImageTooOld) {
		t.Fatalf("err = %v", err)
	}
	if rec.path != "" {
		t.Fatalf("request sent despite gate: %+v", rec)
	}
	c.imageLabel = "1.4.0-dev+abc"
	if _, err := c.Metrics(context.Background()); err != nil {
		t.Fatal(err)
	}
	if checkImageVersion("img", "1.3.0", []string{"Metrics"}) == nil || checkImageVersion("img", "1.4.0-dev+abc", []string{"Metrics"}) != nil {
		t.Fatal("checkImageVersion Metrics gate wrong")
	}
}

func TestMetricsNotEnabled(t *testing.T) {
	c := &EPPContainer{}
	if _, err := c.Metrics(context.Background()); !errors.Is(err, ErrAdminNotEnabled) {
		t.Fatalf("err = %v", err)
	}
}
