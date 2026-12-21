package videojob

import (
	"encoding/binary"
	"io"
)

// Metadata describes MP4 sample tables inspected before choosing a plan.
// The sandbox verifies decoded timestamps and codecs independently.
type Metadata struct {
	Codec     string `json:"video_codec"`
	Audio     string `json:"audio_codec,omitempty"`
	Frames    int    `json:"frames"`
	Width     int    `json:"width"`
	Height    int    `json:"height"`
	Interval  uint32 `json:"frame_ticks"`
	Timescale uint32 `json:"timescale"`
}

type mp4Box struct {
	name     string
	from, to int64
}

func boxes(r io.ReaderAt, from, to int64) ([]mp4Box, error) {
	var out []mp4Box
	for from < to {
		if len(out) >= 256 || to-from < 8 {
			return nil, ErrInvalid
		}
		var h [16]byte
		if _, err := r.ReadAt(h[:8], from); err != nil {
			return nil, ErrInvalid
		}
		size := uint64(binary.BigEndian.Uint32(h[:4]))
		header := int64(8)
		if size == 1 {
			if to-from < 16 {
				return nil, ErrInvalid
			}
			if _, err := r.ReadAt(h[8:], from+8); err != nil {
				return nil, ErrInvalid
			}
			size = binary.BigEndian.Uint64(h[8:])
			header = 16
		}
		if size == 0 {
			size = uint64(to - from)
		}
		if size < uint64(header) || size > uint64(to-from) {
			return nil, ErrInvalid
		}
		end := from + int64(size)
		out = append(out, mp4Box{string(h[4:8]), from + header, end})
		from = end
	}
	return out, nil
}

func boxOf(list []mp4Box, name string) (mp4Box, error) {
	var found mp4Box
	for _, b := range list {
		if b.name == name {
			if found.name != "" {
				return mp4Box{}, ErrInvalid
			}
			found = b
		}
	}
	if found.name == "" {
		return mp4Box{}, ErrInvalid
	}
	return found, nil
}

func (b mp4Box) read(r io.ReaderAt, offset int64, p []byte) bool {
	if offset < 0 || offset > b.to-b.from || int64(len(p)) > b.to-b.from-offset {
		return false
	}
	_, err := r.ReadAt(p, b.from+offset)
	return err == nil
}

func (b mp4Box) descend(r io.ReaderAt, path ...string) (mp4Box, error) {
	for _, name := range path {
		children, err := boxes(r, b.from, b.to)
		if err != nil {
			return mp4Box{}, err
		}
		b, err = boxOf(children, name)
		if err != nil {
			return mp4Box{}, err
		}
	}
	return b, nil
}

// InspectMP4 is conservative. It recognizes a single unfragmented,
// constant-rate video track, optionally with AAC. An inconclusive result
// keeps the original isolated whole-file path available.
func InspectMP4(r io.ReaderAt, size int64) (Metadata, error) {
	if size < 16 || size > MaxInput {
		return Metadata{}, ErrInvalid
	}
	top, err := boxes(r, 0, size)
	if err != nil {
		return Metadata{}, err
	}
	for _, b := range top {
		if b.name == "moof" {
			return Metadata{}, ErrInvalid
		}
	}
	moov, err := boxOf(top, "moov")
	if err != nil {
		return Metadata{}, err
	}
	children, err := boxes(r, moov.from, moov.to)
	if err != nil {
		return Metadata{}, err
	}
	var data Metadata
	for _, track := range children {
		if track.name != "trak" {
			continue
		}
		handler, err := track.descend(r, "mdia", "hdlr")
		var kind [4]byte
		if err != nil || !handler.read(r, 8, kind[:]) {
			return Metadata{}, ErrInvalid
		}
		desc, err := track.descend(r, "mdia", "minf", "stbl", "stsd")
		var head [16]byte
		if err != nil || !desc.read(r, 0, head[:]) || binary.BigEndian.Uint32(head[4:8]) != 1 ||
			binary.BigEndian.Uint32(head[8:12]) < 16 || int64(binary.BigEndian.Uint32(head[8:12])) != desc.to-desc.from-8 {
			return Metadata{}, ErrInvalid
		}
		switch string(kind[:]) {
		case "vide":
			if data.Codec != "" {
				return Metadata{}, ErrInvalid
			}
			switch string(head[12:]) {
			case "avc1", "avc3":
				data.Codec = "h264"
			case "mp4v":
				data.Codec = "mpeg4"
			default:
				return Metadata{}, ErrInvalid
			}
			var dimensionsBytes [4]byte
			if !desc.read(r, 40, dimensionsBytes[:]) {
				return Metadata{}, ErrInvalid
			}
			data.Width = int(binary.BigEndian.Uint16(dimensionsBytes[:2]))
			data.Height = int(binary.BigEndian.Uint16(dimensionsBytes[2:]))
			if !dimensions(data.Width, data.Height) {
				return Metadata{}, ErrInvalid
			}
			timing, err := track.descend(r, "mdia", "minf", "stbl", "stts")
			if err != nil || !timing.read(r, 0, head[:]) || binary.BigEndian.Uint32(head[4:8]) != 1 {
				return Metadata{}, ErrInvalid
			}
			count := binary.BigEndian.Uint32(head[8:12])
			data.Interval = binary.BigEndian.Uint32(head[12:])
			if count == 0 || count > 36000 || data.Interval == 0 {
				return Metadata{}, ErrInvalid
			}
			data.Frames = int(count)
			clock, err := track.descend(r, "mdia", "mdhd")
			if err != nil || !clock.read(r, 0, head[:]) {
				return Metadata{}, ErrInvalid
			}
			var clockBytes [4]byte
			offset := int64(12)
			switch head[0] {
			case 0:
			case 1:
				offset = 20
			default:
				return Metadata{}, ErrInvalid
			}
			if !clock.read(r, offset, clockBytes[:]) {
				return Metadata{}, ErrInvalid
			}
			data.Timescale = binary.BigEndian.Uint32(clockBytes[:])
			if data.Timescale == 0 || float64(data.Timescale)/float64(data.Interval) > 60 ||
				uint64(data.Interval)*uint64(count) > uint64(data.Timescale)*600 {
				return Metadata{}, ErrInvalid
			}
		case "soun":
			if data.Audio != "" || string(head[12:]) != "mp4a" {
				return Metadata{}, ErrInvalid
			}
			data.Audio = "aac"
		default:
			return Metadata{}, ErrInvalid
		}
	}
	if data.Codec == "" {
		return Metadata{}, ErrInvalid
	}
	return data, nil
}
