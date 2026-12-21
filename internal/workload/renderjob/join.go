package renderjob

import (
	"bytes"
	"image/png"
)

// Canonical writes the same archive format for whole and split renders.
func Canonical(r Result) ([]byte, error) {
	frames := make(map[int][]byte, r.End-r.First)
	if err := r.Visit(func(i int, data []byte) error {
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			return ErrInvalid
		}
		var buf bytes.Buffer
		if err = png.Encode(&buf, img); err != nil {
			return err
		}
		frames[i] = buf.Bytes()
		return nil
	}); err != nil {
		return nil, err
	}
	return Pack(r.First, r.End, r.Width, r.Height, func(i int) ([]byte, error) { return frames[i], nil })
}

// Join verifies exact ordered coverage before building a deterministic archive.
func (a *Approval) Join(count int, read func(int) ([]byte, error)) (Result, error) {
	if !a.Valid() || count < 2 || count != a.Ranges() {
		return Result{}, ErrInvalid
	}
	frames := make(map[int][]byte, a.Frames)
	for i := range count {
		raw, err := read(i)
		if err != nil {
			return Result{}, err
		}
		part, err := a.Verify(i, count, raw)
		if err != nil {
			return Result{}, err
		}
		err = part.Visit(func(frame int, png []byte) error {
			if frames[frame] != nil {
				return ErrInvalid
			}
			frames[frame] = png
			return nil
		})
		if err != nil {
			return Result{}, err
		}
	}
	archive, err := Pack(1, a.Frames+1, a.Width, a.Height, func(i int) ([]byte, error) { return frames[i], nil })
	if err != nil {
		return Result{}, err
	}
	raw, err := a.Result(count, count, archive)
	if err != nil {
		return Result{}, err
	}
	return a.Verify(count, count, raw)
}
