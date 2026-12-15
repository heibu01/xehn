//go:build windows

package main

import (
	"strings"
	"testing"
)

// Windows really encrypts, so the stored form must carry the magic prefix and
// must not contain the plaintext, while readSecretFile still round-trips.
func TestEncryptStoredUsesDPAPIOnWindows(t *testing.T) {
	plain := []byte(`{"private_key":"secret","peer_public_key":"y"}`)
	enc, err := encryptStored(plain)
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	if !strings.HasPrefix(string(enc), secretMagic) {
		t.Fatalf("encrypted file is missing the magic prefix: %q", enc[:min(len(enc), 40)])
	}
	// Assert on "private_key", not "secret": the magic prefix literally
	// contains the word "secret", while the underscore cannot appear in the
	// base64 payload, so this can only pass if the plaintext is really gone.
	if strings.Contains(string(enc), "private_key") {
		t.Fatalf("ciphertext still contains the plaintext")
	}
	got, err := decryptStored(enc)
	if err != nil {
		t.Fatalf("decrypt: %v", err)
	}
	if string(got) != string(plain) {
		t.Fatalf("round-trip mismatch:\n got %q\nwant %q", got, plain)
	}
}

// A prefixed blob that was not produced by this user's DPAPI key must be a hard
// error, never a silent reinterpretation as a credential.
func TestDecryptStoredRejectsForeignCiphertext(t *testing.T) {
	if _, err := decryptStored([]byte(secretMagic + "AQAAANCMnd8BFdERjHoAwE/Cl+sBAAAA")); err == nil {
		t.Fatal("expected decrypt failure for foreign ciphertext")
	}
}
