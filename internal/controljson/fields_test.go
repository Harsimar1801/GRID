package controljson

import "testing"

func TestControlDocument(t *testing.T) {
	for _, raw := range []string{
		`{"args":["one"],"ARGS":["two"]}`,
		`{"profiles":[{"kind":"java","\u006bind":"java"}]}`,
		`{"worker":"one","wor\u212Aer":"two"}`,
		`{"retry":{} }{}`, `{"retry":{} }x`, `{"x":`,
		string([]byte{'{', '"', 255, '"', ':', '1', '}'}),
	} {
		if Unique([]byte(raw)) || Submission([]byte(raw)) {
			t.Error("ambiguous document accepted")
		}
	}
	if !Unique([]byte(`{"args":["π"],"profiles":[{"kind":"java"},{"kind":"python"}]}`)) {
		t.Error("valid independent fields rejected")
	}
	if !Submission([]byte(`{"execution":{"operation":{"json_edits":[{"value":{"a":1,"A":2,"π":3}}]}}}`)) {
		t.Fatal("modified dataset value semantics")
	}
}
