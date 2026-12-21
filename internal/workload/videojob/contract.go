// Package videojob defines owner-approved CPU video operations.
package videojob

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"

	"grid.local/grid/internal/projectbundle"
	"grid.local/grid/internal/runtimeprofile"
)

const (
	Name      = "grid.video.v1"
	InputKind = "video-sha256"
	MaxInput  = 128 << 20
	MaxOutput = 64 << 20
	Chunk     = 128 << 10
)

var ErrInvalid = errors.New("invalid video configuration, media or output")
var workerID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)

type Kind string

const (
	Convert   Kind = "convert"
	Resize    Kind = "resize"
	Compress  Kind = "compress"
	Audio     Kind = "audio"
	Thumbnail Kind = "thumbnail"
	Frames    Kind = "frames"
)

type Operation struct {
	Kind   Kind   `json:"kind"`
	Format string `json:"format,omitempty"`
	Width  int    `json:"width,omitempty"`
	Height int    `json:"height,omitempty"`
	CRF    int    `json:"crf,omitempty"`
	AtMS   int    `json:"at_ms,omitempty"`
	Every  int    `json:"every_n_frames,omitempty"`
	Count  int    `json:"count,omitempty"`
}

func dimensions(w, h int) bool {
	return w >= 2 && w <= 1920 && h >= 2 && h <= 1920 && w*h <= 1920*1080 && w%2 == 0 && h%2 == 0
}

// Match the complete shape so options from a different operation cannot leak in.
func (o Operation) Valid() bool {
	switch o.Kind {
	case Convert:
		return (o.Format == "mkv" || o.Format == "webm") && o == (Operation{Kind: Convert, Format: o.Format})
	case Resize:
		return dimensions(o.Width, o.Height) && o == (Operation{Kind: Resize, Width: o.Width, Height: o.Height})
	case Compress:
		return o.CRF >= 18 && o.CRF <= 40 && o == (Operation{Kind: Compress, CRF: o.CRF})
	case Audio:
		return o == (Operation{Kind: Audio})
	case Thumbnail:
		return o.AtMS >= 0 && o.AtMS < 600000 && o == (Operation{Kind: Thumbnail, AtMS: o.AtMS})
	case Frames:
		return o.Count >= 1 && o.Count <= 60 && o.Every >= 1 && o.Every <= 600 && o == (Operation{Kind: Frames, Count: o.Count, Every: o.Every})
	}
	return false
}

func (o Operation) Filename() string {
	switch o.Kind {
	case Convert:
		return "video." + o.Format
	case Compress, Resize:
		return "video.mp4"
	case Audio:
		return "audio.m4a"
	case Thumbnail:
		return "thumbnail.png"
	case Frames:
		return "frames.zip"
	}
	return ""
}

func (a *Approval) Allows(id string) bool { return a != nil && a.Placement.Includes(a.Worker, id) }

type Approval struct {
	runtimeprofile.Placement
	Worker      string    `json:"worker"`
	Input       string    `json:"input_sha256"`
	Image       string    `json:"image_id"`
	Version     string    `json:"ffmpeg_version"`
	Operation   Operation `json:"operation"`
	Distributed bool      `json:"distributed,omitempty"`
	CPU         int       `json:"cpu_percent"`
	RAM         int       `json:"ram_mib"`
	Seconds     int       `json:"timeout_seconds"`
}

func (a *Approval) Valid() bool {
	if a == nil || !a.Placement.ValidFor(a.Worker) {
		return false
	}
	return a != nil && workerID.MatchString(a.Worker) && projectbundle.ValidDigest(a.Input) && runtimeprofile.ValidImageID(a.Image) && runtimeprofile.ValidVersion(a.Version) && a.Operation.Valid() && (!a.Distributed || a.Operation.Kind == Resize || a.Operation.Kind == Compress) &&
		(a.CPU == 10 || a.CPU == 50 || a.CPU == 100) && a.RAM >= 512 && a.RAM <= 4096 && a.RAM&(a.RAM-1) == 0 && a.Seconds >= 1 && a.Seconds <= 1800
}
func (a *Approval) Bytes() []byte { b, _ := json.Marshal(a); return b }
func (a *Approval) ID() string {
	if !a.Valid() {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256(append([]byte("GRID video v1\x00"), a.Bytes()...)))
}

