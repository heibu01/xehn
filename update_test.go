package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

// updateAsset must find the portable ZIP no matter what else a release carries.
func TestUpdateAssetPick(t *testing.T) {
	rel := &releaseInfo{Tag: "v1.2.3", Assets: []releaseAsset{
		{Name: "notes.txt", URL: "x"},
		{Name: "symbols.zip", URL: "https://example/symbols.zip"},
		{Name: "XEHN.1.2.3.zip", URL: "https://example/XEHN.1.2.3.zip"},
	}}
	a, ok := updateAsset(rel)
	if !ok || a.Name != "XEHN.1.2.3.zip" {
		t.Fatalf("picked %+v ok=%v", a, ok)
	}
	if rel.Version() != "1.2.3" {
		t.Fatalf("version = %q", rel.Version())
	}
	if _, ok := updateAsset(&releaseInfo{Tag: "v9"}); ok {
		t.Fatal("a release without a zip must not be installable")
	}
	// The current dash name wins over the older dot name when both exist.
	both := &releaseInfo{Tag: "v1.2.3", Assets: []releaseAsset{
		{Name: "XEHN.1.2.3.zip", URL: "old"},
		{Name: "XEHN-1.2.3.zip", URL: "new"},
	}}
	if a, ok := updateAsset(both); !ok || a.Name != "XEHN-1.2.3.zip" {
		t.Fatalf("picked %+v ok=%v", a, ok)
	}
}

func makeZip(t *testing.T, name string, body []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(body); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// extractExe has to find the program wherever the packaging put it, and must
// reject an archive that carries something else.
func TestExtractExe(t *testing.T) {
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "update.zip")
	body := append([]byte("MZ"), make([]byte, 1024)...)
	if err := os.WriteFile(zipPath, makeZip(t, "XEHN/xehn.exe", body), 0o600); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(dir, "xehn.exe")
	if err := extractExeToFile(zipPath, dst); err != nil {
		t.Fatalf("extract: %v", err)
	}
	got, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, body) {
		t.Fatal("payload differs")
	}

	bad := filepath.Join(dir, "bad.zip")
	if err := os.WriteFile(bad, makeZip(t, "XEHN/readme.txt", []byte("hi")), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := extractExeToFile(bad, dst); err == nil {
		t.Fatal("expected an error for an archive without xehn.exe")
	}
	garbage := filepath.Join(dir, "garbage.zip")
	if err := os.WriteFile(garbage, []byte("not a zip"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := extractExeToFile(garbage, dst); err == nil {
		t.Fatal("expected an error for garbage")
	}
}

// applyUpdate is the rename dance: the running image is moved aside, the staged
// file takes its name, and the backup stays until the next start cleans it.
func TestApplyUpdate(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "xehn.exe")
	if err := os.WriteFile(exe, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(exe+".new", []byte("new"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := applyUpdate(exe); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if b, _ := os.ReadFile(exe); string(b) != "new" {
		t.Fatalf("exe content = %q", b)
	}
	if b, err := os.ReadFile(exe + ".old"); err != nil || string(b) != "old" {
		t.Fatalf("backup = %q err=%v", b, err)
	}
	cleanupUpdateLeftovers(exe)
	if _, err := os.Stat(exe + ".old"); !os.IsNotExist(err) {
		t.Fatal("backup should be cleared on the next start")
	}
}

// A missing staged file must leave the working program exactly where it was.
func TestApplyUpdateRollback(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "xehn.exe")
	if err := os.WriteFile(exe, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := applyUpdate(exe); err == nil {
		t.Fatal("expected a failure without a staged file")
	}
	if b, err := os.ReadFile(exe); err != nil || string(b) != "old" {
		t.Fatalf("program was lost: %q err=%v", b, err)
	}
}

func TestVerifyUpdateDigest(t *testing.T) {
	data := []byte("update zip")
	sum := sha256.Sum256(data)
	good := "sha256:" + hex.EncodeToString(sum[:])
	if err := verifyUpdateDigest(data, good); err != nil {
		t.Fatalf("matching digest rejected: %v", err)
	}
	if err := verifyUpdateDigest(data, ""); err == nil {
		t.Fatal("empty digest should be rejected: an unverified update must not be installed")
	}
	if err := verifyUpdateDigest(data, "sha256:0000"); err == nil {
		t.Fatal("mismatched digest should be rejected")
	}
	if err := verifyUpdateDigestHex("0000", good); err == nil {
		t.Fatal("a mismatched pre-computed digest should be rejected")
	}
}
