package projectbundle

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestBuildPackages(t *testing.T) {
	for kind, d := range buildDescriptors {
		t.Run(string(kind), func(t *testing.T) {
			dir := t.TempDir()
			if err := os.CopyFS(dir, os.DirFS(filepath.Join("../../examples/build", string(kind)))); err != nil {
				t.Fatal(err)
			}
			check := func(valid bool) {
				t.Helper()
				var buf bytes.Buffer
				if err := PackDirectory(&buf, dir); err != nil {
					t.Fatal(err)
				}
				m, err := Inspect(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
				if valid != (err == nil) || valid && m.Runtime != kind {
					t.Fatal("unexpected validation", err)
				}
			}
			check(true)
			put := func(name, content string) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0600); err != nil {
					t.Fatal(err)
				}
			}
			put(d.file, d.content+"\nextra dependency")
			check(false)
			put(d.file, d.content)
			put("undeclared.js", "")
			check(false)
		})
	}
}
