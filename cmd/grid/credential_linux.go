package main

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
)

func (p profile) secret(ctx context.Context, verb string, token []byte) ([]byte, error) {
	binary, err := exec.LookPath("secret-tool")
	if err != nil {
		return nil, errors.New("install secret-tool and use an unlocked Secret Service, or set GRID_TOKEN")
	}
	args := []string{verb}
	if verb == "store" {
		args = append(args, "--label=GRID operator token")
	}
	args = append(args, "application", "grid", "profile-origin", p.credentialID())
	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.Stdin = bytes.NewReader(token)
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		if exit, ok := err.(*exec.ExitError); ok && exit.ExitCode() == 1 && len(exit.Stderr) == 0 {
			if verb == "lookup" {
				return nil, errCredential
			}
			if verb == "clear" {
				return nil, nil
			}
		}
		return nil, errors.New("GRID could not access the Linux Secret Service")
	}
	return bytes.TrimRight(out, "\r\n"), nil
}

func (p profile) saveToken(ctx context.Context, token []byte) error {
	_, err := p.secret(ctx, "store", token)
	return err
}
func (p profile) loadToken(ctx context.Context) ([]byte, error) { return p.secret(ctx, "lookup", nil) }
func (p profile) clearToken(ctx context.Context) error {
	_, err := p.secret(ctx, "clear", nil)
	return err
}
