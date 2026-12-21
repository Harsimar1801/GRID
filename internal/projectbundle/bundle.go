// Package projectbundle validates untrusted project archives without extracting them.
package projectbundle

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"regexp"
	"strings"

	"grid.local/grid/internal/controljson"
	"grid.local/grid/internal/runtimeprofile"
)

const (
	MaxArchive   = 16 << 20
	MaxExpanded  = 64 << 20
	MaxFile      = 16 << 20
	MaxEntries   = 512
	MaxManifest  = 32 << 10
	ManifestName = "grid.json"
)

var (
	ErrInvalid     = errors.New("malformed or unsupported project package")
	ErrSize        = errors.New("project package exceeds size or entry limit")
	ErrIntegrity   = errors.New("project package digest mismatch")
	component      = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,63}$`)
	hashPattern    = regexp.MustCompile(`^[a-f0-9]{64}$`)
	dependencyName = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)
)

type Dependency struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type Manifest struct {
	Version      int                 `json:"version"`
	Runtime      runtimeprofile.Kind `json:"runtime"`
	EntryPoint   string              `json:"entry_point,omitempty"`
	Jars         []Jar               `json:"jars,omitempty"`
	Sources      []string            `json:"sources,omitempty"`
	Inputs       []string            `json:"inputs"`
	Dependencies []Dependency        `json:"dependencies"`
	Parallel     *Parallel           `json:"parallel,omitempty"`
}

func ValidDigest(s string) bool { return hashPattern.MatchString(s) }

func validPath(name string) bool {
	if len(name) > 240 {
		return false
	}
	parts := strings.Split(name, "/")
	if len(parts) > 12 {
		return false
	}
	for _, p := range parts {
		if !component.MatchString(p) || strings.HasSuffix(p, ".") {
			return false
		}
		base, _, _ := strings.Cut(strings.ToUpper(p), ".")
		switch base {
		case "CON", "PRN", "AUX", "NUL", "COM0", "COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9", "LPT0", "LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
			return false
		}
	}
	return true
}

func sourceType(name string) bool {
	switch path.Ext(name) {
	case ".py", ".c", ".cc", ".cpp", ".cxx", ".h", ".hpp", ".hh", ".java", ".jar":
		return true
	}
	return false
}

func compilerSources(m Manifest, files map[string]bool) bool {
	if m.EntryPoint != "" || len(m.Sources) < 1 || len(m.Sources) > 32 || len(m.Dependencies) != 0 {
		return false
	}
	seen := map[string]bool{}
	for _, name := range m.Sources {
		switch path.Ext(name) {
		case ".c", ".cc", ".cpp", ".cxx":
		default:
			return false
		}
		if !files[name] || seen[name] {
			return false
		}
		seen[name] = true
	}
	return true
}

func inputType(name string) bool {
	switch path.Ext(name) {
	case ".txt", ".csv", ".json", ".jsonl", ".tsv", ".png", ".jpg", ".jpeg":
		return true
	}
	return false
}

// UniqueJSONFields checks manifests and runtime approvals before typed decoding.
func UniqueJSONFields(raw []byte) bool { return controljson.Unique(raw) }

func validateManifest(raw []byte, files map[string]bool) (Manifest, error) {
	if !UniqueJSONFields(raw) {
		return Manifest{}, ErrInvalid
	}
	var m Manifest
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if d.Decode(&m) != nil || d.Decode(new(any)) != io.EOF || m.Version != 1 || m.Inputs == nil || m.Dependencies == nil || len(m.Dependencies) > 64 {
		return Manifest{}, ErrInvalid
	}
	if m.Parallel != nil && (!m.Parallel.Valid() || m.Runtime != runtimeprofile.Python && m.Runtime != runtimeprofile.Java && m.Runtime != runtimeprofile.GCC && m.Runtime != runtimeprofile.Clang) {
		return Manifest{}, ErrInvalid
	}
	for name, file := range files {
		if file && !m.Runtime.Build() && buildOnly(name) {
			return Manifest{}, ErrInvalid
		}
	}
	switch m.Runtime {
	case runtimeprofile.Python:
		if len(m.Jars) != 0 || path.Ext(m.EntryPoint) != ".py" || !files[m.EntryPoint] || len(m.Sources) != 0 {
			return Manifest{}, ErrInvalid
		}
	case runtimeprofile.GCC, runtimeprofile.Clang:
		if len(m.Jars) != 0 || !compilerSources(m, files) {
			return Manifest{}, ErrInvalid
		}
	case runtimeprofile.CMake, runtimeprofile.Gradle, runtimeprofile.Maven, runtimeprofile.Go, runtimeprofile.Node:
		if !buildManifest(m, files) {
			return Manifest{}, ErrInvalid
		}
	case runtimeprofile.Java:
		if !javaManifest(m, files) {
			return Manifest{}, ErrInvalid
		}
	default:
		return Manifest{}, ErrInvalid
	}
	inputs := map[string]bool{}
	for _, name := range m.Inputs {
		if name == ManifestName || !inputType(name) || !files[name] || inputs[name] {
			return Manifest{}, ErrInvalid
		}
		inputs[name] = true
	}
	deps := map[string]bool{}
	for _, dep := range m.Dependencies {
		if len(dep.Name) > 64 || !dependencyName.MatchString(dep.Name) || !runtimeprofile.ValidVersion(dep.Version) || deps[dep.Name] {
			return Manifest{}, ErrInvalid
		}
		deps[dep.Name] = true
	}
	return m, nil
}

// Accept common size and timestamp metadata. Alternate paths, Unix link
// metadata and vendor extensions are outside this portable package format.
func validExtra(extra []byte) bool {
	for len(extra) >= 4 {
		id := binary.LittleEndian.Uint16(extra)
		size := int(binary.LittleEndian.Uint16(extra[2:]))
		extra = extra[4:]
		if size > len(extra) {
			return false
		}
		switch id {
		case 0x0001, 0x000a, 0x5455, 0x7875:
		default:
			return false
		}
		extra = extra[size:]
	}
	return len(extra) == 0
}

// Inspect checks the directory before inflating any content, then streams every
// file through the ZIP reader to check its actual expanded length and CRC.
func Inspect(r io.ReaderAt, size int64) (Manifest, error) {
	if size > MaxArchive {
		return Manifest{}, ErrSize
	}
	if size <= 0 {
		return Manifest{}, ErrInvalid
	}
	z, err := zip.NewReader(r, size)
	if err != nil {
		return Manifest{}, ErrInvalid
	}
	if len(z.File) > MaxEntries {
		return Manifest{}, ErrSize
	}
	files := map[string]bool{}
	names := map[string]string{}
	jarCount := 0
	var expanded uint64
	for _, f := range z.File {
		dir := strings.HasSuffix(f.Name, "/")
		name := strings.TrimSuffix(f.Name, "/")
		if !validPath(name) || !validExtra(f.Extra) || f.Flags&1 != 0 || (f.Method != zip.Store && f.Method != zip.Deflate) ||
			dir && (f.Mode().Type() != fs.ModeDir || f.UncompressedSize64 != 0) ||
			!dir && (!f.Mode().IsRegular() || f.Mode()&(fs.ModeSetuid|fs.ModeSetgid|fs.ModeSticky) != 0 || (name != ManifestName && !sourceType(name) && !inputType(name) && !buildOnly(name))) {
			return Manifest{}, ErrInvalid
		}
		if _, duplicate := files[name]; duplicate {
			return Manifest{}, ErrInvalid
		}
		files[name] = !dir
		if !dir && path.Ext(name) == ".jar" {
			jarCount++
			if jarCount > maxDependencyJars {
				return Manifest{}, ErrSize
			}
		}
		for p := name; p != "."; p = path.Dir(p) {
			key := strings.ToLower(p)
			if old, ok := names[key]; ok && old != p {
				return Manifest{}, ErrInvalid
			}
			names[key] = p
		}
		if f.UncompressedSize64 > MaxFile || (path.Ext(name) == ".jar" && f.UncompressedSize64 > maxDependencyJar) || (name == ManifestName && f.UncompressedSize64 > MaxManifest) {
			return Manifest{}, ErrSize
		}
		expanded += f.UncompressedSize64
		if expanded > MaxExpanded {
			return Manifest{}, ErrSize
		}
	}
	if !files[ManifestName] {
		return Manifest{}, ErrInvalid
	}
	var raw bytes.Buffer
	jars := map[string]string{}
	descriptors := map[string]string{}
	for _, f := range z.File {
		name := strings.TrimSuffix(f.Name, "/")
		for p := path.Dir(name); p != "."; p = path.Dir(p) {
			if files[p] {
				return Manifest{}, ErrInvalid
			}
		}
		src, err := f.Open()
		if err != nil {
			return Manifest{}, ErrInvalid
		}
		var dst io.Writer = io.Discard
		var content bytes.Buffer
		if name == ManifestName {
			dst = &raw
		} else if files[name] && isDescriptor(name) && f.UncompressedSize64 <= MaxManifest {
			dst = &content
		} else if files[name] && path.Ext(name) == ".jar" {
			dst = &content
		}
		n, err := io.Copy(dst, io.LimitReader(src, int64(f.UncompressedSize64)+1))
		closeErr := src.Close()
		if err != nil || closeErr != nil || n != int64(f.UncompressedSize64) {
			return Manifest{}, ErrInvalid
		}
		if dst == &content && isDescriptor(name) {
			descriptors[name] = strings.ReplaceAll(content.String(), "\r\n", "\n")
		} else if dst == &content {
			if !validDependencyJar(content.Bytes()) {
				return Manifest{}, ErrInvalid
			}
			jars[name] = fmt.Sprintf("%x", sha256.Sum256(content.Bytes()))
		}
	}
	m, err := validateManifest(raw.Bytes(), files)
	if err != nil {
		return Manifest{}, err
	}
	if m.Runtime.Build() {
		d := buildDescriptors[m.Runtime]
		if strings.TrimSpace(descriptors[d.file]) != d.content {
			return Manifest{}, ErrInvalid
		}
	}
	if len(jars) != len(m.Jars) {
		return Manifest{}, ErrInvalid
	}
	for _, jar := range m.Jars {
		if jars[jar.Path] != jar.SHA256 {
			return Manifest{}, ErrIntegrity
		}
	}
	return m, nil
}

// Stage copies at most MaxArchive bytes into an empty private stage and returns
// its content address. Call Inspect on the same file before publishing.
func Stage(dst io.Writer, src io.Reader) (int64, string, error) {
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(dst, h), io.LimitReader(src, MaxArchive+1))
	if n > MaxArchive {
		return 0, "", ErrSize
	}
	if err != nil {
		return 0, "", err
	}
	return n, hex.EncodeToString(h.Sum(nil)), nil
}
