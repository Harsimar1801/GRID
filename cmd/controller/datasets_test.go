package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/joho/godotenv"
	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
	"grid.local/grid/internal/config"
	"grid.local/grid/internal/ingest"
	"grid.local/grid/internal/partition"
	"grid.local/grid/internal/storage"
)

func storageConfig(t *testing.T) config.Config {
	t.Helper()
	if os.Getenv("GRID_TEST_CLUSTER") != "true" {
		t.Skip("set GRID_TEST_CLUSTER with local S3 service")
	}
	c := isolated(t)
	local, _ := godotenv.Read("../../.env")
	setting := func(name string) string {
		if value, ok := os.LookupEnv(name); ok {
			return value
		}
		return local[name]
	}
	secure, err := strconv.ParseBool(setting("GRID_OBJECT_TLS"))
	if err != nil {
		t.Fatal("configure GRID_OBJECT_TLS for storage integration")
	}
	c.Objects = config.Objects{Address: setting("GRID_OBJECT_ADDR"), Access: setting("GRID_OBJECT_ACCESS"), Secret: setting("GRID_OBJECT_SECRET"), Secure: secure, Bucket: setting("GRID_OBJECT_BUCKET")}
	c.DatasetMaxFile = 80 << 10
	c.DatasetQuota = 100 << 10
	return c
}

