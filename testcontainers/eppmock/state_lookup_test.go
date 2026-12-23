package eppmock

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
)

const lookupState = `{"domains":[{"name":"example.test","clID":"reg-a"}],"hosts":[{"name":"ns1.example.test"}],"contacts":[{"id":"CON1"}]}`

func checkStateRequest(t *testing.T, rec *recorded) {
	t.Helper()
	if rec.method != "GET" || rec.path != "/state" || rec.rawQuery != "registrar=reg-a" || rec.auth != "Bearer tok" {
		t.Fatalf("bad request: %+v", rec)
	}
}

func TestDomainLookup(t *testing.T) {
	c, rec := adminServer(t, 200, lookupState)
	raw, found, err := c.LookupDomain(context.Background(), "reg-a", "EXAMPLE.test.")
	if err != nil || !found {
		t.Fatalf("found=%v err=%v", found, err)
	}
	var d struct {
		ClID string `json:"clID"`
	}
	if err := json.Unmarshal(raw, &d); err != nil || d.ClID != "reg-a" {
		t.Fatalf("raw=%s err=%v", raw, err)
	}
	checkStateRequest(t, rec)
}

func TestHostLookup(t *testing.T) {
	c, rec := adminServer(t, 200, lookupState)
	_, found, err := c.LookupHost(context.Background(), "reg-a", "NS1.Example.test.")
	if err != nil || !found {
		t.Fatalf("found=%v err=%v", found, err)
	}
	checkStateRequest(t, rec)
}

func TestContactLookupExact(t *testing.T) {
	c, _ := adminServer(t, 200, lookupState)
	if _, found, err := c.LookupContact(context.Background(), "reg-a", "CON1"); err != nil || !found {
		t.Fatalf("found=%v err=%v", found, err)
	}
	if _, found, err := c.LookupContact(context.Background(), "reg-a", "con1"); err != nil || found {
		t.Fatalf("lower-case id must not match: found=%v err=%v", found, err)
	}
}

func TestLookupNotFound(t *testing.T) {
	c, _ := adminServer(t, 200, lookupState)
	raw, found, err := c.LookupDomain(context.Background(), "reg-a", "nope.test")
	if err != nil || found || raw != nil {
		t.Fatalf("raw=%s found=%v err=%v", raw, found, err)
	}
	if _, _, err := c.LookupDomain(context.Background(), "reg-a", ""); err == nil {
		t.Fatal("want error for empty name")
	}
}

func TestLookupAdminDisabled(t *testing.T) {
	c := &EPPContainer{}
	if _, _, err := c.LookupDomain(context.Background(), "reg-a", "x.test"); !errors.Is(err, ErrAdminDisabled) {
		t.Fatalf("err = %v", err)
	}
}

func TestLookupImageTooOld(t *testing.T) {
	c, _ := adminServer(t, 200, lookupState)
	c.labelKnown, c.imageLabel, c.image = true, "1.4.0", "x"
	if _, _, err := c.LookupHost(context.Background(), "reg-a", "ns1.example.test"); !errors.Is(err, ErrImageTooOld) {
		t.Fatalf("err = %v", err)
	}
}
