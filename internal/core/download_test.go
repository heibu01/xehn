package core

import (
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
	}{
		{Name: "mihomo-" + needle + "-compatible-v1.19.33.zip", BrowserDownloadURL: "https://example.invalid/compatible.zip"},
		{Name: "mihomo-" + needle + "-v1.19.33.zip", BrowserDownloadURL: "https://example.invalid/standard.zip"},
		{Name: "mihomo-" + needle + "-v1.19.33.gz", BrowserDownloadURL: "https://example.invalid/standard.gz"},
	}

	version, url, err := matchingAsset(r)
	if err != nil {
		t.Fatalf("matchingAsset: %v", err)
	}
	if version != "v1.19.33" {
		t.Fatalf("version = %q, want v1.19.33", version)
	}
	if url != "https://example.invalid/standard.zip" {
		t.Fatalf("url = %q, want standard build", url)
	}
}

func TestMatchingAssetErrorListsAssets(t *testing.T) {
	r := release{TagName: "v0.0.0"}
	r.Assets = []struct {
		Name               string `json:"name"`
		BrowserDownloadURL string `json:"browser_download_url"`
	}{
		{Name: "mihomo-plan9-mips-v0.0.0.zip", BrowserDownloadURL: "https://example.invalid/x.zip"},
	}

	_, _, err := matchingAsset(r)
	if err == nil {
		t.Fatal("expected error for missing platform asset")
	}
	if !strings.Contains(err.Error(), "mihomo-plan9-mips-v0.0.0.zip") {
		t.Fatalf("error should list available assets, got: %v", err)
	}
}
