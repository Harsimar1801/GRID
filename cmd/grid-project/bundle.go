package main

import (
	"fmt"

	"grid.local/grid/internal/projectbundle"
)

func pack(directory, destination string) error {
	digest, err := projectbundle.PackFile(directory, destination)
	if err != nil {
		return err
	}
	fmt.Println(digest)
	return nil
}
