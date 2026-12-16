//go:build docker

package eppmock_test

import (
	"archive/tar"
	"bytes"
	"context"
	"io"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"

	"github.com/riftcell/epp-test/testcontainers/eppmock"
)

const recPath = "/var/lib/epp-mock/rec/recording.yaml"

// TestRecordPathSurvivesStop checks that a recording written to the image's writable
// directory survives a graceful stop, is mode 0600 and carries the recording header.
func TestRecordPathSurvivesStop(t *testing.T) {
	testcontainers.SkipIfProviderIsNotHealthy(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	c, err := eppmock.RunEPP(ctx, eppmock.WithImage(testImage(t)), eppmock.WithArgs("-record", recPath, "-redact", "strict"))
	if c != nil {
		testcontainers.CleanupContainer(t, c)
	}
	if err != nil {
		t.Fatalf("RunEPP: %v", err)
	}
	addr, err := c.Addr(ctx)
	if err != nil {
		t.Fatal(err)
	}
	conn := dialEPP(t, addr)
	readEPPFrame(t, conn)

	timeout := 10 * time.Second
	if err := c.Stop(ctx, &timeout); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	rc, err := c.CopyFileFromContainer(ctx, recPath)
	if err != nil {
		t.Fatalf("CopyFileFromContainer: %v", err)
	}
	data, err := io.ReadAll(rc)
	if cerr := rc.Close(); cerr != nil {
		t.Logf("close: %v", cerr)
	}
	if err != nil || len(data) == 0 {
		t.Fatalf("read recording: len=%d err=%v", len(data), err)
	}
	if !strings.Contains(string(data), "version:") {
		t.Errorf("recording lacks header key version:\n%s", data)
	}

	out, err := exec.CommandContext(ctx, "docker", "cp", c.GetContainerID()+":"+recPath, "-").Output()
	if err != nil {
		t.Fatalf("docker cp: %v", err)
	}
	hdr, err := tar.NewReader(bytes.NewReader(out)).Next()
	if err != nil {
		t.Fatalf("tar header: %v", err)
	}
	if hdr.Mode&0o777 != 0o600 {
		t.Errorf("mode = %o, want 600", hdr.Mode&0o777)
	}
}

func TestRecordingDocker(t *testing.T) {
	testcontainers.SkipIfProviderIsNotHealthy(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	c, err := eppmock.RunEPP(ctx, eppmock.WithImage(testImage(t)), eppmock.WithMode(eppmock.ModeStateful),
		eppmock.WithAdmin(), eppmock.WithRecord(eppmock.RecordRedact(eppmock.RedactStrict)))
	if c != nil {
		testcontainers.CleanupContainer(t, c)
	}
	if err != nil {
		t.Fatalf("RunEPP: %v", err)
	}
	addr, err := c.Addr(ctx)
	if err != nil {
		t.Fatal(err)
	}
	const secret = "Zq9-distinct-secret-pw"
	conn := dialEPP(t, addr)
	readEPPFrame(t, conn)
	writeEPPFrame(t, conn, `<?xml version="1.0" encoding="UTF-8"?><epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><command><login><clID>rec-user</clID><pw>`+secret+`</pw><options><version>1.0</version><lang>en</lang></options><svcs><objURI>urn:ietf:params:xml:ns:domain-1.0</objURI></svcs></login><clTRID>t1</clTRID></command></epp>`)
	readEPPFrame(t, conn)
	writeEPPFrame(t, conn, `<?xml version="1.0" encoding="UTF-8"?><epp xmlns="urn:ietf:params:xml:ns:epp-1.0"><command><check><domain:check xmlns:domain="urn:ietf:params:xml:ns:domain-1.0"><domain:name>example.test</domain:name></domain:check></check><clTRID>t2</clTRID></command></epp>`)
	readEPPFrame(t, conn)

	rec, err := c.Recording(ctx)
	if err != nil {
		t.Fatalf("Recording: %v", err)
	}
	if !strings.Contains(string(rec), "version:") {
		t.Errorf("recording lacks header:\n%s", rec)
	}
	if strings.Contains(string(rec), secret) {
		t.Error("login password appears in strict recording")
	}
	again, err := c.Recording(ctx)
	if err != nil || !bytes.Equal(again, rec) {
		t.Errorf("second Recording differs: err=%v", err)
	}
	if err := c.Reset(ctx); err == nil {
		t.Error("admin helper after Recording succeeded, want error")
	}
}
