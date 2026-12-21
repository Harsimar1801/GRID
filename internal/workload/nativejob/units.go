package nativejob

import (
	"bytes"
	"crypto/sha256"
	"debug/elf"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"slices"

	"grid.local/grid/internal/projectbundle"
)

const GraphKind = "grid.native-units.v1"

type UnitResult struct {
	Adapter  string   `json:"adapter"`
	Ordinal  int      `json:"unit_ordinal"`
	Key      string   `json:"cache_key"`
	Object   Artifact `json:"object"`
	CacheHit bool     `json:"cache_hit,omitempty"`
}

func (a *Approval) UnitKey(index int) string {
	if !a.Valid() || index < 0 || index >= len(a.Units) {
		return ""
	}
	payload, _ := json.Marshal([]any{a.Package, a.Compiler, a.Image, a.Version, a.Architecture, a.Adapter, a.Standard, a.Flags, a.Units[index]})
	return fmt.Sprintf("%x", sha256.Sum256(append([]byte("GRID ELF object v1\x00"), payload...)))
}

func ValidObject(raw []byte, arch string) bool {
	if len(raw) < 64 || len(raw) > MaxExecutable {
		return false
	}
	// Inspect only bounded header fields here. The toolchain parses the
	// section data in its sandbox when it links the verified objects.
	if !bytes.Equal(raw[:4], []byte(elf.ELFMAG)) || raw[4] != byte(elf.ELFCLASS64) || raw[5] != byte(elf.ELFDATA2LSB) ||
		raw[6] != byte(elf.EV_CURRENT) || binary.LittleEndian.Uint16(raw[16:]) != uint16(elf.ET_REL) {
		return false
	}
	machine := elf.Machine(binary.LittleEndian.Uint16(raw[18:]))
	offset := binary.LittleEndian.Uint64(raw[40:])
	size := uint64(binary.LittleEndian.Uint16(raw[58:]))
	count := uint64(binary.LittleEndian.Uint16(raw[60:]))
	return size == 64 && count > 0 && offset >= 64 && offset <= uint64(len(raw)) && size*count <= uint64(len(raw))-offset &&
		(arch == "amd64" && machine == elf.EM_X86_64 || arch == "arm64" && machine == elf.EM_AARCH64)
}

func ParseUnit(raw []byte) (UnitResult, error) {
	var r UnitResult
	if len(raw) > MaxResult || !projectbundle.UniqueJSONFields(raw) || !decode(raw, &r) || !Supports(r.Adapter) || r.Ordinal < 0 || r.Ordinal >= 16 ||
		!projectbundle.ValidDigest(r.Key) || r.Object.Name != "unit.o" || !r.Object.Valid() ||
		(!ValidObject(r.Object.Data, "amd64") && !ValidObject(r.Object.Data, "arm64")) {
		return UnitResult{}, ErrInvalid
	}
	return r, nil
}

func (a *Approval) VerifyUnit(index int, raw []byte) (UnitResult, error) {
	r, err := ParseUnit(raw)
	if err != nil || r.Adapter != a.Adapter || r.Ordinal != index || r.Key != a.UnitKey(index) || !ValidObject(r.Object.Data, a.Architecture) {
		return UnitResult{}, ErrInvalid
	}
	return r, nil
}

func (a *Approval) UnitsMatch(m projectbundle.Manifest) bool {
	sources := slices.Clone(m.Sources)
	slices.Sort(sources)
	return m.Runtime == a.Compiler && slices.Equal(sources, a.Units)
}
