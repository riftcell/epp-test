package eppmock

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"testing"
)

func TestAdminNotEnabled(t *testing.T) {
	c := &EPPContainer{}
	if _, err := c.AdminAddr(context.Background()); !errors.Is(err, ErrAdminNotEnabled) {
		t.Fatalf("AdminAddr err = %v", err)
	}
	if err := c.Reset(context.Background()); !errors.Is(err, ErrAdminNotEnabled) {
		t.Fatalf("Reset err = %v", err)
	}
}

func TestNewToken(t *testing.T) {
	a, err := newToken()
	if err != nil {
		t.Fatal(err)
	}
	b, _ := newToken()
	if !regexp.MustCompile(`^[0-9a-f]{32}$`).MatchString(a) || a == b {
		t.Fatalf("bad tokens %q %q", a, b)
	}
}

func TestRunEPPFailsBeforeDocker(t *testing.T) {
	ctx := context.Background()
	if _, err := RunEPP(ctx, WithReplayStrict()); err == nil || !strings.Contains(err.Error(), "WithReplayStrict requires WithReplay") {
		t.Fatalf("replay strict err = %v", err)
	}
	if _, err := RunEPP(ctx, WithMode(ModeStateful), WithArgs("--mode=stateless")); !errors.Is(err, ErrArgConflict) {
		t.Fatalf("conflict err = %v", err)
	}
}

func TestRunRRIRejectsEPPOnly(t *testing.T) {
	ctx := context.Background()
	if _, err := RunRRI(ctx, WithMode(ModeStateful)); !errors.Is(err, ErrEPPOnly) || !strings.Contains(err.Error(), "WithMode") {
		t.Fatalf("err = %v", err)
	}
	if _, err := RunRRI(ctx, WithSAN("x")); !errors.Is(err, ErrSANNotSupported) {
		t.Fatalf("san err = %v", err)
	}
}
