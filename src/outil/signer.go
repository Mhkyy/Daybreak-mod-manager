// signer writes version.json for a release: go run ./outil <cle_privee.txt> <exe> <version> <notes.txt> <version.json>
package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
)

func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func main() {
	if len(os.Args) != 6 {
		must(fmt.Errorf("signer <clé> <exe> <version> <notes> <version.json>"))
	}
	k, err := os.ReadFile(os.Args[1])
	must(err)
	seed, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(k)))
	must(err)
	if len(seed) != ed25519.SeedSize {
		must(fmt.Errorf("clé illisible"))
	}
	exe, err := os.ReadFile(os.Args[2])
	must(err)
	v, err := strconv.Atoi(os.Args[3])
	must(err)
	n, err := os.ReadFile(os.Args[4])
	must(err)
	notes, h := strings.TrimSpace(string(n)), sha256.Sum256(exe)
	sum := hex.EncodeToString(h[:])
	sign := ed25519.Sign(ed25519.NewKeyFromSeed(seed), []byte(fmt.Sprintf("launcher-daybreak\n%d\n%s\n%d\n%s", v, sum, len(exe), notes)))
	j, err := json.MarshalIndent(map[string]any{"version": v, "sha256": sum, "size": len(exe), "notes": notes, "signature": base64.StdEncoding.EncodeToString(sign)}, "", " ")
	must(err)
	must(os.WriteFile(os.Args[5], j, 0644))
}
