package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestValidateReleaseRejectsUnstable(t *testing.T) {
	cases := []struct {
		name string
		rel  *releaseInfo
	}{
		{"empty tag", &releaseInfo{}},
		{"draft", &releaseInfo{Tag: "v1.0", Draft: true}},
		{"prerelease", &releaseInfo{Tag: "v1.0", Prerelease: true}},
		{"both", &releaseInfo{Tag: "v1.0", Draft: true, Prerelease: true}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := validateRelease(tc.rel); err == nil {
				t.Fatal("expected an unstable release to be rejected")
			}
		})
	}
	if err := validateRelease(&releaseInfo{Tag: "v1.2.3"}); err != nil {
		t.Fatalf("a stable release was rejected: %v", err)
	}
}

func TestUpdateAssetURLTrusted(t *testing.T) {
	good := []string{
		"https://github.com/heibu01/xehn/releases/download/v1.2.3/XEHN-1.2.3.zip",
		"https://objects.githubusercontent.com/github-production-release-asset/abc/XEHN-1.2.3.zip",
	}
	for _, u := range good {
		if err := updateAssetURLTrusted(u); err != nil {
			t.Errorf("trusted URL %q rejected: %v", u, err)
		}
	}
	bad := []string{
		"http://github.com/x.zip",           // not HTTPS
		"https://evil.example.com/x.zip",    // untrusted host
		"https://github.com.evil.com/x.zip", // lookalike host
		"https:///x.zip",                    // empty host
	}
	for _, u := range bad {
		if err := updateAssetURLTrusted(u); err == nil {
			t.Errorf("untrusted URL %q was accepted", u)
		}
	}
}

func TestParseSha256Sums(t *testing.T) {
	hashA := strings.Repeat("a", 64)
	hashB := strings.Repeat("b", 64)
	data := []byte(strings.Join([]string{
		"# a comment line",
		"",
		hashA + "  XEHN-1.2.3.zip",
		hashB + " *XEHN-1.2.3-linux.tar.gz",
		"notahex  skipped.txt",
		hashA + " file with spaces.zip",
	}, "\n"))

	m := parseSha256Sums(data)
	if m["XEHN-1.2.3.zip"] != hashA {
		t.Fatalf("normal line missing/wrong: %v", m)
	}
	if m["XEHN-1.2.3-linux.tar.gz"] != hashB {
		t.Fatalf("binary-mode (*) line wrong: %v", m)
	}
	if _, ok := m["skipped.txt"]; ok {
		t.Fatal("a non-hex hash should be skipped")
	}
	if m["file with spaces.zip"] != hashA {
		t.Fatalf("filename with spaces wrong: %v", m)
	}
}

func TestFetchReleaseFromURLRejectsUnstable(t *testing.T) {
	mk := func(body string) *httptest.Server {
		return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(body))
		}))
	}

	t.Run("prerelease rejected", func(t *testing.T) {
		srv := mk(`{"tag_name":"v1.2.3","prerelease":true,"assets":[]}`)
		defer srv.Close()
		if _, err := fetchReleaseFromURL(context.Background(), srv.URL); err == nil {
			t.Fatal("a prerelease must be rejected")
		}
	})
	t.Run("draft rejected", func(t *testing.T) {
		srv := mk(`{"tag_name":"v1.2.3","draft":true,"assets":[]}`)
		defer srv.Close()
		if _, err := fetchReleaseFromURL(context.Background(), srv.URL); err == nil {
			t.Fatal("a draft must be rejected")
		}
	})
	t.Run("stable accepted", func(t *testing.T) {
		srv := mk(`{"tag_name":"v1.2.3","assets":[{"name":"XEHN-1.2.3.zip"}]}`)
		defer srv.Close()
		rel, err := fetchReleaseFromURL(context.Background(), srv.URL)
		if err != nil {
			t.Fatalf("a stable release was rejected: %v", err)
		}
		if rel.Version() != "1.2.3" || len(rel.Assets) != 1 {
			t.Fatalf("unexpected release: %+v", rel)
		}
	})
	t.Run("non-200 errors", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNotFound)
		}))
		defer srv.Close()
		if _, err := fetchReleaseFromURL(context.Background(), srv.URL); err == nil {
			t.Fatal("a non-200 response must error")
		}
	})
}
