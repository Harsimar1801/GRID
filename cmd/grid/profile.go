package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var profileName = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)

func controllerURL(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.Opaque != "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || (u.EscapedPath() != "" && u.EscapedPath() != "/") {
		return "", errors.New("controller must be an origin such as http://127.0.0.1:55052")
	}
	if u.Scheme != "https" {
		ip := net.ParseIP(u.Hostname())
		if u.Scheme != "http" || ip == nil || !ip.IsLoopback() {
			return "", errors.New("use HTTPS for a controller outside loopback")
		}
	}
	return u.Scheme + "://" + strings.ToLower(u.Host), nil
}

type profile struct{ name, dir, origin string }

func loadProfile(dir, name string) (profile, error) {
	p := profile{name: name, dir: dir, origin: "http://127.0.0.1:55052"}
	path := filepath.Join(dir, "profile-"+name+".origin")
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) && name == "default" {
		return p, nil
	}
	if errors.Is(err, os.ErrNotExist) {
		return p, errors.New("profile missing; use profile set URL")
	}
	if err != nil {
		return p, err
	}
	defer f.Close()
	raw, err := readBounded(f, 2048)
	if err == nil {
		p.origin, err = controllerURL(strings.TrimSpace(string(raw)))
	}
	return p, err
}

func (p profile) save() error {
	return replacePrivate(p.dir, "profile-"+p.name+".origin", []byte(p.origin+"\n"))
}

func (p profile) credentialID() string {
	sum := sha256.Sum256([]byte(p.name + "\x00" + p.origin))
	return hex.EncodeToString(sum[:])
}

func replacePrivate(dir, name string, data []byte) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".grid-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(dir, name))
}
