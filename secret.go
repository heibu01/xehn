package main

import (
	"bytes"
	"encoding/base64"
	"errors"
	"os"
)

// secretMagic prefixes an at-rest-encrypted credential file so the reader can
// tell it apart from a legacy plaintext file and decrypt instead of trying to
// parse ciphertext as JSON. Files written before encryption existed (or on
// platforms without a protector) carry no prefix and are read verbatim.
const secretMagic = "xehn-secret-v1:"

// encryptStored prepares credential bytes for at-rest storage. On a platform
// with a protector (Windows DPAPI) the result is the magic prefix followed by
// base64(ciphertext). Everywhere else protectBlob is the identity, so the file
// is written byte-identical to today's 0600 plaintext and no migration is ever
// required on those platforms.
func encryptStored(plaintext []byte) ([]byte, error) {
	enc, err := protectBlob(plaintext)
	if err != nil {
		return nil, err
	}
	// No-op protector: keep the file plaintext and prefix-free so every
	// existing reader, hand-editor and backup copy keeps working unchanged.
	if bytes.Equal(enc, plaintext) {
		return plaintext, nil
	}
	out := make([]byte, 0, len(secretMagic)+base64.StdEncoding.EncodedLen(len(enc)))
	out = append(out, secretMagic...)
	out = base64.StdEncoding.AppendEncode(out, enc)
	return out, nil
}

// decryptStored reverses encryptStored. A file without the magic prefix is
// returned verbatim (the legacy plaintext migration path). A prefixed file
// that will not decrypt is a hard error: ciphertext must never be silently
// reinterpreted as a credential, and a failed decrypt surfaces as "fix or
// move the file" rather than a silent re-registration that loses the device.
func decryptStored(data []byte) ([]byte, error) {
	if len(data) < len(secretMagic) || string(data[:len(secretMagic)]) != secretMagic {
		return data, nil
	}
	enc, err := base64.StdEncoding.DecodeString(string(data[len(secretMagic):]))
	if err != nil {
		return nil, errors.New("secret: malformed encrypted payload: " + err.Error())
	}
	plain, err := unprotectBlob(enc)
	if err != nil {
		return nil, errors.New("secret: decrypt failed: " + err.Error())
	}
	return plain, nil
}

// readSecretFile is the single read chokepoint for credential files: it
// decrypts on the way in and falls back to plaintext for any file written
// before encryption was introduced.
func readSecretFile(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return decryptStored(data)
}

// writeSecretFile is the single write chokepoint for credential files: it
// encrypts on the way out (no-op on platforms without a protector) at the
// requested permission bits.
func writeSecretFile(path string, data []byte, perm os.FileMode) error {
	enc, err := encryptStored(data)
	if err != nil {
		return err
	}
	return os.WriteFile(path, enc, perm)
}
