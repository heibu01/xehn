package core

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
)

func TestMatchingAssetPrefersStandardBuild(t *testing.T) {
	osPart, archPart, _ := ostuple()
	needle := osPart + "-" + archPart
	r := release{TagName: "v1.19.33"}
	r.Assets = []struct {
		Name               string `json:"name"`
		BrowserDownloadURL string `json:"browser_download_url"`
		Digest             string `json:"digest"`
	}{
		{Name: "mihomo-" + needle + "-compatible-v1.19.33.zip", BrowserDownloadURL: "https://example.invalid/compatible.zip", Digest: "sha256:compatible"},
		{Name: "mihomo-" + needle + "-v1.19.33.zip", BrowserDownloadURL: "https://example.invalid/standard.zip", Digest: "sha256:standard"},
		{Name: "mihomo-" + needle + "-v1.19.33.gz", BrowserDownloadURL: "https://example.invalid/standard.gz"},
	}

	version, url, digest, err := matchingAsset(r)
	if err != nil {
		t.Fatalf("matchingAsset: %v", err)
	}
	if version != "v1.19.33" {
		t.Fatalf("version = %q, want v1.19.33", version)
	}
	if url != "https://example.invalid/standard.zip" {
		t.Fatalf("url = %q, want standard build", url)
	}
	if digest != "sha256:standard" {
		t.Fatalf("digest = %q, want sha256:standard", digest)
	}
}

func TestMatchingAssetErrorListsAssets(t *testing.T) {
	r := release{TagName: "v0.0.0"}
	r.Assets = []struct {
		Name               string `json:"name"`
		BrowserDownloadURL string `json:"browser_download_url"`
		Digest             string `json:"digest"`
	}{
		{Name: "mihomo-plan9-mips-v0.0.0.zip", BrowserDownloadURL: "https://example.invalid/x.zip"},
	}

	_, _, _, err := matchingAsset(r)
	if err == nil {
		t.Fatal("expected error for missing platform asset")
	}
	if !strings.Contains(err.Error(), "mihomo-plan9-mips-v0.0.0.zip") {
		t.Fatalf("error should list available assets, got: %v", err)
	}
}

func TestVerifyDigest(t *testing.T) {
	data := []byte("core archive")
	sum := sha256.Sum256(data)
	good := "sha256:" + hex.EncodeToString(sum[:])
	if err := verifyDigest(data, good); err != nil {
		t.Fatalf("matching digest rejected: %v", err)
	}
	if err := verifyDigest(data, ""); err != nil {
		t.Fatalf("empty digest should be accepted for compatibility: %v", err)
	}
	if err := verifyDigest(data, "sha256:0000"); err == nil {
		t.Fatal("mismatched digest should be rejected")
	}
	if err := verifyDigest(data, "md5:abc"); err == nil {
		t.Fatal("unsupported digest should be rejected")
	}
}

func TestUnpackArchiveRequiresExe(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create("readme.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte("no core here")); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := unpackArchive(buf.Bytes(), t.TempDir()); err == nil {
		t.Fatal("archive without the core executable should be rejected")
	}
}