func TestDatasetStorage(t *testing.T) {
	c := storageConfig(t)
	backend, err := minio.New(c.Objects.Address, &minio.Options{Creds: credentials.NewStaticV4(c.Objects.Access, c.Objects.Secret, ""), Secure: c.Objects.Secure, Region: "us-east-1", BucketLookup: minio.BucketLookupPath})
	if err != nil {
		t.Fatal(err)
	}
	catalog := credentialStore(t, c)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		rows, err := catalog.Pool.Query(ctx, "SELECT dataset_id::text,id::text FROM dataset_files")
		if err != nil {
			return
		} // The controller may have failed before applying migrations.
		defer rows.Close()
		for rows.Next() {
			var datasetID, fileID string
			if err := rows.Scan(&datasetID, &fileID); err != nil {
				t.Error(err)
				continue
			}
			if err := backend.RemoveObject(ctx, c.Objects.Bucket, ingest.Key(datasetID, fileID), minio.RemoveObjectOptions{}); err != nil {
				t.Error(err)
			}
		}
		if err := rows.Err(); err != nil {
			t.Error(err)
		}
	})
	fixture, err := storage.Connect(c.Objects)
	if err != nil {
		t.Fatal("construct fixture storage:", err)
	}
	if err := fixture.Prepare(t.Context()); err != nil {
		t.Fatal("prepare fixture bucket:", err)
	}
	live := start(t, c)
	base := "http://" + live.cfg.HTTP + "/v1/datasets"

	request := func(method, path, contentType string, body io.Reader, token string) (int, []byte, error) {
		req, err := http.NewRequestWithContext(t.Context(), method, base+path, body)
		if err != nil {
			return 0, nil, err
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		req.Header.Set("Content-Type", contentType)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			return 0, nil, err
		}
		defer res.Body.Close()
		content, err := io.ReadAll(res.Body)
		return res.StatusCode, content, err
	}
	check := func(method, path, token string, want int) []byte {
		t.Helper()
		code, body, err := request(method, path, "", nil, token)
		if err != nil || code != want {
			t.Fatalf("%s %s: code=%d want=%d err=%v body=%s", method, path, code, want, err, body)
		}
		return body
	}
	upload := func(format string, files ...uploadFixture) (int, []byte, error) {
		var body bytes.Buffer
		mp := multipart.NewWriter(&body)
		for _, f := range files {
			header := make(textproto.MIMEHeader)
			header.Set("Content-Disposition", fmt.Sprintf("form-data; name=%q; filename=%q", "file", f.name))
			part, err := mp.CreatePart(header)
			if err != nil {
				return 0, nil, err
			}
			if _, err = io.WriteString(part, f.body); err != nil {
				return 0, nil, err
			}
		}
		if err := mp.Close(); err != nil {
			return 0, nil, err
		}
		return request("POST", "?name=fixture&format="+format, mp.FormDataContentType(), &body, c.Token)
	}
	check("GET", "", "", 401)
	check("DELETE", "/"+uuid.NewString(), "bad", 401)
	var pic bytes.Buffer
	if err := png.Encode(&pic, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	for _, item := range []struct {
		format string
		files  []uploadFixture
	}{
		{"csv", []uploadFixture{{"a.csv", "id,name\n1,\"multi\nline\"\n"}}},
		{"jsonl", []uploadFixture{{"a.jsonl", "{\"name\":\"Grid\"}\nfalse\n"}}},
		{"text", []uploadFixture{{"a.txt", strings.Repeat("hello\n", 10_000)}}},
		{"images", []uploadFixture{{"a.png", pic.String()}, {"b.png", pic.String()}}},
	} {
		code, body, err := upload(item.format, item.files...)
		if err != nil || code != 201 {
			t.Fatalf("%s code=%d err=%v body=%s", item.format, code, err, body)
		}
		var d ingest.Dataset
		if err = json.Unmarshal(body, &d); err != nil || len(d.Files) != len(item.files) {
			t.Fatalf("metadata: %s %v", body, err)
		}
		check("GET", "/"+d.ID, c.Token, 200)
		path := "/" + d.ID + "/partitions"
		check("GET", path, "", 401)
		check("GET", path+"?target_bytes=0", c.Token, 400)
		var manifest partition.Manifest
		plan := check("GET", path+"?target_bytes=32", c.Token, 200)
		if err := json.Unmarshal(plan, &manifest); err != nil || len(manifest.Parts) == 0 {
			t.Fatal("missing manifest", err)
		}
		if !bytes.Equal(plan, check("GET", path+"?target_bytes=32", c.Token, 200)) {
			t.Fatal("unstable partition response")
		}
		if err := manifest.Parts[0].Stream(t.Context(), fixture, d.ID, io.Discard); err != nil {
			t.Fatal("S3 partition read", err)
		}
		if len(manifest.Parts) > 1 {
			last := manifest.Parts[len(manifest.Parts)-1]
			if err := last.Stream(t.Context(), fixture, d.ID, io.Discard); err != nil {
				t.Fatal("final range read", err)
			}
		}
		list := check("GET", "", c.Token, 200)
		if !bytes.Contains(list, []byte(d.ID)) {
			t.Fatal("dataset missing from listing")
		}
		for i, f := range d.Files {
			expected := item.files[i].body
			path := "/" + d.ID + "/files/" + f.ID
			check("GET", path, "", 401)
			if f.Hash != fmt.Sprintf("%x", sha256.Sum256([]byte(expected))) || f.Size != int64(len(expected)) {
				t.Fatal("bad hash or size")
			}
			if got := check("GET", path, c.Token, 200); string(got) != expected {
				t.Fatal("download did not match")
			}
			check("GET", path+"?verify=true", c.Token, 200)
		}
		f := d.Files[0]
		if item.format == "text" {
			objects, err := storage.Connect(c.Objects)
			if err != nil {
				t.Fatal(err)
			}
			changed := strings.Repeat("x", int(f.Size))
			if err = objects.Put(t.Context(), ingest.Key(d.ID, f.ID), strings.NewReader(changed), f.Size); err != nil {
				t.Fatal(err)
			}
			check("GET", "/"+d.ID+"/files/"+f.ID+"?verify=true", c.Token, 502)
			if _, _, err = request("GET", "/"+d.ID+"/files/"+f.ID, "", nil, c.Token); err == nil {
				t.Fatal("corrupt download completed")
			}
		}
		check("DELETE", "/"+d.ID, c.Token, 204)
		check("GET", "/"+d.ID, c.Token, 404)
		if _, err := backend.StatObject(t.Context(), c.Objects.Bucket, ingest.Key(d.ID, f.ID), minio.StatObjectOptions{}); minio.ToErrorResponse(err).StatusCode != 404 {
			t.Fatalf("object still exists: %v", err)
		}
	}
	for _, bad := range []struct {
		format string
		file   uploadFixture
		code   int
	}{
		{"csv", uploadFixture{"x.csv", "a,b\nx\n"}, 400},
		{"jsonl", uploadFixture{"x.jsonl", "{\n"}, 400},
		{"text", uploadFixture{"../x.txt", "hello"}, 400},
		{"text", uploadFixture{"dir\\x.txt", "hello"}, 400},
		{"text", uploadFixture{"CON.txt", "hello"}, 400},
		{"text", uploadFixture{"x.txt", "\xff"}, 400},
		{"images", uploadFixture{"x.png", "not a picture"}, 400},
		{"images", uploadFixture{"x.jpg", pic.String()}, 400},
		{"zip", uploadFixture{"x.zip", "archive"}, 400},
		{"text", uploadFixture{"x.txt", strings.Repeat("a", int(c.DatasetMaxFile)+1)}, 413},
	} {
		code, _, err := upload(bad.format, bad.file)
		if err != nil || code != bad.code {
			t.Fatalf("invalid %s: %d, %v", bad.file.name, code, err)
		}
	}
	if code, _, err := upload("images", uploadFixture{"one.png", pic.String()}, uploadFixture{"two.png", "invalid"}); err != nil || code != 400 {
		t.Fatalf("partial upload: %d, %v", code, err)
	}
	replies := make(chan int, 2)
	for range 2 {
		go func() {
			code, _, err := upload("text", uploadFixture{"quota.txt", strings.Repeat("a", 60<<10)})
			if err != nil {
				t.Error(err)
			}
			replies <- code
		}()
	}
	first, second := <-replies, <-replies
	if !((first == 201 && second == 409) || (first == 409 && second == 201)) {
		t.Fatalf("concurrent upload results: %d, %d", first, second)
	}
	var reserved, count int64
	if err := catalog.Pool.QueryRow(t.Context(), "SELECT coalesce(sum(size_bytes),0)::bigint,count(*) FROM dataset_files").Scan(&reserved, &count); err != nil || reserved != 60<<10 || count != 1 {
		t.Fatalf("unexpected reservations: %d bytes, %d files, %v", reserved, count, err)
	}
	check("GET", "", c.Token, 200)

	// Reopen the same catalog and stream a file large enough for S3 multipart.
	live.stop()
	c.DatasetMaxFile, c.DatasetQuota = 24<<20, 32<<20
	live = start(t, c)
	base = "http://" + live.cfg.HTTP + "/v1/datasets"
	if listing := check("GET", "", c.Token, 200); !bytes.Contains(listing, []byte("61440")) {
		t.Fatal("dataset metadata did not survive controller restart")
	}
	streamedDataset(t, base, c.Token)
}

