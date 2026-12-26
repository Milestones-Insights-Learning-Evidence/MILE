package main

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Milestones-Insights-Learning-Evidence/MILE/app"
)

func TestStartsMILEWithABridgeFromAnotherModule(t *testing.T) {
	// serve refuses to start without a migrated database it can reach as the
	// application role; fail with the remedy rather than a connection error.
	if os.Getenv("MILE_DATABASE_URL") == "" && os.Getenv("MILE_DATABASE_URL_FILE") == "" {
		t.Fatal("this test starts `mile serve`, which needs a migrated PostgreSQL database: " +
			"run `make db-up migrate`, then load deploy/dev.env (set -a; . deploy/dev.env; set +a) so MILE_DATABASE_URL is set")
	}

	var out bytes.Buffer
	if err := app.Run(context.Background(), []string{"version"}, &out, io.Discard, options); err != nil {
		t.Fatal(err)
	}
	if want := "mile extension-test (extension-test)\n"; out.String() != want {
		t.Fatalf("version output = %q; want %q", out.String(), want)
	}

	addr := freeLoopbackAddr(t)
	t.Setenv("MILE_HTTP_ADDR", addr)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- app.Run(ctx, []string{"serve"}, io.Discard, io.Discard, options) }()
	base := "http://" + addr
	waitUntilReady(t, base, done)

	if status, body := get(t, base+"/extension-test"); status != http.StatusOK || body != "registered through the bridge\n" {
		t.Errorf("extension route: status %d, body %q", status, body)
	}
	if status, _ := get(t, base+"/healthz"); status != http.StatusOK {
		t.Errorf("core route /healthz: status %d", status)
	}
	if status, body := get(t, base+"/readyz"); status != http.StatusOK || !strings.Contains(body, `"scope":"database"`) {
		t.Errorf("/readyz: status %d, body %q; want 200 with the database in scope", status, body)
	}
	_, metrics := get(t, base+"/metrics")
	if want := `mile_build_info{edition="extension-test",version="extension-test"} 1`; !strings.Contains(metrics, want) {
		t.Errorf("metrics do not contain %s", want)
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("serve did not stop cleanly: %v", err)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("serve did not stop within 15 seconds of cancellation")
	}
}

// freeLoopbackAddr asks the operating system for an unused loopback port.
// MILE rejects port 0, so the test cannot let the server pick one itself.
func freeLoopbackAddr(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	return addr
}

func waitUntilReady(t *testing.T, base string, done <-chan error) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case err := <-done:
			t.Fatalf("serve stopped before it was ready: %v", err)
		default:
		}
		if resp, err := http.Get(base + "/healthz"); err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("serve did not become ready within 10 seconds")
}

func get(t *testing.T, url string) (int, string) {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, string(body)
}
