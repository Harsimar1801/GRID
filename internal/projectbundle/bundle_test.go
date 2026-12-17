package projectbundle

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const manifest = `{"version":1,"runtime":"python","entry_point":"main.py","inputs":["data/a.csv"],"dependencies":[{"name":"numpy","version":"2.2.2"}]}`

func TestArchiveValidation(t *testing.T) {
	for _, tt := range []struct {
		name, path, body string
		mode             os.FileMode
		want             error
	}{
		{"valid", "lib/helper.py", "pass", 0, nil},
		{"traversal", "../escape.py", "pass", 0, ErrInvalid},
		{"backslash", `lib\helper.py`, "pass", 0, ErrInvalid},
		{"drive", "C:/escape.py", "pass", 0, ErrInvalid},
		{"device", "lib/CON.py", "pass", 0, ErrInvalid},
		{"symlink", "link.py", "../main.py", os.ModeSymlink, ErrInvalid},
		{"unsupported", "install.exe", "x", 0, ErrInvalid},
		{"case collision", "DATA/b.csv", "x", 0, ErrInvalid},
		{"duplicate", "main.py", "x", 0, ErrInvalid},
		{"file ancestor", "main.py/inner.py", "x", 0, ErrInvalid},
		{"too large", "large.txt", strings.Repeat("x", MaxFile+1), 0, ErrSize},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			z := zip.NewWriter(&buf)
			add := func(name, data string, mode os.FileMode) {
				h := &zip.FileHeader{Name: name, Method: zip.Deflate}
				h.SetMode(mode | 0600)
				w, err := z.CreateHeader(h)
				if err != nil {
					t.Fatal(err)
				}
				if _, err = io.WriteString(w, data); err != nil {
					t.Fatal(err)
				}
			}
			add(ManifestName, manifest, 0)
			add("main.py", "print(42)", 0)
			add("data/a.csv", "n\n1\n", 0)
			add(tt.path, tt.body, tt.mode)
			if err := z.Close(); err != nil {
				t.Fatal(err)
			}
			m, err := Inspect(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
			if !errors.Is(err, tt.want) {
				t.Fatalf("got %v want %v", err, tt.want)
			}
			if err == nil && (m.EntryPoint != "main.py" || len(m.Dependencies) != 1) {
				t.Fatal(m)
			}
		})
	}
	if _, err := Inspect(strings.NewReader("invalid"), 7); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
	if _, err := Inspect(strings.NewReader("invalid"), MaxArchive+1); !errors.Is(err, ErrSize) {
		t.Fatal(err)
	}
	for _, bad := range []string{
		strings.Replace(manifest, "numpy", "numpy @ https://example.invalid", 1),
		strings.Replace(manifest, "2.2.2", ">=2", 1),
		strings.Replace(manifest, "main.py", "absent.py", 1),
		strings.Replace(manifest, "python", "gcc", 1),
		strings.Replace(manifest, `"version":1`, `"version":1,"shell":"sh"`, 1),
		strings.Replace(manifest, `"version":1`, `"VERSION":0,"version":1`, 1),
	} {
		if _, err := validateManifest([]byte(bad), map[string]bool{"main.py": true, "data/a.csv": true}); !errors.Is(err, ErrInvalid) {
			t.Fatal(bad, err)
		}
	}
}

func TestNativeManifest(t *testing.T) {
	files := map[string]bool{"main.cpp": true, "helper.cpp": true, "data.txt": true}
	base := `{"version":1,"runtime":"clang","sources":["main.cpp","helper.cpp"],"inputs":["data.txt"],"dependencies":[]}`
	if manifest, err := validateManifest([]byte(base), files); err != nil || len(manifest.Sources) != 2 {
		t.Fatal(manifest, err)
	}
	for _, bad := range []string{
		strings.Replace(base, "helper.cpp", "missing.cpp", 1),
		strings.Replace(base, "helper.cpp", "main.cpp", 1),
		strings.Replace(base, "helper.cpp", "data.txt", 1),
		strings.Replace(base, `"dependencies":[]`, `"dependencies":[{"name":"tool","version":"1.0"}]`, 1),
	} {
		if _, err := validateManifest([]byte(bad), files); !errors.Is(err, ErrInvalid) {
			t.Fatal(bad, err)
		}
	}
}

func TestZIPMetadata(t *testing.T) {
	if validExtra([]byte{0x0d, 0x00, 0, 0}) || validExtra([]byte{0x75, 0x70, 0, 0}) || validExtra([]byte{0x55, 0x54, 1, 0}) {
		t.Fatal("accepted link, alternate path or truncated metadata")
	}
	if !validExtra([]byte{0x55, 0x54, 1, 0, 0}) {
		t.Fatal("rejected timestamp metadata")
	}
}

func TestArchiveChecksum(t *testing.T) {
	var archive bytes.Buffer
	z := zip.NewWriter(&archive)
	for name, data := range map[string]string{ManifestName: manifest, "data/a.csv": "n\n1\n", "main.py": "unique source contents"} {
		f, err := z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(f, data); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	raw := archive.Bytes()
	i := bytes.Index(raw, []byte("unique source contents"))
	if i < 0 {
		t.Fatal("fixture content missing")
	}
	raw[i] ^= 1
	if _, err := Inspect(bytes.NewReader(raw), int64(len(raw))); !errors.Is(err, ErrInvalid) {
		t.Fatal(err)
	}
}

func TestDirectoryPackaging(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "data"), 0700); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{ManifestName: manifest, "main.py": "print(42)", "data/a.csv": "n\n1\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	var a, b bytes.Buffer
	for _, w := range []*bytes.Buffer{&a, &b} {
		if err := PackDirectory(w, dir); err != nil {
			t.Fatal(err)
		}
		if _, err := Inspect(bytes.NewReader(w.Bytes()), int64(w.Len())); err != nil {
			t.Fatal(err)
		}
	}
	if !bytes.Equal(a.Bytes(), b.Bytes()) {
		t.Fatal("directory ZIP was not reproducible")
	}
}
