package main

import (
	"os"
	"path/filepath"
	"testing"
)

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

// A prefixed file with broken base64 is a hard error, not a silent fallback to
// "parse the ciphertext as JSON".
func TestDecryptStoredRejectsMalformed(t *testing.T) {
	if _, err := decryptStored([]byte(secretMagic + "not-base64!!!")); err == nil {
		t.Fatal("expected error for malformed encrypted payload")
	}
}

// End-to-end through the file chokepoint: writeSecretFile then readSecretFile
// round-trips on every platform (identity protector or real DPAPI), and a
// hand-crafted legacy plaintext file is still readable.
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
