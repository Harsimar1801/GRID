package projectbundle

import (
	"archive/zip"
	"errors"
	"io"
	"io/fs"
	"os"
)

type archiveWriter struct {
	dst  io.Writer
	left int
}

func (w *archiveWriter) Write(p []byte) (int, error) {
	if len(p) > w.left {
		return 0, ErrSize
	}
	n, err := w.dst.Write(p)
	w.left -= n
	return n, err
}

// PackDirectory builds a deterministic ZIP from a local directory. Root
// confinement prevents a changed path from escaping the selected directory.
func PackDirectory(dst io.Writer, directory string) error {
	root, err := os.OpenRoot(directory)
	if err != nil {
		return err
	}
	defer root.Close()
	z := zip.NewWriter(&archiveWriter{dst: dst, left: MaxArchive})
	var count int
	var expanded int64
	err = fs.WalkDir(root.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || name == "." {
			return err
		}
		count++
		if count > MaxEntries {
			return ErrSize
		}
		if !validPath(name) {
			return ErrInvalid
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() || (name != ManifestName && !sourceType(name) && !inputType(name) && !buildOnly(name)) {
			return ErrInvalid
		}
		f, err := root.Open(name)
		if err != nil {
			return err
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return ErrInvalid
		}
		limit := int64(MaxFile)
		if name == ManifestName {
			limit = MaxManifest
		}
		limit = min(limit, MaxExpanded-expanded)
		if info.Size() > limit {
			return ErrSize
		}
		w, err := z.Create(name)
		if err != nil {
			return err
		}
		n, err := io.Copy(w, io.LimitReader(f, limit+1))
		if n > limit {
			return ErrSize
		}
		expanded += n
		return err
	})
	return errors.Join(err, z.Close())
}
