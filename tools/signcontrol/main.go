// Command signcontrol creates the keypair for the remote-stop list and signs
// control.json with it.
//
//	go run ./tools/signcontrol -gen -key control-signing.key
//	go run ./tools/signcontrol -key control-signing.key -in control.json -out control.json
//	go run ./tools/signcontrol -verify -pub <base64-public-key> -in control.json
//
// The private key never belongs in the repository: keep it offline, back it
// up, and only publish the public key (embedded in control.go).
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"github.com/xhwarp/warp-client/internal/controlsign"
)

type document struct {
	StopAll   bool     `json:"stop_all"`
	Codes     []string `json:"stopped_codes"`
	Message   string   `json:"message"`
	Signature string   `json:"signature,omitempty"`
}

func main() {
	var (
		gen    = flag.Bool("gen", false, "generate a new signing keypair")
		force  = flag.Bool("force", false, "overwrite an existing key file")
		keyF   = flag.String("key", "control-signing.key", "private key file (base64 seed)")
		inF    = flag.String("in", "control.json", "input document")
		outF   = flag.String("out", "", "output document (default: in-place)")
		verify = flag.Bool("verify", false, "verify instead of signing")
		pubF   = flag.String("pub", "", "base64 public key for -verify")
	)
	flag.Parse()

	if *gen {
		public, private, err := controlsign.Generate()
		must(err)
		if _, err := os.Stat(*keyF); err == nil && !*force {
			fatalf("%s already exists; pass -force to replace it (the old public key would stop working)", *keyF)
		}
		must(os.WriteFile(*keyF, []byte(controlsign.EncodePrivateKey(private)+"\n"), 0o600))
		fmt.Printf("wrote %s\npublic key (embed as controlPublicKeyB64):\n%s\n", *keyF, controlsign.EncodePublicKey(public))
		return
	}

	if *verify {
		if *pubF == "" {
			fatalf("-verify needs -pub <base64 public key>")
		}
		pub, err := controlsign.DecodePublicKey(*pubF)
		must(err)
		doc, err := readDoc(*inF)
		must(err)
		must(controlsign.Verify(pub, payloadOf(doc), doc.Signature))
		fmt.Printf("%s: signature OK\n", *inF)
		return
	}

	raw, err := os.ReadFile(*keyF)
	must(err)
	priv, err := controlsign.DecodePrivateKey(string(raw))
	must(err)
	doc, err := readDoc(*inF)
	must(err)
	sig, err := controlsign.Sign(priv, payloadOf(doc))
	must(err)
	doc.Signature = sig

	out := *outF
	if out == "" {
		out = *inF
	}
	data, err := json.MarshalIndent(doc, "", "  ")
	must(err)
	data = append(data, '\n')
	must(os.WriteFile(out, data, 0o644))
	fmt.Printf("%s: signed -> %s\n", *inF, out)
}

func readDoc(path string) (*document, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var doc document
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	return &doc, nil
}

func payloadOf(doc *document) controlsign.Payload {
	return controlsign.Payload{
		StopAll: doc.StopAll,
		Codes:   doc.Codes,
		Message: doc.Message,
	}
}

func must(err error) {
	if err != nil {
		fatalf("%v", err)
	}
}

func fatalf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "signcontrol: "+format+"\n", args...)
	os.Exit(1)
}
