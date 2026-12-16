package eppmock

import (
	"errors"
	"io"
	"reflect"
	"strings"
	"testing"
)

func TestProfileFileArgsAndFiles(t *testing.T) {
	p := tmpFile(t, "p.yaml")
	o := build(WithProfileFile(p))
	if err := o.validateEPP(); err != nil {
		t.Fatal(err)
	}
	if got, want := o.eppArgs(), []string{"-profile-file", "/etc/epp-mock/profile.yaml"}; !reflect.DeepEqual(got, want) {
		t.Errorf("args %v want %v", got, want)
	}
	fs := o.containerFiles()
	if len(fs) != 1 || fs[0].HostFilePath != p || fs[0].ContainerFilePath != containerProfilePath {
		t.Errorf("files %+v", fs)
	}
	if tv := o.typedValues()["profile-file"]; tv.option != "WithProfileFile" || tv.value != containerProfilePath {
		t.Errorf("typed %+v", tv)
	}
}

func TestProfileFileBytes(t *testing.T) {
	src := []byte("name: x\n")
	o := build(WithProfileFileBytes(src))
	src[0] = 'X'
	if err := o.validateEPP(); err != nil {
		t.Fatal(err)
	}
	if got := o.eppArgs(); !reflect.DeepEqual(got, []string{"-profile-file", containerProfilePath}) {
		t.Errorf("args %v", got)
	}
	fs := o.containerFiles()
	if len(fs) != 1 || fs[0].Reader == nil || fs[0].ContainerFilePath != containerProfilePath {
		t.Fatalf("files %+v", fs)
	}
	b, _ := io.ReadAll(fs[0].Reader)
	if string(b) != "name: x\n" {
		t.Errorf("content %q", b)
	}
	if tv := o.typedValues()["profile-file"]; tv.option != "WithProfileFileBytes" {
		t.Errorf("typed %+v", tv)
	}
}

func TestProfileFileValidate(t *testing.T) {
	p := tmpFile(t, "p.yaml")
	missing := p + ".nope"
	cases := []struct {
		name string
		opts []Option
		want string
		conf bool
	}{
		{"both", []Option{WithProfileFile(p), WithProfileFileBytes([]byte("a: 1"))}, "WithProfileFile vs WithProfileFileBytes", true},
		{"profile+file", []Option{WithProfile(ProfileNicat), WithProfileFile(p)}, "WithProfile and WithProfileFile", true},
		{"profile+bytes", []Option{WithProfile(ProfileNicat), WithProfileFileBytes([]byte("a: 1"))}, "WithProfile and WithProfileFile", true},
		{"stateless", []Option{WithMode(ModeStateless), WithProfileFile(p)}, "WithProfileFile requires WithMode(ModeStateful)", false},
		{"missing", []Option{WithProfileFile(missing)}, "WithProfileFile:", false},
		{"empty bytes", []Option{WithProfileFileBytes([]byte{})}, "content is empty", false},
	}
	for _, c := range cases {
		err := build(c.opts...).validateEPP()
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want contains %q", c.name, err, c.want)
			continue
		}
		if c.conf && !errors.Is(err, ErrArgConflict) {
			t.Errorf("%s: not ErrArgConflict: %v", c.name, err)
		}
	}
}

func TestProfileFileEnvConflict(t *testing.T) {
	s := settingsEnv["EPP_MOCK_PROFILE_FILE"]
	if s.option != "WithProfileFile" || s.flag != "profile-file" {
		t.Fatalf("settings row %+v", s)
	}
	if err := conflictBetween(s.kind, []source{{"EPP_MOCK_PROFILE_FILE (WithEnv)", "/other.yaml"}, {"WithProfileFile", containerProfilePath}}); !errors.Is(err, ErrArgConflict) {
		t.Errorf("want conflict, got %v", err)
	}
	if err := conflictBetween(s.kind, []source{{"EPP_MOCK_PROFILE_FILE (WithEnv)", containerProfilePath}, {"WithProfileFile", containerProfilePath}}); err != nil {
		t.Errorf("same value: %v", err)
	}
}

func TestProfileFileGate(t *testing.T) {
	for _, opt := range []string{"WithProfileFile", "WithProfileFileBytes"} {
		if err := checkImageVersion("riftcell/epp-mock:1.3.0", "1.3.0", []string{opt}); !errors.Is(err, ErrImageTooOld) {
			t.Errorf("%s 1.3.0: %v", opt, err)
		}
		if err := checkImageVersion("riftcell/epp-mock:dev", "1.4.0-dev", []string{opt}); err != nil {
			t.Errorf("%s 1.4.0-dev: %v", opt, err)
		}
	}
}
