package worker

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/google/uuid"
)

// Identity returns the UUID for this worker profile. A temporary file and
// exclusive publication let simultaneous launches agree on the first ID.
func Identity(dir string) (string, error) {
	if dir == "" {
		root, err := os.UserConfigDir()
		if err != nil {
			return "", fmt.Errorf("resolve worker profile: %w", err)
		}
		dir = filepath.Join(root, "grid")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	path := filepath.Join(dir, "worker-id")
	value, err := readIdentity(path)
	if !errors.Is(err, os.ErrNotExist) {
		return value, err
	}

	candidate := uuid.NewString()
	file, err := os.CreateTemp(dir, ".worker-id-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(file.Name())
	_, writeErr := fmt.Fprintln(file, candidate)
	if writeErr == nil {
		writeErr = file.Sync()
	}
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return "", err
	}
	if err := os.Link(file.Name(), path); err != nil && !errors.Is(err, os.ErrExist) {
		return "", fmt.Errorf("publish worker identity: %w", err)
	}
	return readIdentity(path)
}

func readIdentity(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	value := strings.TrimSpace(string(data))
	id, err := uuid.Parse(value)
	if err != nil || id == uuid.Nil || id.String() != value {
		return "", errors.New("worker identity file does not contain a canonical UUID")
	}
	return value, nil
}