type uploadFixture struct{ name, body string }

func streamedDataset(t *testing.T, base, token string) {
	t.Helper()
	reader, writer := io.Pipe()
	defer reader.Close()
	mp := multipart.NewWriter(writer)
	chunk := bytes.Repeat([]byte("dataset row\n"), 4096)
	const chunks = 384
	checksum := sha256.New()
	sent := make(chan error, 1)
	go func() {
		part, err := mp.CreateFormFile("file", "large.txt")
		if err == nil {
			for range chunks {
				if _, err = io.MultiWriter(part, checksum).Write(chunk); err != nil {
					break
				}
			}
		}
		if err == nil {
			err = mp.Close()
		}
		_ = writer.CloseWithError(err)
		sent <- err
	}()
	req, err := http.NewRequestWithContext(t.Context(), "POST", base+"?name=large&format=text", reader)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", mp.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != 201 {
		body, _ := io.ReadAll(res.Body)
		t.Fatalf("streamed upload: %d %s", res.StatusCode, body)
	}
	if err = <-sent; err != nil {
		t.Fatal(err)
	}
	var d ingest.Dataset
	if err = json.NewDecoder(res.Body).Decode(&d); err != nil || len(d.Files) != 1 {
		t.Fatalf("streamed manifest: %v", err)
	}
	f := d.Files[0]
	get, err := http.NewRequestWithContext(t.Context(), "GET", base+"/"+d.ID+"/files/"+f.ID, nil)
	if err != nil {
		t.Fatal(err)
	}
	get.Header.Set("Authorization", "Bearer "+token)
	download, err := http.DefaultClient.Do(get)
	if err != nil {
		t.Fatal(err)
	}
	defer download.Body.Close()
	hash := sha256.New()
	n, err := io.Copy(hash, download.Body)
	if err != nil || download.StatusCode != 200 || n != int64(len(chunk)*chunks) || !bytes.Equal(hash.Sum(nil), checksum.Sum(nil)) {
		t.Fatalf("streamed download: status=%d bytes=%d error=%v", download.StatusCode, n, err)
	}
}
