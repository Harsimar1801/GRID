//go:build !windows

package main

import (
	"context"
	"errors"
)

func platformChecks(context.Context) (bool, *bool) { return false, nil }
func platformChange(string) error                  { return errors.New("This helper is available on Windows only.") }
