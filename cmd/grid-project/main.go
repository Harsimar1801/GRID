// grid-project is an offline approval tool. The signing seed stays offline.
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"

	"grid.local/grid/internal/project"
)

func create(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	return errors.Join(err, f.Close())
}

func read(path string, n int64) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, n+1))
}

func run(args []string) error {
	switch {
	case len(args) == 3 && args[0] == "pack":
		return pack(args[1], args[2])
	case len(args) == 2 && args[0] == "keygen":
		public, key, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			return err
		}
		if err = create(args[1], key.Seed()); err != nil {
			return err
		}
		fmt.Println(hex.EncodeToString(public))
	case len(args) == 4 && args[0] == "sign":
		seed, err := read(args[1], ed25519.SeedSize)
		if err != nil {
			return err
		}
		manifest, err := read(args[2], 16384)
		if err != nil {
			return err
		}
		data, err := project.Sign(manifest, seed)
		if err != nil {
			return err
		}
		if err = create(args[3], data); err != nil {
			return err
		}
		fmt.Println("signed")
	case len(args) == 3 && args[0] == "verify":
		pkg, err := project.Load(args[2], args[1])
		if err != nil {
			return err
		}
		fmt.Println(pkg.ID())
	default:
		return errors.New("usage: grid-project pack DIRECTORY ZIP | keygen SEED | sign SEED MANIFEST PACKAGE | verify PUBLIC_HEX PACKAGE")
	}
	return nil
}
func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
