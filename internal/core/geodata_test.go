package core

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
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

func TestParseSHA256Sum(t *testing.T) {
	sum := strings.Repeat("ab", sha256.Size)
	got, err := parseSHA256Sum(sum + "  geosite.dat\n")
	if err != nil {
		t.Fatalf("valid line: %v", err)
	}
	if got != sum {
		t.Fatalf("got %q, want %q", got, sum)
	}

	for _, bad := range []string{"", "abc  geoip.metadb", strings.Repeat("z", sha256.Size*2)} {
		if _, err := parseSHA256Sum(bad); err == nil {
			t.Fatalf("accepted malformed checksum %q", bad)
		}
	}
}

func TestFetchToFileVerifiesSHA256(t *testing.T) {
	payload := []byte("plausible-database-payload")
	sum := sha256.Sum256(payload)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	dir := t.TempDir()
	dst := filepath.Join(dir, "geosite.dat")
	n, err := fetchToFile(context.Background(), srv.Client(), srv.URL, dst, 8, hex.EncodeToString(sum[:]))
	if err != nil {
		t.Fatalf("matching digest: %v", err)
	}
	if n != int64(len(payload)) {
		t.Fatalf("copied %d bytes, want %d", n, len(payload))
	}
	got, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(payload) {
		t.Fatal("downloaded content differs")
	}

	badDst := filepath.Join(dir, "geoip.metadb")
	if _, err := fetchToFile(context.Background(), srv.Client(), srv.URL, badDst, 8, strings.Repeat("0", sha256.Size*2)); err == nil {
		t.Fatal("mismatched digest was accepted")
	}
	for _, name := range []string{badDst, badDst + ".part"} {
		if _, err := os.Stat(name); !os.IsNotExist(err) {
			t.Fatalf("%s should have been removed", name)
		}
	}
}

func TestFetchGeoDigest(t *testing.T) {
	sum := strings.Repeat("cd", sha256.Size)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/geosite.dat.sha256sum" {
			_, _ = w.Write([]byte(sum + "  geosite.dat\n"))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	got, err := fetchGeoDigest(context.Background(), srv.Client(), srv.URL+"/geosite.dat.sha256sum")
	if err != nil {
		t.Fatalf("sidecar: %v", err)
	}
	if got != sum {
		t.Fatalf("got %q, want %q", got, sum)
	}

	if _, err := fetchGeoDigest(context.Background(), srv.Client(), srv.URL+"/missing.sha256sum"); err == nil {
		t.Fatal("missing sidecar was accepted")
	}
}
