//go:build !windows

package main

// Non-Windows has no single cross-desktop credential store wired in, and the
// files are already 0600. The protector is the identity so storage stays
// byte-identical to the legacy plaintext layout: nothing to migrate, nothing
// to break on upgrade, and a future Secret Service backend can slot in here
// without touching any caller.
func protectBlob(plaintext []byte) ([]byte, error)    { return plaintext, nil }
func unprotectBlob(ciphertext []byte) ([]byte, error) { return ciphertext, nil }
