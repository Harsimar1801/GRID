// Package project verifies local, signed, declarative runtime approvals.
// No archive entries, source files or command strings are accepted.
package project

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"

	"grid.local/grid/internal/scheduler"
	"grid.local/grid/internal/workload/dataset"
	"grid.local/grid/internal/workload/predefined"
)

const Runtime = "grid.cpu.v1"
const domain = "GRID project approval v1\x00"
const maxSize = 16384

type Manifest struct {
	Runtime string   `json:"runtime"`
	Image   string   `json:"image"`
	Column  string   `json:"column"`
	Workers []string `json:"workers"`
}

type envelope struct {
	Manifest  Manifest `json:"manifest"`
	Signature string   `json:"signature"`
}

// Package can only be populated through signature verification.
type Package struct {
	digest, image string
	workers       map[string]bool
	operation     []byte
}

var invalid = errors.New("invalid or untrusted GRID project")
var imageID = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
var column = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]{0,63}$`)

func compile(m Manifest) (*Package, error) {
	if m.Runtime != Runtime || !imageID.MatchString(m.Image) || !column.MatchString(m.Column) || len(m.Workers) < 1 || len(m.Workers) > 64 {
		return nil, invalid
	}
	p := &Package{image: m.Image, workers: map[string]bool{}}
	for _, id := range m.Workers {
		if !scheduler.ValidID(id) || p.workers[id] {
			return nil, invalid
		}
		p.workers[id] = true
	}
	op, err := json.Marshal(predefined.Config{Kind: "csv.aggregate", Column: m.Column})
	if err != nil {
		return nil, invalid
	}
	if _, err = predefined.Decode(op); err != nil {
		return nil, invalid
	}
	p.operation = op
	return p, nil
}

// Require a single canonical field order and spelling. This also rejects
// duplicate keys, unknown grants and silently ignored JSON fields.
func decode(raw []byte, dst any) error {
	var compact bytes.Buffer
	if len(raw) > maxSize || json.Compact(&compact, raw) != nil || json.Unmarshal(raw, dst) != nil {
		return invalid
	}
	canonical, err := json.Marshal(dst)
	if err != nil || !bytes.Equal(canonical, compact.Bytes()) {
		return invalid
	}
	return nil
}

func payload(m Manifest) []byte {
	data, _ := json.Marshal(m) // closed schema of strings
	return append([]byte(domain), data...)
}

func Sign(raw []byte, seed []byte) ([]byte, error) {
	var m Manifest
	if len(seed) != ed25519.SeedSize || decode(raw, &m) != nil {
		return nil, invalid
	}
	if _, err := compile(m); err != nil {
		return nil, err
	}
	sig := ed25519.Sign(ed25519.NewKeyFromSeed(seed), payload(m))
	return json.Marshal(envelope{m, hex.EncodeToString(sig)})
}

func Verify(raw []byte, public string) (*Package, error) {
	var e envelope
	key, err := hex.DecodeString(public)
	if err != nil || len(key) != ed25519.PublicKeySize || decode(raw, &e) != nil {
		return nil, invalid
	}
	sig, err := hex.DecodeString(e.Signature)
	data := payload(e.Manifest)
	if err != nil || !ed25519.Verify(key, data, sig) {
		return nil, invalid
	}
	p, err := compile(e.Manifest)
	if err != nil {
		return nil, err
	}
	p.digest = fmt.Sprintf("%x", sha256.Sum256(append(data, key...)))
	return p, nil
}

func Load(path, public string) (*Package, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, errors.New("cannot open GRID project")
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxSize+1))
	if err != nil {
		return nil, invalid
	}
	return Verify(raw, public)
}

func (p *Package) ID() string {
	if p == nil {
		return ""
	}
	return p.digest
}
func (p *Package) Allows(worker string) bool { return p != nil && p.workers[worker] }
func (p *Package) Image() string             { return p.image }
func (p *Package) Operation() []byte         { return bytes.Clone(p.operation) }

// Authorize also guards against a controller substituting an operation
// after enrollment. Dataset assignments cannot carry a project approval.
func (p *Package) Authorize(worker, adapter, digest string, op []byte) bool {
	switch adapter {
	case dataset.Name, predefined.Name:
		return digest == "" // The dataset decoder separately validates operation bytes.
	case Runtime:
		return p.Allows(worker) && digest == p.ID() && bytes.Equal(op, p.operation)
	default:
		return false
	}
}
