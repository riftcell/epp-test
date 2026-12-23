//go:build unit

package eppsim

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
)

func TestParseAuthMode(t *testing.T) {
	for in, want := range map[string]bool{"": false, "any": false, "strict": true} {
		got, err := ParseAuthMode(in)
		if err != nil || got != want {
			t.Errorf("ParseAuthMode(%q) = %v, %v", in, got, err)
		}
	}
	for _, in := range []string{"STRICT", "yes"} {
		if _, err := ParseAuthMode(in); err == nil || !strings.Contains(err.Error(), "must be any or strict") {
			t.Errorf("ParseAuthMode(%q) err = %v", in, err)
		}
	}
}

func TestParseAuthUsers(t *testing.T) {
	got, err := ParseAuthUsers("SRC", "reg-a:pw-a, reg-b:p:w:b,")
	if err != nil || !reflect.DeepEqual(got, map[string]string{"reg-a": "pw-a", "reg-b": "p:w:b"}) {
		t.Fatalf("got %v, %v", got, err)
	}
	if m, err := ParseAuthUsers("SRC", ""); err != nil || len(m) != 0 {
		t.Fatalf("empty: %v, %v", m, err)
	}
	for _, in := range []string{"reg-a", ":pw", "reg-a:", "reg-a:x,reg-a:y"} {
		_, err := ParseAuthUsers("SRC", in)
		if err == nil || !strings.Contains(err.Error(), "SRC entry") {
			t.Errorf("%q: err = %v", in, err)
		}
	}
}

func writeAuth(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "auth.yaml")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestLoadAuthFile(t *testing.T) {
	got, err := LoadAuthFile(writeAuth(t, "users:\n  - id: reg-a\n    password: pw-a\n"))
	if err != nil || !reflect.DeepEqual(got, map[string]string{"reg-a": "pw-a"}) {
		t.Fatalf("got %v, %v", got, err)
	}
	bad := map[string]string{
		"unknown key": "users:\n  - id: a\n    passwd: x\n",
		"missing pw":  "users:\n  - id: a\n",
		"missing id":  "users:\n  - password: a\n",
		"duplicate":   "users:\n  - {id: a, password: x}\n  - {id: a, password: y}\n",
		"empty":       "users: []\n",
	}
	for name, body := range bad {
		if _, err := LoadAuthFile(writeAuth(t, body)); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
	if _, err := LoadAuthFile(writeAuth(t, "users: []\n")); err == nil || !strings.Contains(err.Error(), "no users") {
		t.Errorf("empty err = %v", err)
	}
	if _, err := LoadAuthFile(filepath.Join(t.TempDir(), "nope.yaml")); !os.IsNotExist(unwrapAll(err)) {
		t.Errorf("missing file err = %v", err)
	}
}

func unwrapAll(err error) error {
	for {
		u, ok := err.(interface{ Unwrap() error })
		if !ok {
			return err
		}
		err = u.Unwrap()
	}
}

func TestMergeAuthUsers(t *testing.T) {
	env := map[string]string{"a": "1", "b": "2"}
	file := map[string]string{"b": "9", "c": "3"}
	got := MergeAuthUsers(env, file)
	if !reflect.DeepEqual(got, map[string]string{"a": "1", "b": "9", "c": "3"}) {
		t.Errorf("got %v", got)
	}
	if env["b"] != "2" || len(file) != 2 {
		t.Error("inputs mutated")
	}
}

func TestAuthConfigValidate(t *testing.T) {
	err := (AuthConfig{Strict: true}).Validate()
	if err == nil || !strings.Contains(err.Error(), "--auth-file") || !strings.Contains(err.Error(), "EPP_MOCK_AUTH_USERS") {
		t.Errorf("err = %v", err)
	}
	if (AuthConfig{Strict: true, Users: map[string]string{"a": "x"}}).Validate() != nil || (AuthConfig{}).Validate() != nil {
		t.Error("unexpected validation error")
	}
}

func TestAuthStoreStrict(t *testing.T) {
	a := newAuthStore(AuthConfig{Strict: true, Users: map[string]string{"reg-a": "pw-a"}})
	if !a.check("reg-a", "pw-a") || a.check("reg-a", "bad") || a.check("nobody", "pw-a") {
		t.Fatal("basic check failed")
	}
	a.change("reg-a", "new")
	if a.check("reg-a", "pw-a") || !a.check("reg-a", "new") {
		t.Fatal("change not applied")
	}
	if a.configured["reg-a"] != "pw-a" {
		t.Fatal("configured mutated")
	}
}

func TestAuthStoreAny(t *testing.T) {
	a := newAuthStore(AuthConfig{})
	a.change("x", "y")
	if !a.check("x", "y") || !a.check("q", "") {
		t.Fatal("any should accept")
	}
}

func TestNewCopiesAuthUsers(t *testing.T) {
	users := map[string]string{"a": "x"}
	s := New(Config{Auth: AuthConfig{Strict: true, Users: users}})
	users["a"] = "changed"
	if !s.auth.check("a", "x") || s.auth.check("a", "changed") {
		t.Fatal("users map not copied")
	}
}

func TestAuthStoreConcurrent(_ *testing.T) {
	a := newAuthStore(AuthConfig{Strict: true, Users: map[string]string{"a": "x"}})
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			a.check("a", "x")
			a.change("a", "x")
		}()
	}
	wg.Wait()
}

