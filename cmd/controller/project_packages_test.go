package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"grid.local/grid/internal/storage"
)

func TestProjectPackageStorage(t *testing.T) {
	cfg := storageConfig(t)
	objects, err := storage.Connect(cfg.Objects)
	if err != nil {
		t.Fatal(err)
	}
	live := start(t, cfg)
	base := "http://" + live.cfg.HTTP + "/v1/project-packages"
	request := func(method, suffix, token string, body []byte, want int) []byte {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), method, base+suffix, bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/zip")
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		data, err := io.ReadAll(res.Body)
		if err != nil || res.StatusCode != want {
			t.Fatalf("expected %d, got %d: %s (%v)", want, res.StatusCode, data, err)
		}
		return data
	}
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for path, data := range map[string]string{
		"grid.json": `{"version":1,"runtime":"python","entry_point":"main.py","inputs":[],"dependencies":[]}`,
		"main.py":   "# " + uuid.NewString(),
	} {
		w, err := z.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = io.WriteString(w, data); err != nil {
			t.Fatal(err)
		}
	}
	measure := os.Getenv(measureRuntime) == "true"
	if measure {
		// Use a stored member so the request carries about 512 KiB on the wire.
		w, err := z.CreateHeader(&zip.FileHeader{Name: "sample.txt", Method: zip.Store})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(w, strings.Repeat("benchmark input\n", 32768)); err != nil {
			t.Fatal(err)
		}
	}
	if err = z.Close(); err != nil {
		t.Fatal(err)
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(buf.Bytes()))
	key := "project-packages/v1/" + digest
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := objects.Delete(ctx, key); err != nil {
			t.Error(err)
		}
	})
	request("POST", "", "invalid", buf.Bytes(), 401)
	request("GET", "/"+digest, cfg.Token, nil, 404)
	request("POST", "", cfg.Token, []byte("bad archive"), 400)
	for range 2 {
		started := time.Now()
		response := request("POST", "", cfg.Token, buf.Bytes(), 201)
		elapsed := time.Since(started)
		var receipt struct {
			SHA    string `json:"sha256"`
			Status string `json:"status"`
		}
		if err = json.Unmarshal(response, &receipt); err != nil || receipt.SHA != digest || receipt.Status != "validated" {
			t.Fatal(string(response), err)
		}
		if measure {
			t.Logf("timing project upload=%s bytes=%d", elapsed, buf.Len())
		}
	}
	request("GET", "/"+digest, "invalid", nil, 401)
	started := time.Now()
	actual := request("GET", "/"+digest, cfg.Token, nil, 200)
	elapsed := time.Since(started)
	if !bytes.Equal(actual, buf.Bytes()) {
		t.Fatal("changed archive")
	}
	if measure {
		t.Logf("timing project download=%s bytes=%d", elapsed, len(actual))
	}
	if err = objects.Put(t.Context(), key, strings.NewReader("bad"), 3); err != nil {
		t.Fatal(err)
	}
	request("GET", "/"+digest, cfg.Token, nil, 502)
}
