//go:build !windows

package main

import (
	"encoding/base64"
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

// With a no-op protector the "ciphertext" inside the magic envelope equals the
// plaintext, so this exercises the full magic-strip + base64-decode chain
// without needing a Windows host.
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