func TestAuthStoreSetAndResetOne(t *testing.T) {
	a := newAuthStore(AuthConfig{Strict: true, Users: map[string]string{"u": "pw1", "v": "pw2"}})
	a.set("u", "changed")
	a.set("new", "pw3")
	if !a.isStrict() || !a.check("u", "changed") || !a.check("new", "pw3") {
		t.Fatal("set not applied")
	}
	a.resetOne("u")
	a.resetOne("new")
	if !a.check("u", "pw1") || a.check("new", "pw3") || !a.check("v", "pw2") {
		t.Fatal("resetOne wrong")
	}
	if len(a.configured) != 2 {
		t.Fatal("configured mutated")
	}
}

func TestSetPasswordErrors(t *testing.T) {
	s := New(strictAuthCfg())
	if err := s.SetPassword("reg-a", ""); !errors.Is(err, ErrEmptyPassword) || errors.Is(err, ErrStrictAuthOff) {
		t.Fatalf("empty pw: %v", err)
	}
	if err := s.SetPassword("", "x"); !errors.Is(err, ErrEmptyLoginID) {
		t.Fatalf("empty id: %v", err)
	}
	if err := New(Config{}).SetPassword("a", "b"); !errors.Is(err, ErrStrictAuthOff) {
		t.Fatalf("non-strict: %v", err)
	}
	cfg := strictAuthCfg()
	cfg.Mode = ModeStateless
	if err := New(cfg).SetPassword("a", "b"); !errors.Is(err, ErrStrictAuthOff) {
		t.Fatalf("stateless: %v", err)
	}
}

func TestSetPasswordKeepsOpenSessions(t *testing.T) {
	s := New(strictAuthCfg())
	addr := startServer(t, s)
	c := dialServer(t, addr)
	if got := roundTrip(t, c, domLogin("reg-a", "pw-for-test-a", "", "A-1")); !strings.Contains(got, `code="1000"`) {
		t.Fatal(got)
	}
	if err := s.SetPassword("reg-a", "rotated-pw-x"); err != nil {
		t.Fatal(err)
	}
	if got := roundTrip(t, c, domCheck("x.example", "A-2")); !strings.Contains(got, `code="1000"`) {
		t.Fatal(got)
	}
	c2 := dialServer(t, addr)
	if got := roundTrip(t, c2, domLogin("reg-a", "pw-for-test-a", "", "B-1")); !strings.Contains(got, `code="2200"`) {
		t.Fatal(got)
	}
	if got := roundTrip(t, c2, domLogin("reg-a", "rotated-pw-x", "", "B-2")); !strings.Contains(got, `code="1000"`) {
		t.Fatal(got)
	}
}
