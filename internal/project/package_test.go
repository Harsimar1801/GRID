package project

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
)

func TestApproval(t *testing.T) {
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	m := Manifest{Runtime, "sha256:" + strings.Repeat("a", 64), "amount", []string{"cpu1"}}
	raw, _ := json.Marshal(m)
	signed, err := Sign(raw, key.Seed())
	if err != nil {
		t.Fatal(err)
	}
	signer := hex.EncodeToString(pub)
	p, err := Verify(signed, signer)
	if err != nil {
		t.Fatal(err)
	}
	if !p.Authorize("cpu1", Runtime, p.ID(), p.Operation()) || len(p.ID()) != 64 {
		t.Fatal("valid approval rejected")
	}
	var disabled *Package
	if disabled.Authorize("cpu1", "python", "", nil) || p.Authorize("cpu1", "unknown", "", nil) ||
		disabled.Authorize("cpu1", Runtime, "", nil) || !disabled.Authorize("cpu1", "dataset.predefined.v1", "", nil) ||
		p.Authorize("cpu2", Runtime, p.ID(), p.Operation()) || p.Authorize("cpu1", Runtime, "", p.Operation()) ||
		p.Authorize("cpu1", Runtime, p.ID(), []byte(`{"kind":"text.lines"}`)) || p.Authorize("cpu1", "dataset.predefined.v1", p.ID(), p.Operation()) {
		t.Fatal("approval mismatch accepted")
	}
	for _, bad := range [][]byte{bytes.ReplaceAll(signed, []byte("amount"), []byte("price")), append(signed, '0'), bytes.Repeat([]byte(" "), maxSize+1)} {
		if _, err = Verify(bad, signer); err == nil {
			t.Error("invalid signature or encoding accepted")
		}
	}
	if _, err = Verify(signed, strings.Repeat("0", 64)); err == nil {
		t.Fatal("wrong public key")
	}
	for _, bad := range []string{
		strings.Replace(string(raw), "amount", "../data", 1),
		strings.Replace(string(raw), Runtime, "other", 1),
		strings.Replace(string(raw), "sha256:", "tag:", 1),
		strings.Replace(string(raw), `"cpu1"`, `"cpu1","cpu1"`, 1),
		`{"runtime":"other",` + string(raw[1:]),
		`{"command":"x",` + string(raw[1:]),
	} {
		if _, err = Sign([]byte(bad), key.Seed()); err == nil {
			t.Error("unsupported grant", bad)
		}
	}
}
