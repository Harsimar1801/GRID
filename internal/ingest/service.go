package ingest

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"mime"
	"mime/multipart"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
)

const MaxFiles = 256
const TransferTimeout = 15 * time.Minute

type Service struct {
	Catalog        Catalog
	Objects        Objects
	MaxFile, Quota int64
	uploads        chan struct{}
}

type stagedFile struct {
	*os.File
	ctx context.Context
}

func (f stagedFile) Read(p []byte) (int, error) {
	if err := f.ctx.Err(); err != nil {
		return 0, err
	}
	return f.File.Read(p)
}

func New(c Catalog, o Objects, maxFile, quota int64) *Service {
	return &Service{Catalog: c, Objects: o, MaxFile: maxFile, Quota: quota, uploads: make(chan struct{}, 4)}
}

var ErrBusy = errors.New("upload capacity reached")

func (s *Service) Upload(ctx context.Context, name, format string, reader *multipart.Reader) (Dataset, error) {
	ctx, cancel := context.WithTimeout(ctx, TransferTimeout)
	defer cancel()
	limit := 1
	switch format {
	case "images":
		limit = MaxFiles
	case "csv", "jsonl", "text":
	default:
		return Dataset{}, ErrInvalid
	}
	if !validName(name) {
		return Dataset{}, ErrInvalid
	}
	select {
	case s.uploads <- struct{}{}:
		defer func() { <-s.uploads }()
	default:
		return Dataset{}, ErrBusy
	}
	d := Dataset{ID: uuid.NewString(), Name: name, Format: format}
	if err := s.Objects.Prepare(ctx); err != nil {
		return Dataset{}, err
	}
	if err := s.Catalog.Create(ctx, &d); err != nil {
		return Dataset{}, err
	}
	published := false
	defer func() {
		if published {
			return
		}
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
		defer cancel()
		if err := s.remove(cleanup, d.ID, true); err != nil && !errors.Is(err, ErrMissing) {
			slog.Warn("dataset upload cleanup failed", "dataset_id", d.ID)
		}
	}()
	seen := make(map[string]bool)
	for {
		part, err := reader.NextRawPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			return Dataset{}, uploadError(err)
		}
		_, params, err := mime.ParseMediaType(part.Header.Get("Content-Disposition"))
		filename := params["filename"]
		lower := strings.ToLower(filename)
		if err != nil || part.FormName() != "file" || !validName(filename) || seen[lower] ||
			part.Header.Get("Content-Transfer-Encoding") != "" {
			return Dataset{}, ErrInvalid
		}
		if len(d.Files) >= limit {
			return Dataset{}, ErrSize
		}
		seen[lower] = true
		f, err := s.uploadFile(ctx, d, filename, part)
		if err != nil {
			return Dataset{}, err
		}
		d.Files = append(d.Files, f)
		d.Size += f.Size
	}
	if len(d.Files) == 0 {
		return Dataset{}, ErrInvalid
	}
	if err := s.Catalog.Publish(ctx, d.ID); err != nil {
		return Dataset{}, err
	}
	published = true
	return d, nil
}

func (s *Service) uploadFile(ctx context.Context, d Dataset, name string, part io.Reader) (File, error) {
	temp, err := os.CreateTemp("", "grid-ingest-*")
	if err != nil {
		return File{}, err
	}
	defer os.Remove(temp.Name())
	defer temp.Close()
	hash := sha256.New()
	size, err := io.Copy(io.MultiWriter(temp, hash), io.LimitReader(part, s.MaxFile+1))
	if err != nil {
		var disk *os.PathError
		if errors.As(err, &disk) {
			return File{}, err
		}
		return File{}, uploadError(err)
	}
	if size > s.MaxFile {
		return File{}, ErrSize
	}
	if size == 0 {
		return File{}, ErrInvalid
	}
	if _, err = temp.Seek(0, io.SeekStart); err != nil {
		return File{}, err
	}
	if err = validate(d.Format, name, stagedFile{File: temp, ctx: ctx}); err != nil {
		return File{}, err
	}
	if _, err = temp.Seek(0, io.SeekStart); err != nil {
		return File{}, err
	}
	f := File{ID: uuid.NewString(), Name: name, Size: size, Hash: hex.EncodeToString(hash.Sum(nil))}
	if err = s.Catalog.Reserve(ctx, d.ID, f, s.Quota); err != nil {
		return File{}, err
	}
	if err = s.Objects.Put(ctx, Key(d.ID, f.ID), temp, size); err != nil {
		return File{}, err
	}
	if err = s.Verify(ctx, d.ID, f); err != nil {
		return File{}, err
	}
	return f, nil
}

// Remove hides the dataset before touching object storage. Interrupted deletes
// retain their reservations and can be retried with the same ID.
func (s *Service) Remove(ctx context.Context, id string) error { return s.remove(ctx, id, false) }

func (s *Service) remove(ctx context.Context, id string, staging bool) error {
	files, err := s.Catalog.BeginDelete(ctx, id, staging)
	if err != nil {
		return err
	}
	for _, f := range files {
		// An operator can retry a deletion first claimed by the sweeper.
		// Both paths must clear incomplete uploads before releasing quota.
		if err = s.Objects.AbortUpload(ctx, Key(id, f.ID)); err != nil {
			return err
		}
		if err = s.Objects.Delete(ctx, Key(id, f.ID)); err != nil {
			return err
		}
	}
	return s.Catalog.FinishDelete(ctx, id)
}

func (s *Service) Verify(ctx context.Context, id string, f File) error {
	r, err := s.Objects.Open(ctx, Key(id, f.ID))
	if err != nil {
		return err
	}
	defer r.Close()
	return CopyVerified(io.Discard, r, f)
}

// CopyVerified withholds the final byte until size and digest match. A caller
// that already sent response headers must abort on error.
func CopyVerified(dst io.Writer, src io.Reader, f File) error {
	hash := sha256.New()
	if _, err := io.CopyN(io.MultiWriter(dst, hash), src, f.Size-1); err != nil {
		return errors.Join(ErrIntegrity, err)
	}
	var tail [2]byte
	if n, err := io.ReadFull(src, tail[:]); n != 1 || err != io.ErrUnexpectedEOF {
		return ErrIntegrity
	}
	_, _ = hash.Write(tail[:1])
	if hex.EncodeToString(hash.Sum(nil)) != f.Hash {
		return ErrIntegrity
	}
	_, err := dst.Write(tail[:1])
	return err
}

func uploadError(err error) error {
	if errors.Is(err, multipart.ErrMessageTooLarge) {
		return ErrSize
	}
	return errors.Join(ErrInvalid, err)
}

func (s *Service) Reconcile(ctx context.Context) error {
	for range 8 {
		id, err := s.Catalog.ClaimCleanup(ctx)
		if err != nil || id == "" {
			return err
		}
		if err = s.remove(ctx, id, true); err != nil && !errors.Is(err, ErrMissing) {
			return err
		}
	}
	return nil
}
func (s *Service) MonitorCleanup(ctx context.Context) {
	timer := time.NewTicker(time.Minute)
	defer timer.Stop()
	for {
		pass, cancel := context.WithTimeout(ctx, 45*time.Second)
		err := s.Reconcile(pass)
		cancel()
		if err != nil && ctx.Err() == nil {
			slog.Warn("dataset reconciliation incomplete")
		}
		select {
		case <-timer.C:
		case <-ctx.Done():
			return
		}
	}
}
