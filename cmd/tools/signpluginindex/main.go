// Command signpluginindex signs the static plugin index
// (goharbormaster.github.io/index/plugins.json) with the Ed25519
// key whose base64 raw seed is in PLUGIN_INDEX_SIGNING_KEY, writing
// the base64 signature to <file>.sig next to it. The CLI verifies
// that signature against its compiled public key before trusting
// the index (see internal/cmd/pluginindex.go).
//
//	go run ./cmd/tools/signpluginindex -genkey    # print a new key pair
//	go run ./cmd/tools/signpluginindex site/index/plugins.json
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"flag"
	"fmt"
	"os"
	"strings"
)

func main() {
	genkey := flag.Bool("genkey", false, "print a new signing key pair and exit")
	flag.Parse()
	if *genkey {
		pub, priv, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			fail(err)
		}
		fmt.Printf("PLUGIN_INDEX_SIGNING_KEY (secret, base64 seed): %s\n", base64.StdEncoding.EncodeToString(priv.Seed()))
		fmt.Printf("public key (hex, for the CLI and index/plugins.pub):   %s\n", hex.EncodeToString(pub))
		return
	}
	if flag.NArg() != 1 {
		fail(fmt.Errorf("usage: signpluginindex [-genkey] <plugins.json>"))
	}
	seed, err := base64.StdEncoding.DecodeString(strings.TrimSpace(os.Getenv("PLUGIN_INDEX_SIGNING_KEY")))
	if err != nil || len(seed) != ed25519.SeedSize {
		fail(fmt.Errorf("PLUGIN_INDEX_SIGNING_KEY must be the base64 of a %d-byte seed", ed25519.SeedSize))
	}
	path := flag.Arg(0)
	data, err := os.ReadFile(path)
	if err != nil {
		fail(err)
	}
	sig := ed25519.Sign(ed25519.NewKeyFromSeed(seed), data)
	if err := os.WriteFile(path+".sig", []byte(base64.StdEncoding.EncodeToString(sig)+"\n"), 0o644); err != nil {
		fail(err)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "signpluginindex:", err)
	os.Exit(1)
}
