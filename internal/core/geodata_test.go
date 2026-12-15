package core

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// GeoDataReady is the gate the settings page uses to offer the "bypass
// mainland" preset, so it has to reject a truncated download: a present but
// empty geosite.dat fails mihomo's config exactly like a missing one, only
// later and with a much worse message.
func TestGeoDataReady(t *testing.T) {
	dir := t.TempDir()

	if GeoDataReady(dir) {
		t.Fatal("empty dir reported ready")
	}

	write := func(name string, size int) {
		if err := os.WriteFile(filepath.Join(dir, name), make([]byte, size), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// Both present but too small: a failed download that left .part content.
	write("geosite.dat", 1024)
	write("geoip.metadb", 1024)
	if GeoDataReady(dir) {
		t.Fatal("truncated files reported ready")
	}

	write("geosite.dat", 600*1024)
	if GeoDataReady(dir) {
		t.Fatal("ready with geoip.metadb still truncated")
	}

	write("geoip.metadb", 600*1024)
	if !GeoDataReady(dir) {
		t.Fatal("complete pair reported not ready")
	}

	// geoip.dat is the legacy name; the client accepts it, the core helper
	// only knows the metadb one.
	if err := os.Remove(filepath.Join(dir, "geoip.metadb")); err != nil {
		t.Fatal(err)
	}
	if GeoDataReady(dir) {
		t.Fatal("missing geoip.metadb reported ready")
	}
}

// TestGeoPrimarySourceServesBothAssets is the one live check that the first
// entry in geoDataSources actually delivers both databases from a mainland
// link. It is skipped in -short mode (no network) but kept because the whole
// point of the source list is that "the first source works without a tunnel".
func TestGeoPrimarySourceServesBothAssets(t *testing.T) {
	if testing.Short() {
		t.Skip("network test")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	dir := t.TempDir()
	client := GeoHTTPClient("")
	for _, a := range geoAssets {
		dst := filepath.Join(dir, a.Name)
		n, err := fetchToFile(ctx, client, geoDataSources[0].URL(a.Name), dst, a.Min, a.Max, "")
		if err != nil {
			t.Fatalf("%s from %s: %v", a.Name, geoDataSources[0].Label, err)
		}
		if n < a.Min {
			t.Fatalf("%s: got %d bytes, below floor %d", a.Name, n, a.Min)
		}
	}
}

// A mirrored copy must match the official SHA-256 before it is installed: the
// size floor and Content-Length alone accept a corrupted file that is still
// large enough, and mihomo then fails to parse it at connect time.
func TestFetchToFileVerifiesDigest(t *testing.T) {
	body := bytes.Repeat([]byte("x"), 2048)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(body)
	}))
	defer srv.Close()

	sum := sha256.Sum256(body)
	good := hex.EncodeToString(sum[:])
	dst := filepath.Join(t.TempDir(), "geosite.dat")
	if _, err := fetchToFile(context.Background(), srv.Client(), srv.URL, dst, 512, 1<<20, good); err != nil {
		t.Fatalf("matching digest rejected: %v", err)
	}

	badDst := filepath.Join(t.TempDir(), "geoip.metadb")
	if _, err := fetchToFile(context.Background(), srv.Client(), srv.URL, badDst, 512, 1<<20, strings.Repeat("0", 64)); err == nil {
		t.Fatal("digest mismatch was accepted")
	}
	if _, err := os.Stat(badDst); err == nil {
		t.Fatal("a mismatched download was left on disk")
	}
}

func TestParseSHA256Sum(t *testing.T) {
	sum := strings.Repeat("ab", 32)
	got, err := parseSHA256Sum(sum + "  geosite.dat\n")
	if err != nil || got != sum {
		t.Fatalf("parse = %q, %v", got, err)
	}
	if _, err := parseSHA256Sum("not-a-hash"); err == nil {
		t.Fatal("a malformed sidecar was accepted")
	}
}

// A body past the per-asset cap must be rejected and must never be renamed into
// place. Without the cap a tampered mirror could stream an unbounded payload
// that only fails (or worse, silently misroutes) at the later parse step.
func TestFetchToFileRejectsOversize(t *testing.T) {
	body := bytes.Repeat([]byte("z"), 16)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(body)
	}))
	defer srv.Close()

	dst := filepath.Join(t.TempDir(), "geosite.dat")
	if _, err := fetchToFile(context.Background(), srv.Client(), srv.URL, dst, 4, 8, ""); err == nil {
		t.Fatal("an oversize download was accepted")
	}
	if _, err := os.Stat(dst); err == nil {
		t.Fatal("an oversize download was left on disk")
	}
}

// A body that matches the cap is accepted; one byte over is not.
func TestFetchToFileRespectsCapBoundary(t *testing.T) {
	for _, tc := range []struct {
		name string
		size int64
		want bool
	}{
		{"at cap", 8, true},
		{"one over", 9, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write(bytes.Repeat([]byte("x"), int(tc.size)))
			}))
			defer srv.Close()
			dst := filepath.Join(t.TempDir(), "geosite.dat")
			_, err := fetchToFile(context.Background(), srv.Client(), srv.URL, dst, 4, 8, "")
			if tc.want && err != nil {
				t.Fatalf("in-cap download rejected: %v", err)
			}
			if !tc.want && err == nil {
				t.Fatal("over-cap download accepted")
			}
		})
	}
}

// geoCheckRedirect is the fail-closed gate on redirect targets: only HTTPS
// hosts in the allowlist may be followed.
func TestGeoCheckRedirect(t *testing.T) {
	for _, host := range []string{"cdn.jsdelivr.net", "github.com", "objects.githubusercontent.com"} {
		req, _ := http.NewRequest(http.MethodGet, "https://"+host+"/x", nil)
		if err := geoCheckRedirect(req, nil); err != nil {
			t.Fatalf("allowed host %s rejected: %v", host, err)
		}
	}
	for _, target := range []string{
		"https://evil.example.com/x",
		"http://cdn.jsdelivr.net/x", // scheme downgrade
	} {
		req, _ := http.NewRequest(http.MethodGet, target, nil)
		if err := geoCheckRedirect(req, nil); err == nil {
			t.Fatalf("disallowed redirect target %s was followed", target)
		}
	}
	via := make([]*http.Request, 10)
	req, _ := http.NewRequest(http.MethodGet, "https://cdn.jsdelivr.net/x", nil)
	if err := geoCheckRedirect(req, via); err == nil {
		t.Fatal("redirect loop was not bounded")
	}
}
