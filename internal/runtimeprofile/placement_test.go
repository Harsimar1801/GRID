package runtimeprofile

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestRuntimePlacementConsent(t *testing.T) {
	old := struct {
		Placement
		Worker string `json:"worker"`
	}{Worker: "one"}
	b, _ := json.Marshal(old)
	if string(b) != `{"worker":"one"}` || old.Includes("one", "two") {
		t.Fatal("legacy approval changed")
	}
	for _, p := range []Placement{{AdditionalWorkers: []string{"one"}}, {AdditionalWorkers: []string{"two", "two"}}, {AdditionalWorkers: []string{"*"}}, {Architecture: "any"}, {AdditionalWorkers: make([]string, 16)}} {
		if p.ValidFor("one") {
			t.Fatal("invalid group", p)
		}
	}
	cap := Capability{Profile: Profile{Kind: Python, ImageID: "sha256:" + strings.Repeat("a", 64)}, Status: Ready, Size: 1, Version: "3.13", Architecture: "amd64", ReadyApproval: strings.Repeat("a", 64), ProjectBytes: 1}
	if !cap.Valid() {
		t.Fatal(cap)
	}
	for _, change := range []func(*Capability){
		func(c *Capability) { c.ProjectBytes = 0 },
		func(c *Capability) { c.ReadyApproval = "" },
		func(c *Capability) { c.BuildCached = true },
		func(c *Capability) { c.Status = Missing },
		func(c *Capability) { c.Architecture = "unknown" },
	} {
		other := cap
		change(&other)
		if other.Valid() {
			t.Error(other)
		}
	}
}
