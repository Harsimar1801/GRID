//go:build !windows && !linux

package main

import (
	"context"
	"errors"
)

var errCredentialPlatform = errors.New("saved credentials require Windows or Linux; set GRID_TOKEN")

func (profile) saveToken(context.Context, []byte) error   { return errCredentialPlatform }
func (profile) loadToken(context.Context) ([]byte, error) { return nil, errCredentialPlatform }
func (profile) clearToken(context.Context) error          { return errCredentialPlatform }
