package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

func (p profile) credentialPath() string { return filepath.Join(p.dir, p.credentialID()+".dpapi") }

func (p profile) protect(data []byte, encrypt bool) ([]byte, error) {
	if len(data) == 0 {
		return nil, errors.New("empty credential")
	}
	scope := []byte(p.credentialID())
	input := windows.DataBlob{Size: uint32(len(data)), Data: unsafe.SliceData(data)}
	entropy := windows.DataBlob{Size: uint32(len(scope)), Data: unsafe.SliceData(scope)}
	var out windows.DataBlob
	var err error
	if encrypt {
		err = windows.CryptProtectData(&input, nil, &entropy, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	} else {
		err = windows.CryptUnprotectData(&input, nil, &entropy, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	}
	runtime.KeepAlive(data)
	runtime.KeepAlive(scope)
	if err != nil {
		return nil, errors.New("Windows DPAPI could not process the GRID credential")
	}
	defer windows.LocalFree(windows.Handle(uintptr(unsafe.Pointer(out.Data))))
	bytes := unsafe.Slice(out.Data, out.Size)
	copy := append([]byte(nil), bytes...)
	clear(bytes)
	return copy, nil
}

func (p profile) saveToken(_ context.Context, token []byte) error {
	encrypted, err := p.protect(token, true)
	if err != nil {
		return err
	}
	return replacePrivate(p.dir, filepath.Base(p.credentialPath()), encrypted)
}

func (p profile) loadToken(_ context.Context) ([]byte, error) {
	f, err := os.Open(p.credentialPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil, errCredential
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	encrypted, err := readBounded(f, 32768)
	if err != nil {
		return nil, err
	}
	return p.protect(encrypted, false)
}

func (p profile) clearToken(_ context.Context) error {
	err := os.Remove(p.credentialPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