func decode(raw []byte, dst any) bool {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	return len(raw) <= 4096 && projectbundle.UniqueJSONFields(raw) && d.Decode(dst) == nil && d.Decode(new(any)) == io.EOF
}
func Parse(raw []byte) (*Approval, error) {
	var a Approval
	if !decode(raw, &a) || !a.Valid() {
		return nil, ErrInvalid
	}
	return &a, nil
}
func Load(file string) (*Approval, error) {
	f, err := os.Open(file)
	if err != nil {
		return nil, ErrInvalid
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return nil, ErrInvalid
	}
	b, err := io.ReadAll(io.LimitReader(f, 4097))
	if err != nil {
		return nil, ErrInvalid
	}
	return Parse(b)
}

type Result struct {
	Adapter    string    `json:"adapter"`
	Approval   string    `json:"approval_sha256"`
	Operation  Operation `json:"operation"`
	Name       string    `json:"name"`
	Size       int64     `json:"size_bytes"`
	SHA256     string    `json:"sha256"`
	DurationMS int       `json:"input_duration_ms"`
	Width      int       `json:"width"`
	Height     int       `json:"height"`
	Frames     int       `json:"frames"`
	Audio      bool      `json:"has_audio"`
	Segment    *Segment  `json:"segment,omitempty"`
}

func ParseResult(raw []byte) (Result, error) {
	var r Result
	if !decode(raw, &r) || r.Adapter != Name || !projectbundle.ValidDigest(r.Approval) || !r.Operation.Valid() || r.Name != r.Operation.Filename() ||
		r.Size < 16 || r.Size > MaxOutput || !projectbundle.ValidDigest(r.SHA256) || r.DurationMS < 1 || r.DurationMS > 600000 {
		return Result{}, ErrInvalid
	}
	o := r.Operation
	if o.Kind == Audio {
		if !r.Audio || r.Width != 0 || r.Height != 0 || r.Frames != 0 {
			return Result{}, ErrInvalid
		}
	} else if !dimensions(r.Width, r.Height) || r.Frames < 1 || r.Frames > 36000 ||
		o.Kind == Resize && (o.Width != r.Width || o.Height != r.Height) ||
		o.Kind == Thumbnail && (o.AtMS >= r.DurationMS || r.Frames != 1 || r.Audio) ||
		o.Kind == Frames && (r.Frames != o.Count || r.Audio) {
		return Result{}, ErrInvalid
	}
	if r.Segment != nil && (!r.Segment.Valid(r.Frames) || o.Kind != Resize && o.Kind != Compress || !r.Segment.Assembly() && r.Audio) {
		return Result{}, ErrInvalid
	}
	return r, nil
}
func (a *Approval) Verify(raw []byte) (Result, error) {
	r, err := ParseResult(raw)
	if err != nil || !a.Valid() || a.ID() != r.Approval || r.Operation != a.Operation || r.Segment != nil && !a.Distributed {
		return Result{}, ErrInvalid
	}
	return r, nil
}

// Check container signatures in addition to the stream digest. FFprobe and
// full decoding run only inside the authorized container.
func Signature(head []byte, name string) bool {
	if len(head) < 12 {
		return false
	}
	switch name {
	case "video.mp4", "audio.m4a":
		return string(head[4:8]) == "ftyp"
	case "video.webm", "video.mkv":
		return string(head[:4]) == "\x1a\x45\xdf\xa3"
	case "thumbnail.png":
		return string(head[:8]) == "\x89PNG\r\n\x1a\n"
	case "frames.zip":
		return string(head[:4]) == "PK\x03\x04"
	}
	return false
}

// VerifyFile bounds reads before checking a private staging file and rewinds it.
func VerifyFile(f *os.File, size int64, digest, name string) error {
	if size < 16 || size > MaxInput || !projectbundle.ValidDigest(digest) {
		return ErrInvalid
	}
	var head [12]byte
	if _, err := f.ReadAt(head[:], 0); err != nil || !Signature(head[:], name) {
		return ErrInvalid
	}
	h := sha256.New()
	n, err := io.Copy(h, io.NewSectionReader(f, 0, size+1))
	if err != nil || n != size || fmt.Sprintf("%x", h.Sum(nil)) != digest {
		return ErrInvalid
	}
	_, err = f.Seek(0, io.SeekStart)
	return err
}
