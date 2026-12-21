// Package renderjob defines an owner-approved bounded Blender animation.
package renderjob

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"io"
	"os"
	"regexp"

	"grid.local/grid/internal/projectbundle"
	"grid.local/grid/internal/runtimeprofile"
)

const (
	Name       = "grid.render.v1"
	GraphKind  = "grid.render-frames.v1"
	Scene      = "grid-turntable.v1"
	InputKind  = "render-scene"
	MaxFrames  = 8
	MaxScene   = 16 << 20
	MaxPNG     = 40 << 10
	MaxArchive = 321 << 10
)

var ErrInvalid = errors.New("invalid render workload, frame range or artifact")
var gpuPattern = regexp.MustCompile(`^GPU-[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$`)

func GPUDevice(v string) bool { return gpuPattern.MatchString(v) }

type Approval struct {
	runtimeprofile.Placement
	Worker  string `json:"worker"`
	Image   string `json:"image_id"`
	Version string `json:"blender_version"`
	Scene   string `json:"scene"`
	Frames  int    `json:"frames"`
	Batch   int    `json:"frames_per_task"`
	Width   int    `json:"width"`
	Height  int    `json:"height"`
	Samples int    `json:"samples"`
	CPU     int    `json:"cpu_percent"`
	RAM     int    `json:"ram_mib"`
	Seconds int    `json:"timeout_seconds"`
	Device  string `json:"device,omitempty"`
}

