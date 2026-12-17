package main

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestDPAPIAuthLifecycle(t *testing.T) {
	const token = "grid-protected-fixture"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/cluster" || r.Header.Get("Authorization") != "Bearer "+token {
			http.Error(w, "denied", 401)
			return
		}
		io.WriteString(w, `{"id":"fixture"}`)
	}))
	defer server.Close()
	a := app{in: strings.NewReader(token + "\r\n"), out: io.Discard, configDir: t.TempDir(), env: func(string) string { return "" }}
	for _, args := range [][]string{{"profile", "set", server.URL}, {"auth", "login"}, {"auth", "status"}} {
		if err := a.run(t.Context(), args); err != nil {
			t.Fatal(args, err)
		}
	}
	p, err := loadProfile(a.configDir, "default")
	if err != nil {
		t.Fatal(err)
	}
	ciphertext, err := os.ReadFile(p.credentialPath())
	if err != nil || bytes.Contains(ciphertext, []byte(token)) {
		t.Fatal("plaintext or missing credential", err)
	}
	wrong := p
	wrong.origin = "http://127.0.0.1:55053"
	if _, err := wrong.protect(ciphertext, false); err == nil {
		t.Fatal("credential decrypted under another origin")
	}
	a.in = strings.NewReader("bad-token\n")
	if err := a.run(t.Context(), []string{"auth", "login"}); err == nil {
		t.Fatal("wrong credential accepted")
	}
	if err := a.run(t.Context(), []string{"auth", "status"}); err != nil {
		t.Fatal("failed login replaced credential", err)
	}
	if err := a.run(t.Context(), []string{"auth", "logout"}); err != nil {
		t.Fatal(err)
	}
	if err := a.run(t.Context(), []string{"auth", "status"}); !errors.Is(err, errCredential) {
		t.Fatal("credential not deleted", err)
	}
}
