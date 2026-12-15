package main

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// On non-Windows the protector is the identity, so encryptStored must leave
// the file prefix-free plaintext: storage stays byte-identical to today and
// every existing reader keeps working unchanged.
func TestEncryptStoredIsPlaintextWithoutProtector(t *testing.T) {
	plain := []byte(`{"private_key":"x","peer_public_key":"y"}`)
	got, err := encryptStored(plain)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(plain) {
		t.Fatalf("identity protector must return input unchanged, got %q", got)
	}
	if strings.Contains(string(got), secretMagic) {
		t.Fatalf("identity protector must not add the magic prefix")
	}
}

// decryptStored must pass legacy plaintext (no magic prefix) through untouched
// — this is the migration path for every account file written before
// encryption existed, and for every file on a no-op protector platform.
func TestDecryptStoredPassesPlaintext(t *testing.T) {
	plain := []byte(`{"private_key":"x"}`)
	got, err := decryptStored(plain)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(plain) {
		t.Fatalf("plaintext round-trip changed: %q", got)
	}
}

// The encrypted format is magic + base64(ciphertext). With a no-op protector
// the "ciphertext" equals the plaintext, so this exercises the full
// magic-strip + base64-decode + unprotect chain on every platform, including
// Linux where the real DPAPI backend cannot run.
func TestDecryptStoredReadsEncryptedFormat(t *testing.T) {
	plain := []byte(`{"private_key":"secret","peer_public_key":"y"}`)
	enc := secretMagic + base64.StdEncoding.EncodeToString(plain)
	got, err := decryptStored([]byte(enc))
	if err != nil {
		t.Fatalf("decrypt: %v", err)
	}
	if string(got) != string(plain) {
		t.Fatalf("decrypt mismatch:\n got %q\nwant %q", got, plain)
	}
}

// A prefixed file with broken base64 is a hard error, not a silent fallback to
// "parse the ciphertext as JSON".
func TestDecryptStoredRejectsMalformed(t *testing.T) {
	if _, err := decryptStored([]byte(secretMagic + "not-base64!!!")); err == nil {
		t.Fatal("expected error for malformed encrypted payload")
	}
}

// End-to-end through the file chokepoint: writeSecretFile then readSecretFile
// round-trips, and a hand-crafted legacy plaintext file is still readable.
func TestSecretFileRoundTripAndLegacyFallback(t *testing.T) {
	dir := t.TempDir()
	encPath := filepath.Join(dir, "account.json")
	plaintext := []byte(`{"private_key":"k","peer_public_key":"p","i_p":"1.2.3.4"}`)

	if err := writeSecretFile(encPath, plaintext, 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := readSecretFile(encPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(plaintext) {
		t.Fatalf("round-trip mismatch:\n got %q\nwant %q", got, plaintext)
	}

	// A plaintext file written straight to disk (no magic) must read back as
	// plaintext — the whole point of the prefix-free fallback.
	legacyPath := filepath.Join(dir, "legacy.json")
	if err := os.WriteFile(legacyPath, plaintext, 0o600); err != nil {
		t.Fatal(err)
	}
	got2, err := readSecretFile(legacyPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(got2) != string(plaintext) {
		t.Fatalf("legacy plaintext fallback changed content: %q", got2)
	}
}
