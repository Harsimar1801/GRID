package ingest

import (
	"bufio"
	"encoding/csv"
	"encoding/json"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"path"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const RecordLimit = 1 << 20

var safeName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 _.()-]{0,127}$`)
var deviceName = regexp.MustCompile(`^(CON|PRN|AUX|NUL|COM[0-9]|LPT[0-9])$`)

func validName(name string) bool {
	base, _, _ := strings.Cut(name, ".")
	return safeName.MatchString(name) && !strings.Contains(name, "..") &&
		!strings.HasSuffix(name, ".") && !strings.HasSuffix(name, " ") &&
		!deviceName.MatchString(strings.ToUpper(strings.TrimSpace(base)))
}

func validate(format, name string, src io.ReadSeeker) error {
	ext := strings.ToLower(path.Ext(name))
	switch format {
	case "images":
		want := map[string]string{".jpg": "jpeg", ".jpeg": "jpeg", ".png": "png"}[ext]
		if want == "" {
			return ErrInvalid
		}
		cfg, kind, err := image.DecodeConfig(src)
		if err != nil || kind != want || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 8_000_000/cfg.Height {
			return ErrInvalid
		}
		if _, err = src.Seek(0, io.SeekStart); err != nil {
			return err
		}
		if _, _, err = image.Decode(src); err != nil {
			return ErrInvalid
		}
		return nil
	case "csv", "jsonl", "text":
		if ext != map[string]string{"csv": ".csv", "jsonl": ".jsonl", "text": ".txt"}[format] {
			return ErrInvalid
		}
	default:
		return ErrInvalid
	}
	if err := validateUTF8(src); err != nil {
		return err
	}
	if format == "text" {
		return nil
	}
	if _, err := src.Seek(0, io.SeekStart); err != nil {
		return err
	}
	if format == "jsonl" {
		scanner := bufio.NewScanner(src)
		scanner.Buffer(make([]byte, 32<<10), RecordLimit)
		for scanner.Scan() {
			if !json.Valid(scanner.Bytes()) {
				return ErrInvalid
			}
		}
		if scanner.Err() != nil {
			return ErrInvalid
		}
		return nil
	}
	// csv.Reader reads ahead. Reset its source budget after each record to
	// bound even quoted multiline fields without loading the whole file.
	limit := &io.LimitedReader{R: src, N: RecordLimit}
	parser := csv.NewReader(limit)
	parser.ReuseRecord = true
	for count := 0; ; count++ {
		_, err := parser.Read()
		if limit.N == 0 {
			return ErrInvalid
		}
		limit.N = RecordLimit
		if err == io.EOF && count > 0 {
			return nil
		}
		if err != nil {
			return ErrInvalid
		}
	}
}

// Scan buffered bytes directly for ASCII and decode only non-ASCII runes.
// Leave a split rune in the buffer so the next read validates it whole.
func validateUTF8(src io.Reader) error {
	reader := bufio.NewReader(src)
	for {
		data, err := reader.Peek(reader.Size())
		if err != nil && err != io.EOF {
			return err
		}
		consumed := 0
		for consumed < len(data) {
			c := data[consumed]
			if c < utf8.RuneSelf {
				if c == 0x7f || c < ' ' && c != '\n' && c != '\r' && c != '\t' {
					return ErrInvalid
				}
				consumed++
				continue
			}
			tail := data[consumed:]
			if err == nil && len(tail) < utf8.UTFMax && !utf8.FullRune(tail) {
				break
			}
			r, n := utf8.DecodeRune(tail)
			if r == utf8.RuneError && n == 1 || unicode.IsControl(r) {
				return ErrInvalid
			}
			consumed += n
		}
		if err == io.EOF {
			return nil
		}
		reader.Discard(consumed)
	}
}
