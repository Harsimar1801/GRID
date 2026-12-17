package main

import (
	"crypto/ed25519"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOfflineTool(t *testing.T) {
	dir := t.TempDir()
	seed, manifest, pkg := filepath.Join(dir, "offline.key"), filepath.Join(dir, "manifest.json"), filepath.Join(dir, "project.json")
	if err := run([]string{"keygen", seed}); err != nil {
		t.Fatal(err)
	}
	if run([]string{"keygen", seed}) == nil {
		t.Fatal("overwrote seed")
	}
	secret, err := os.ReadFile(seed)
	if err != nil {
		t.Fatal(err)
	}
	public := hex.EncodeToString(ed25519.NewKeyFromSeed(secret).Public().(ed25519.PublicKey))
	data := fmt.Sprintf(`{"runtime":"grid.cpu.v1","image":"sha256:%s","column":"amount","workers":["cpu1"]}`, strings.Repeat("a", 64))
	if err = os.WriteFile(manifest, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	if err = run([]string{"sign", seed, manifest, pkg}); err != nil {
		t.Fatal(err)
	}
	if err = run([]string{"verify", public, pkg}); err != nil {
		t.Fatal(err)
	}
	if run([]string{"verify", strings.Repeat("0", 64), pkg}) == nil {
		t.Fatal("accepted wrong signer")
	}
}
