package projectbundle

import (
	"errors"
	"io"
	"os"
)

// PackFile validates a local project and creates a ZIP at a new path.
func PackFile(directory, destination string) (string, error) {
	stage, err := os.CreateTemp("", "grid-project-*.zip")
	if err != nil {
		return "", err
	}
	defer os.Remove(stage.Name())
	defer stage.Close()
	if err = PackDirectory(stage, directory); err != nil {
		return "", err
	}
	size, err := stage.Seek(0, io.SeekCurrent)
	if err != nil {
		return "", err
	}
	if _, err = Inspect(stage, size); err != nil {
		return "", err
	}
	if _, err = stage.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	dst, err := os.OpenFile(destination, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return "", err
	}
	_, digest, writeErr := Stage(dst, stage)
	if err = errors.Join(writeErr, dst.Close()); err != nil {
		return "", errors.Join(err, os.Remove(destination))
	}
	return digest, nil
}
