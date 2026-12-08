// Package controlsign signs and verifies the published remote-stop list.
//
// The list is fetched from a branch over plain HTTPS. TLS authenticates the
// host, not the document: anyone who can write that branch (or anyone who can
// get a client to trust a proxy) could otherwise publish "stop_all": true and
// disable every install. A signature makes the document's content, not its
// URL, the thing that decides whether a client obeys it.
//
// The signature covers the canonical JSON of the payload with the signature
// field removed. Canonical here means Go's json.Marshal of the fixed struct
// below: field order, spacing and escaping are stable, so the signer and the
// verifier agree without depending on how the file happens to be indented.
package controlsign

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Payload is the signed part of control.json. Signature is deliberately not a
// field here: it must never be part of what is signed.
type Payload struct {
	StopAll bool     `json:"stop_all"`
	Codes   []string `json:"stopped_codes"`
	Message string   `json:"message"`
}

// Canonical returns the exact bytes both the signer and the client hash.
func Canonical(p Payload) ([]byte, error) {
	if p.Codes == nil {
		// A hand-edited file may write [] or omit the field. Both decode to a
		// nil slice, and json.Marshal writes null for nil. Normalise to an empty
		// non-nil slice so the signed bytes match the documented "empty list"
		// spelling and a re-marshalled verification cannot drift.
		p.Codes = []string{}
	}
	return json.Marshal(p)
}

// Sign returns the base64 signature of p under priv.
func Sign(priv ed25519.PrivateKey, p Payload) (string, error) {
	if len(priv) != ed25519.PrivateKeySize {
		return "", errors.New("controlsign: invalid private key")
	}
	msg, err := Canonical(p)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(ed25519.Sign(priv, msg)), nil
}

// Verify checks a base64 signature over p. Every failure is an error: the
// caller must treat a missing or malformed signature exactly like an
// unreachable list, not like "nobody is stopped".
func Verify(pub ed25519.PublicKey, p Payload, sigB64 string) error {
	if len(pub) != ed25519.PublicKeySize {
		return errors.New("controlsign: invalid public key")
	}
	if sigB64 == "" {
		return errors.New("controlsign: missing signature")
	}
	sig, err := base64.StdEncoding.DecodeString(sigB64)
	if err != nil {
		return fmt.Errorf("controlsign: signature is not base64: %w", err)
	}
	if len(sig) != ed25519.SignatureSize {
		return fmt.Errorf("controlsign: signature is %d bytes, want %d", len(sig), ed25519.SignatureSize)
	}
	msg, err := Canonical(p)
	if err != nil {
		return err
	}
	if !ed25519.Verify(pub, msg, sig) {
		return errors.New("controlsign: signature does not match the list")
	}
	return nil
}

// Generate mints a keypair for a new signing identity.
func Generate() (ed25519.PublicKey, ed25519.PrivateKey, error) {
	return ed25519.GenerateKey(rand.Reader)
}

// EncodePrivateKey / DecodePrivateKey use the raw 32-byte seed in base64. The
// key file is small, copyable and has no PEM parser dependency.
func EncodePrivateKey(priv ed25519.PrivateKey) string {
	return base64.StdEncoding.EncodeToString(priv.Seed())
}

func DecodePrivateKey(s string) (ed25519.PrivateKey, error) {
	seed, err := base64.StdEncoding.DecodeString(strings.TrimSpace(s))
	if err != nil {
		return nil, fmt.Errorf("controlsign: private key is not base64: %w", err)
	}
	if len(seed) != ed25519.SeedSize {
		return nil, fmt.Errorf("controlsign: private key seed is %d bytes, want %d", len(seed), ed25519.SeedSize)
	}
	return ed25519.NewKeyFromSeed(seed), nil
}

func EncodePublicKey(pub ed25519.PublicKey) string {
	return base64.StdEncoding.EncodeToString(pub)
}

func DecodePublicKey(s string) (ed25519.PublicKey, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(s))
	if err != nil {
		return nil, fmt.Errorf("controlsign: public key is not base64: %w", err)
	}
	if len(raw) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("controlsign: public key is %d bytes, want %d", len(raw), ed25519.PublicKeySize)
	}
	return ed25519.PublicKey(raw), nil
}
