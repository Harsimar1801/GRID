// Package controljson checks bounded GRID control documents before typed decoding.
package controljson

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"unicode/utf8"
)

func Unique(raw []byte) bool { return check(raw, false) }

// Submission leaves the dataset adapter's opaque operation payload intact.
// JSON edits in that payload can contain arbitrary case-sensitive data keys.
func Submission(raw []byte) bool { return check(raw, true) }

func check(raw []byte, submission bool) bool {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if !utf8.Valid(raw) || !value(d, 0, submission) {
		return false
	}
	_, err := d.Token()
	return err == io.EOF
}

func value(d *json.Decoder, depth int, submission bool) bool {
	token, err := d.Token()
	if err != nil || depth > 8 {
		return false
	}
	delim, composite := token.(json.Delim)
	if !composite {
		return true
	}
	names := map[string]bool{}
	for d.More() {
		if delim == '{' {
			key, err := d.Token()
			name, ok := key.(string)
			// All schema keys are ASCII. Exclude non-ASCII case aliases
			// recognized by encoding/json when matching Go struct tags.
			if err != nil || !ok || len(name) != utf8.RuneCountInString(name) {
				return false
			}
			folded := strings.ToLower(name)
			if names[folded] {
				return false
			}
			names[folded] = true
			if submission && folded == "operation" {
				var payload json.RawMessage
				if d.Decode(&payload) != nil {
					return false
				}
				continue
			}
		}
		if !value(d, depth+1, submission) {
			return false
		}
	}
	_, err = d.Token()
	return err == nil
}