func (a *Approval) Allows(worker string) bool {
	return a.Valid() && a.Placement.Includes(a.Worker, worker)
}
func (a *Approval) Valid() bool {
	return a != nil && a.Placement.ValidFor(a.Worker) && runtimeprofile.ValidImageID(a.Image) && runtimeprofile.ValidVersion(a.Version) &&
		(a.Scene == Scene || projectbundle.ValidDigest(a.Scene)) && a.Frames >= 1 && a.Frames <= MaxFrames && a.Batch >= 1 && a.Batch <= a.Frames &&
		a.Width >= 16 && a.Width <= 96 && a.Height >= 16 && a.Height <= 96 && a.Samples >= 1 && a.Samples <= 64 &&
		(a.CPU == 10 || a.CPU == 50 || a.CPU == 100) && a.RAM >= 512 && a.RAM <= 4096 && a.RAM&(a.RAM-1) == 0 && a.Seconds >= 1 && a.Seconds <= 300 &&
		(a.Device == "" || a.Device == "cpu" || a.Device == "cuda")
}
func (a *Approval) Bytes() []byte { raw, _ := json.Marshal(a); return raw }
func (a *Approval) ID() string {
	if !a.Valid() {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256(append([]byte("GRID Blender animation v1\x00"), a.Bytes()...)))
}
func decode(raw []byte, dst any) bool {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	return projectbundle.UniqueJSONFields(raw) && d.Decode(dst) == nil && d.Decode(new(any)) == io.EOF
}
func Parse(raw []byte) (*Approval, error) {
	var a Approval
	if len(raw) > 4096 || !decode(raw, &a) || !a.Valid() {
		return nil, ErrInvalid
	}
	return &a, nil
}
func Load(path string) (*Approval, error) {
	f, e := os.Open(path)
	if e != nil {
		return nil, ErrInvalid
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil || !st.Mode().IsRegular() {
		return nil, ErrInvalid
	}
	raw, e := io.ReadAll(io.LimitReader(f, 4097))
	if e != nil {
		return nil, ErrInvalid
	}
	return Parse(raw)
}
func (a *Approval) Ranges() int { return (a.Frames + a.Batch - 1) / a.Batch }
func (a *Approval) Range(i, count int) (first, end int, ok bool) {
	if count == 1 && i == 0 {
		return 1, a.Frames + 1, true
	}
	if count != a.Ranges() || i < 0 || i > count || count < 2 {
		return 0, 0, false
	}
	if i == count {
		return 1, a.Frames + 1, true
	}
	return 1 + i*a.Batch, min(1+(i+1)*a.Batch, 1+a.Frames), true
}

type Result struct {
	Adapter  string `json:"adapter"`
	Approval string `json:"approval_sha256"`
	Index    int    `json:"index"`
	Count    int    `json:"count"`
	First    int    `json:"first_frame"`
	End      int    `json:"frame_end_exclusive"`
	Width    int    `json:"width"`
	Height   int    `json:"height"`
	SHA256   string `json:"sha256"`
	Archive  []byte `json:"archive"`
}

func FrameName(n int) string { return fmt.Sprintf("frame-%04d.png", n) }
func ValidatePNG(raw []byte, width, height int) bool {
	if len(raw) > MaxPNG {
		return false
	}
	cfg, e := png.DecodeConfig(bytes.NewReader(raw))
	if e != nil || cfg.Width != width || cfg.Height != height {
		return false
	}
	_, e = png.Decode(bytes.NewReader(raw))
	return e == nil
}
func Pack(first, end, width, height int, read func(int) ([]byte, error)) ([]byte, error) {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for i := first; i < end; i++ {
		raw, e := read(i)
		if e != nil {
			return nil, e
		}
		if !ValidatePNG(raw, width, height) {
			return nil, ErrInvalid
		}
		w, e := z.CreateHeader(&zip.FileHeader{Name: FrameName(i), Method: zip.Store})
		if e != nil {
			return nil, e
		}
		if _, e = w.Write(raw); e != nil {
			return nil, e
		}
	}
	if e := z.Close(); e != nil {
		return nil, e
	}
	if buf.Len() > MaxArchive {
		return nil, ErrInvalid
	}
	return buf.Bytes(), nil
}
func (r Result) Visit(fn func(int, []byte) error) error {
	z, e := zip.NewReader(bytes.NewReader(r.Archive), int64(len(r.Archive)))
	if e != nil || len(z.File) != r.End-r.First {
		return ErrInvalid
	}
	for i, entry := range z.File {
		n := i + r.First
		if entry.Name != FrameName(n) || entry.Method != zip.Store || entry.UncompressedSize64 > MaxPNG {
			return ErrInvalid
		}
		src, e := entry.Open()
		if e != nil {
			return ErrInvalid
		}
		raw, e := io.ReadAll(io.LimitReader(src, MaxPNG+1))
		src.Close()
		if e != nil || !ValidatePNG(raw, r.Width, r.Height) {
			return ErrInvalid
		}
		if e = fn(n, raw); e != nil {
			return e
		}
	}
	return nil
}
func ParseResult(raw []byte) (Result, error) {
	var r Result
	if len(raw) > 448<<10 || !decode(raw, &r) || r.Adapter != Name || !projectbundle.ValidDigest(r.Approval) ||
		r.First < 1 || r.End <= r.First || r.End > MaxFrames+1 || r.Count < 1 || r.Count > MaxFrames || r.Index < 0 || r.Index > r.Count ||
		r.Width < 16 || r.Width > 96 || r.Height < 16 || r.Height > 96 || len(r.Archive) > MaxArchive ||
		fmt.Sprintf("%x", sha256.Sum256(r.Archive)) != r.SHA256 {
		return Result{}, ErrInvalid
	}
	return r, r.Visit(func(int, []byte) error { return nil })
}
func (a *Approval) Verify(index, count int, raw []byte) (Result, error) {
	r, e := ParseResult(raw)
	first, end, ok := a.Range(index, count)
	if e != nil || !ok || r.Approval != a.ID() || r.Index != index || r.Count != count || r.First != first || r.End != end || r.Width != a.Width || r.Height != a.Height {
		return Result{}, ErrInvalid
	}
	return r, nil
}
func (a *Approval) Result(index, count int, archive []byte) ([]byte, error) {
	first, end, ok := a.Range(index, count)
	if !ok {
		return nil, ErrInvalid
	}
	return json.Marshal(Result{Name, a.ID(), index, count, first, end, a.Width, a.Height, fmt.Sprintf("%x", sha256.Sum256(archive)), archive})
}
