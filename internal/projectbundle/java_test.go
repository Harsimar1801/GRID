package projectbundle

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"testing"

	"grid.local/grid/internal/runtimeprofile"
)

func TestDependencyJarMemberIntegrity(t *testing.T) {
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	f, err := w.CreateHeader(&zip.FileHeader{Name: "data.txt", Method: zip.Store})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = io.WriteString(f, "example data"); err != nil {
		t.Fatal(err)
	}
	if err = w.Close(); err != nil {
		t.Fatal(err)
	}
	if !validDependencyJar(buf.Bytes()) {
		t.Fatal("valid member rejected")
	}
	damaged := bytes.Replace(buf.Bytes(), []byte("example data"), []byte("damaged data"), 1)
	if validDependencyJar(damaged) {
		t.Fatal("accepted damaged dependency member")
	}
}

func TestJavaDependencyPolicy(t *testing.T) {
	archive := func(files map[string][]byte) []byte {
		t.Helper()
		var b bytes.Buffer
		z := zip.NewWriter(&b)
		for name, raw := range files {
			w, err := z.Create(name)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = io.Copy(w, bytes.NewReader(raw)); err != nil {
				t.Fatal(err)
			}
		}
		if err := z.Close(); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	for _, tc := range []struct {
		name, manifest  string
		declared, wrong bool
		want            error
	}{
		{"pinned", "Manifest-Version: 1.0\r\n\r\n", true, false, nil},
		{"wrong-digest", "Manifest-Version: 1.0\r\n\r\n", true, true, ErrIntegrity},
		{"undeclared", "Manifest-Version: 1.0\r\n\r\n", false, false, ErrInvalid},
		{"transitive-classpath", "Manifest-Version: 1.0\r\ncLaSs-PaTh: other.jar\r\n\r\n", true, false, ErrInvalid},
	} {
		t.Run(tc.name, func(t *testing.T) {
			jar := archive(map[string][]byte{"META-INF/MANIFEST.MF": []byte(tc.manifest)})
			m := Manifest{Version: 1, Runtime: runtimeprofile.Java, Sources: []string{"Main.java"}, Inputs: []string{}, Dependencies: []Dependency{}}
			if tc.declared {
				digest := fmt.Sprintf("%x", sha256.Sum256(jar))
				if tc.wrong {
					digest = fmt.Sprintf("%064d", 0)
				}
				m.Jars = []Jar{{Path: "lib/example.jar", SHA256: digest}}
			}
			manifest, _ := json.Marshal(m)
			raw := archive(map[string][]byte{"grid.json": manifest, "Main.java": []byte("public class Main {}"), "lib/example.jar": jar})
			if _, err := Inspect(bytes.NewReader(raw), int64(len(raw))); !errors.Is(err, tc.want) {
				t.Fatal(err)
			}
		})
	}
}
