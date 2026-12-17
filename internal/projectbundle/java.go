package projectbundle

import (
	"archive/zip"
	"bytes"
	"io"
	"io/fs"
	"path"
	"strings"
)

const maxDependencyJar = 4 << 20
const maxDependencyJars = 8

type Jar struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
}

func javaManifest(m Manifest, files map[string]bool) bool {
	if m.EntryPoint != "" || len(m.Dependencies) != 0 || len(m.Sources) < 1 || len(m.Sources) > 32 || len(m.Jars) > maxDependencyJars {
		return false
	}
	seen := map[string]bool{}
	for _, source := range m.Sources {
		if path.Ext(source) != ".java" || !files[source] || seen[source] {
			return false
		}
		seen[source] = true
	}
	for _, jar := range m.Jars {
		if path.Ext(jar.Path) != ".jar" || !files[jar.Path] || !ValidDigest(jar.SHA256) || seen[jar.Path] {
			return false
		}
		seen[jar.Path] = true
	}
	return true
}

// Manifest Class-Path can extend the search path beyond the approved JAR list.
// Open these archives as data only and bound the expansion metadata.
func validDependencyJar(raw []byte) bool {
	z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil || len(z.File) == 0 || len(z.File) > 2048 {
		return false
	}
	seen := map[string]bool{}
	var expanded uint64
	manifest := false
	for _, f := range z.File {
		name := strings.TrimSuffix(f.Name, "/")
		if strings.EqualFold(name, "META-INF/INDEX.LIST") {
			return false
		}
		if !fs.ValidPath(name) || strings.ContainsAny(name, "\\:\x00\r\n") || seen[name] ||
			f.Flags&1 != 0 || (f.Method != zip.Store && f.Method != zip.Deflate) ||
			(!f.Mode().IsRegular() && !f.Mode().IsDir()) || f.UncompressedSize64 > 32<<20 {
			return false
		}
		seen[name] = true
		expanded += f.UncompressedSize64
		if expanded > 32<<20 {
			return false
		}
	}
	// Check member contents as well as the outer JAR digest. Only retain
	// the small manifest. No dependency is extracted or loaded on the host.
	for _, f := range z.File {
		if strings.EqualFold(f.Name, "META-INF/MANIFEST.MF") {
			if manifest || f.UncompressedSize64 > MaxManifest {
				return false
			}
			manifest = true
			source, err := f.Open()
			if err != nil {
				return false
			}
			raw, err := io.ReadAll(io.LimitReader(source, MaxManifest+1))
			closeErr := source.Close()
			if err != nil || closeErr != nil || len(raw) > MaxManifest {
				return false
			}
			for _, line := range strings.FieldsFunc(string(raw), func(r rune) bool { return r == '\r' || r == '\n' }) {
				if strings.HasPrefix(strings.ToLower(strings.TrimSpace(line)), "class-path:") {
					return false
				}
			}
			continue
		}
		source, err := f.Open()
		if err != nil {
			return false
		}
		n, readErr := io.Copy(io.Discard, io.LimitReader(source, int64(f.UncompressedSize64)+1))
		if source.Close() != nil || readErr != nil || n != int64(f.UncompressedSize64) {
			return false
		}
	}
	return true
}
