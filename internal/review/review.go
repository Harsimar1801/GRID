// Package review binds a single desktop decision to an existing typed adapter.
package review

import (
	"encoding/json"
	"errors"
	"time"

	"grid.local/grid/internal/projectbundle"
	"grid.local/grid/internal/runtimeprofile"
	"grid.local/grid/internal/workload/buildjob"
	"grid.local/grid/internal/workload/javajob"
	"grid.local/grid/internal/workload/nativejob"
	"grid.local/grid/internal/workload/pythonjob"
	"grid.local/grid/internal/workload/sciencejob"
	"grid.local/grid/internal/workload/videojob"
)

type Invocation interface {
	ID() string
	Bytes() []byte
}
type Record struct {
	ID        string                  `json:"id"`
	Category  string                  `json:"category"`
	Worker    string                  `json:"worker"`
	Digest    string                  `json:"digest"`
	Status    string                  `json:"status"`
	Requested time.Time               `json:"requested"`
	Decided   *time.Time              `json:"decided,omitempty"`
	Revoked   *time.Time              `json:"revoked,omitempty"`
	Config    json.RawMessage         `json:"config,omitempty"`
	Manifest  *projectbundle.Manifest `json:"manifest,omitempty"`
	Size      int64                   `json:"size,omitempty"`
}
type Inventory struct {
	Profiles []runtimeprofile.Profile `json:"profiles"`
	Requests []Record                 `json:"requests"`
}
type Details struct {
	Invocation
	Profile                  runtimeprofile.Profile
	Version, Package, Worker string
	RAM                      int
}

var Invalid = errors.New("invalid or unsupported single-worker request")

func Parse(category string, raw []byte) (Details, error) {
	var d Details
	var placement runtimeprofile.Placement
	switch category {
	case "java":
		a, e := javajob.Parse(raw)
		if e != nil {
			return d, Invalid
		}
		d = Details{a, runtimeprofile.Profile{Kind: runtimeprofile.Java, ImageID: a.Image}, a.Version, a.Package, a.Worker, a.RAM}
		placement = a.Placement
	case "python":
		a, e := pythonjob.Parse(raw)
		if e != nil || len(a.Args) > 0 {
			return d, Invalid
		}
		d = Details{a, runtimeprofile.Profile{Kind: runtimeprofile.Python, ImageID: a.Image}, a.Version, a.Package, a.Worker, a.RAM}
		placement = a.Placement
	case "native":
		a, e := nativejob.Parse(raw)
		if e != nil {
			return d, Invalid
		}
		d = Details{a, runtimeprofile.Profile{Kind: a.Compiler, ImageID: a.Image}, a.Version, a.Package, a.Worker, a.RAM}
		placement = a.Placement
	case "build":
		a, e := buildjob.Parse(raw)
		if e != nil {
			return d, Invalid
		}
		d = Details{a, runtimeprofile.Profile{Kind: a.Profile, ImageID: a.Image}, a.Version, a.Package, a.Worker, a.RAM}
		placement = a.Placement
	case "video":
		a, e := videojob.Parse(raw)
		if e != nil {
			return d, Invalid
		}
		d = Details{a, runtimeprofile.Profile{Kind: runtimeprofile.FFmpeg, ImageID: a.Image}, a.Version, "", a.Worker, a.RAM}
		placement = a.Placement
	case "scientific":
		a, e := sciencejob.Parse(raw)
		if e != nil {
			return d, Invalid
		}
		d = Details{a, runtimeprofile.Profile{Kind: runtimeprofile.Scientific, ImageID: a.Image}, a.Version, "", a.Worker, a.RAM}
		placement = a.Placement
	default:
		return d, Invalid
	}
	if len(placement.AdditionalWorkers) != 0 || placement.Architecture != "" {
		return Details{}, Invalid
	}
	return d, nil
}

func (r Record) Check(reg runtimeprofile.Registry) (Details, error) {
	d, e := Parse(r.Category, r.Config)
	if e != nil || d.Worker != r.Worker || d.ID() != r.Digest {
		return Details{}, Invalid
	}
	p, ok := reg.Find(d.Profile.Kind)
	if !ok || p != d.Profile {
		return Details{}, Invalid
	}
	if d.Package != "" && (r.Size <= 0 || r.Size > projectbundle.MaxArchive || r.Manifest == nil || r.Manifest.Runtime != d.Profile.Kind) {
		return Details{}, Invalid
	}
	return d, nil
}
