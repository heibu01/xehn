package controlsign

import (
	"encoding/base64"
	"strings"
	"testing"
)

func testKey(t *testing.T) (pub []byte, priv []byte) {
	t.Helper()
	public, private, err := Generate()
	if err != nil {
		t.Fatalf("Generate: %v", err)
	}
	return public, private
}

func TestSignVerifyRoundTrip(t *testing.T) {
	pub, priv := testKey(t)
	payload := Payload{StopAll: false, Codes: []string{"ABCD-EFGH-JKMN-PQRS"}, Message: "维护中"}
	sig, err := Sign(priv, payload)
	if err != nil {
		t.Fatalf("Sign: %v", err)
	}
	if err := Verify(pub, payload, sig); err != nil {
		t.Fatalf("Verify: %v", err)
	}
}

func TestVerifyRejectsTamperedPayload(t *testing.T) {
	pub, priv := testKey(t)
	payload := Payload{Codes: []string{"ABCD-EFGH-JKMN-PQRS"}}
	sig, err := Sign(priv, payload)
	if err != nil {
		t.Fatalf("Sign: %v", err)
	}

	tampered := []Payload{
		{StopAll: true, Codes: payload.Codes},
		{StopAll: false, Codes: []string{"ZZZZ-ZZZZ-ZZZZ-ZZZZ"}},
		{StopAll: false, Codes: payload.Codes, Message: "changed"},
	}
	for _, p := range tampered {
		if err := Verify(pub, p, sig); err == nil {
			t.Fatalf("tampered payload verified: %+v", p)
		}
	}
}

func TestVerifyRejectsBadSignatures(t *testing.T) {
	pub, priv := testKey(t)
	payload := Payload{}
	sig, err := Sign(priv, payload)
	if err != nil {
		t.Fatalf("Sign: %v", err)
	}

	otherPub, _ := testKey(t)
	if err := Verify(otherPub, payload, sig); err == nil {
		t.Fatal("a signature from another key verified")
	}
	if err := Verify(pub, payload, ""); err == nil {
		t.Fatal("an empty signature verified")
	}
	if err := Verify(pub, payload, "not base64!"); err == nil {
		t.Fatal("malformed base64 verified")
	}
	short := base64.StdEncoding.EncodeToString([]byte("short"))
	if err := Verify(pub, payload, short); err == nil {
		t.Fatal("a short signature verified")
	}
}

// nil and empty stopped_codes are the same published list; the canonical
// bytes must not depend on which spelling a hand-edit produced.
func TestCanonicalTreatsNilAndEmptyCodesAlike(t *testing.T) {
	a, err := Canonical(Payload{StopAll: false, Codes: nil})
	if err != nil {
		t.Fatal(err)
	}
	b, err := Canonical(Payload{StopAll: false, Codes: []string{}})
	if err != nil {
		t.Fatal(err)
	}
	if string(a) != string(b) {
		t.Fatalf("canonical bytes differ: %q vs %q", a, b)
	}
	if !strings.Contains(string(a), `"stopped_codes":[]`) {
		t.Fatalf("empty code list did not render as []: %s", a)
	}
}

func TestKeyEncodingRoundTrip(t *testing.T) {
	pub, priv := testKey(t)

	priv2, err := DecodePrivateKey(EncodePrivateKey(priv))
	if err != nil {
		t.Fatalf("DecodePrivateKey: %v", err)
	}
	if string(priv2) != string(priv) {
		t.Fatal("private key changed across encoding")
	}
	pub2, err := DecodePublicKey(EncodePublicKey(pub))
	if err != nil {
		t.Fatalf("DecodePublicKey: %v", err)
	}
	if string(pub2) != string(pub) {
		t.Fatal("public key changed across encoding")
	}
	if _, err := DecodePublicKey("not base64!"); err == nil {
		t.Fatal("malformed public key decoded")
	}
	if _, err := DecodePrivateKey(base64.StdEncoding.EncodeToString([]byte("too short"))); err == nil {
		t.Fatal("short private key decoded")
	}
}
