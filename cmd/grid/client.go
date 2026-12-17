package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

const maxJSON = 8 << 20

var codeName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{0,47}$`)
var errCredential = errors.New("no saved credentials; use auth login or set GRID_TOKEN")

type controller struct {
	origin, token string
	http          *http.Client
}

func newController(p profile, token string) (*controller, error) {
	if len(token) == 0 || len(token) > 4096 || strings.ContainsFunc(token, func(r rune) bool { return r < 33 || r > 126 }) {
		return nil, errors.New("invalid operator token")
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	transport.ResponseHeaderTimeout = 20 * time.Second
	return &controller{p.origin, token, &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}

type apiError struct {
	status int
	code   string
}

func (e *apiError) Error() string {
	hint := map[int]string{401: "check the operator token and profile", 403: "check controller approval and operator authorization", 404: "check the resource ID and profile", 409: "check resource state or idempotency key", 410: "artifact retention expired", 429: "controller busy or quota exceeded"}[e.status]
	parts := []string{fmt.Sprintf("controller returned HTTP %d", e.status)}
	if e.code != "" {
		parts = append(parts, e.code)
	}
	if hint != "" {
		parts = append(parts, hint)
	}
	return strings.Join(parts, ". ")
}

func (c *controller) request(ctx context.Context, method, path string, body []byte, headers map[string]string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.origin+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	res, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode >= 200 && res.StatusCode < 300 {
		return res, nil
	}
	defer res.Body.Close()
	problem := struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}{}
	_ = json.NewDecoder(io.LimitReader(res.Body, 8192)).Decode(&problem)
	code := problem.Error.Code
	if !codeName.MatchString(code) || strings.Contains(code, c.token) {
		code = ""
	}
	return nil, &apiError{res.StatusCode, code}
}

func readBounded(r io.Reader, n int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, n+1))
	if err == nil && int64(len(data)) > n {
		err = errors.New("input exceeds size limit")
	}
	return data, err
}

func (c *controller) json(ctx context.Context, method, path string, body []byte, headers map[string]string) (json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	res, err := c.request(ctx, method, path, body, headers)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNoContent {
		return nil, nil
	}
	raw, err := readBounded(res.Body, maxJSON)
	if err == nil && !json.Valid(raw) {
		return nil, errors.New("controller returned invalid JSON")
	}
	return raw, err
}
