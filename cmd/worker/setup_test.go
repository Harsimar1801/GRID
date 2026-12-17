package main

import (
	"bytes"
	"io"
	"log/slog"
	"strings"
	"testing"
)

func TestSetupRequiresApproval(t *testing.T) {
	t.Chdir(t.TempDir())
	defer slog.SetDefault(slog.Default())
	for _, action := range []string{"setup-pair", "setup-check", "setup-login", "setup-unlogin", "setup-prepare", "setup-discover", "setup-test", "setup-wsl", "setup-docker"} {
		var out bytes.Buffer
		r, w := io.Pipe()
		code := strings.Repeat("X", 26)
		body := "{\"action\":\"" + action + "\",\"code\":\"" + code + "\"}\n"
		ok := desktop(io.MultiReader(strings.NewReader(body), r), &out)
		r.Close()
		w.Close()
		if ok || strings.Contains(out.String(), code) {
			t.Fatal(action)
		}
	}
}
func TestDiagnosticRejectsPublicAddress(t *testing.T) {
	var r desktopRequest
	r.Action = "setup-test"
	r.Consent = true
	r.Settings.Address = "203.0.113.1:55051"
	if e := setup(t.Context(), r); e == nil || !strings.Contains(e.Error(), "private IPv4") {
		t.Fatal("invalid diagnostic destination")
	}
}
