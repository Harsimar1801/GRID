package sandbox

import (
	"archive/zip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"grid.local/grid/internal/projectbundle"

	"grid.local/grid/internal/workload/nativejob"
)

func (p *Native) compileUnit(ctx context.Context, d runtimeDocker, rec runtimeReceipt, archive string, prefix []string, index int) ([]byte, error) {
	a := p.Approval
	key := a.UnitKey(index)
	// Scope content keys to this compiler's private runtime cache.
	dir := filepath.Dir(p.Cache.path(a.Compiler))
	prefixName := string(a.Compiler) + "-unit-"
	filename := filepath.Join(dir, prefixName+key+".json")
	if cached, ok := readNativeUnit(a, index, filename); ok {
		if err := enterRuntimeStage(ctx, "compile"); err != nil {
			return nil, err
		}
		cached.CacheHit = true
		return json.Marshal(cached)
	}
	command := append(append([]string{}, prefix...), "-c", "/project/"+a.Units[index])
	stage := nativeStage{Stage: "unit", Command: command}
	payload, err := d.runBuildStage(ctx, buildLimits{a.Image, a.CPU, a.RAM}, nativeName(rec.Tag, "compile"), archive, "", true, a.Adapter, stage, a.BuildSeconds)
	if err != nil {
		return nil, err
	}
	result, err := nativejob.ParseBuildResult(payload, nativejob.Supports, "unit.o", "\x7fELF")
	if err != nil || result.Run != nil || result.Adapter != a.Adapter {
		return nil, ErrLaunch
	}
	stageExit(ctx, "compile", *result.Compile.Exit)
	if result.Executable == nil || !nativejob.ValidObject(result.Executable.Data, a.Architecture) {
		return nil, nativejob.ErrInvalid
	}
	raw, err := json.Marshal(nativejob.UnitResult{Adapter: a.Adapter, Ordinal: index, Key: key, Object: *result.Executable})
	if err != nil {
		return nil, err
	}
	// The cache is advisory. A failed write never loses an otherwise valid object.
	if pruneNativeCache(dir, prefixName, 15) == nil {
		writeNativeCache(filename, raw)
	}
	return raw, nil
}

func readNativeUnit(a *nativejob.Approval, index int, path string) (nativejob.UnitResult, bool) {
	if st, err := os.Lstat(path); err != nil || !st.Mode().IsRegular() || st.Size() > nativejob.MaxResult {
		return nativejob.UnitResult{}, false
	}
	f, e := os.Open(path)
	if e != nil {
		return nativejob.UnitResult{}, false
	}
	defer f.Close()
	raw, e := io.ReadAll(io.LimitReader(f, nativejob.MaxResult+1))
	if e != nil {
		return nativejob.UnitResult{}, false
	}
	r, e := a.VerifyUnit(index, raw)
	return r, e == nil
}

func writeNativeCache(path string, raw []byte) {
	f, e := os.CreateTemp(filepath.Dir(path), "unit-*")
	if e != nil {
		return
	}
	defer os.Remove(f.Name())
	_, writeErr := f.Write(raw)
	closeErr := f.Close()
	if writeErr == nil && closeErr == nil {
		_ = os.Rename(f.Name(), path)
	}
}

func pruneNativeCache(dir, prefix string, keep int) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var files []os.FileInfo
	for _, entry := range entries {
		tail, matched := strings.CutPrefix(entry.Name(), prefix)
		key, ok := strings.CutSuffix(tail, ".json")
		if !matched || !ok || !projectbundle.ValidDigest(key) || !entry.Type().IsRegular() {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		files = append(files, info)
	}
	sort.Slice(files, func(i, j int) bool {
		if files[i].ModTime().Equal(files[j].ModTime()) {
			return files[i].Name() < files[j].Name()
		}
		return files[i].ModTime().Before(files[j].ModTime())
	})
	for _, info := range files[:max(0, len(files)-keep)] {
		if err = os.Remove(filepath.Join(dir, info.Name())); err != nil {
			return err
		}
	}
	return nil
}

func (p *Native) linkInputs(ctx context.Context, dir string, command []string, node GraphPosition, read DependencyReader) (nativeStage, string, error) {
	var stage nativeStage
	path := filepath.Join(dir, "objects.zip")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
	if err != nil {
		return stage, "", ErrLaunch
	}
	defer f.Close()
	archive := zip.NewWriter(f)
	for i := range node.Count {
		raw, err := read(ctx, i)
		if err != nil {
			return stage, "", err
		}
		object, err := p.Approval.VerifyUnit(i, raw)
		if err != nil {
			return stage, "", err
		}
		name := fmt.Sprintf("%02d.o", i)
		entry, err := archive.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
		if err != nil {
			return stage, "", err
		}
		if _, err = entry.Write(object.Object.Data); err != nil {
			return stage, "", err
		}
		command = append(command, "/tmp/grid-objects/"+name)
	}
	if err = archive.Close(); err != nil {
		return stage, "", err
	}
	return nativeStage{Stage: "link", Command: command, Objects: node.Count}, path, nil
}
