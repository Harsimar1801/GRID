// grid is the operator CLI for a private GRID controller.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/google/uuid"
	"grid.local/grid/internal/projectbundle"
)

const usage = `Usage: grid [--profile NAME] COMMAND

  profile set URL                        Save a controller origin
  profile show                           Show the selected origin
  auth login                             Read an operator token from stdin and save it
  auth status                            Verify the active operator token
  auth logout                            Remove the saved token for this origin
  cluster status                         Show cluster status
  workers list                           List workers
  runtimes list [WORKER]                 List approved profiles or one worker's capabilities
  project pack DIRECTORY ZIP             Build and validate a local project archive
  workload submit SPEC.json [--parallel] [--idempotency-key KEY]
  workload status JOB [--tasks | --graph]          Show job summary or tasks
  workload logs JOB TASK [--after ID] [--follow]
  workload cancel JOB
  artifact list JOB TASK                 List downloadable artifacts
  artifact download JOB TASK ENTRY FILE  Save and verify an artifact
  artifact download-job JOB FILE         Save a merged dataset result
  demo | submit DATASET_KEY... | inspect JOB
                                         Use the original dataset gRPC commands

Controller responses are JSON. Logs are newline-delimited JSON.
Global flags precede the command. Examples:
  grid --profile lab profile set https://grid.lab.example
  grid --profile lab workload submit spec.json --idempotency-key trial-1
  grid workload logs JOB TASK --follow
`

type app struct {
	in        io.Reader
	out       io.Writer
	configDir string
	env       func(string) string
}

func emit(out io.Writer, v any) error {
	enc := json.NewEncoder(out)
	enc.SetIndent("", "  ")
	return enc.Encode(v)
}

func (a app) run(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("grid", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	name := flags.String("profile", "default", "configuration profile")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			_, err = io.WriteString(a.out, usage)
		}
		return err
	}
	args = flags.Args()
	if len(args) == 0 || len(args) == 1 && args[0] == "help" || args[len(args)-1] == "--help" {
		_, err := io.WriteString(a.out, usage)
		return err
	}
	switch args[0] {
	case "demo", "submit", "inspect":
		if flags.NFlag() != 0 {
			return errors.New("legacy commands use the original environment configuration")
		}
		return runLegacy(ctx, a.out, args)
	}
	if len(args) < 2 || !profileName.MatchString(*name) {
		return errors.New("invalid command or profile; see grid --help")
	}
	command := args[0] + " " + args[1]
	params := args[2:]
	if command == "project pack" {
		if len(params) != 2 {
			return errors.New("usage: grid project pack DIRECTORY ZIP")
		}
		digest, err := projectbundle.PackFile(params[0], params[1])
		if err != nil {
			return err
		}
		return emit(a.out, map[string]string{"path": params[1], "sha256": digest})
	}
	if a.configDir == "" {
		return errors.New("user configuration directory unavailable")
	}
	if command == "profile set" {
		if len(params) != 1 {
			return errors.New("usage: grid profile set URL")
		}
		origin, err := controllerURL(params[0])
		if err != nil {
			return err
		}
		p := profile{name: *name, dir: a.configDir, origin: origin}
		if err = p.save(); err != nil {
			return err
		}
		return emit(a.out, profileOutput(p))
	}
	if strings.HasPrefix(command, "auth ") && len(params) != 0 {
		return errors.New("usage: grid auth login|status|logout")
	}
	plan, err := parseCommand(command, params)
	if err != nil {
		return err
	}
	p, err := loadProfile(a.configDir, *name)
	if err != nil {
		return err
	}
	if command == "profile show" {
		return emit(a.out, profileOutput(p))
	}
	if command == "auth logout" {
		if err = p.clearToken(ctx); err != nil {
			return err
		}
		return emit(a.out, map[string]string{"profile": p.name, "status": "signed_out"})
	}
	token := []byte(a.env("GRID_TOKEN"))
	switch {
	case command == "auth login":
		token, err = readBounded(a.in, 4098)
		token = bytes.TrimRight(token, "\r\n")
	case len(token) == 0:
		token, err = p.loadToken(ctx)
	}
	if err != nil {
		return err
	}
	defer clear(token)
	c, err := newController(p, string(token))
	if err != nil {
		return err
	}
	defer c.http.CloseIdleConnections()
	if command == "auth login" {
		if _, err = c.json(ctx, http.MethodGet, "/v1/cluster", nil, nil); err != nil {
			return err
		}
		if err = p.saveToken(ctx, token); err != nil {
			return err
		}
		return emit(a.out, map[string]string{"profile": p.name, "status": "authenticated"})
	}
	return a.execute(ctx, c, plan)
}

func profileOutput(p profile) map[string]string {
	return map[string]string{"profile": p.name, "controller": p.origin}
}

type requestPlan struct {
	method, path, file, key, mode string
	cursor                        int64
	follow                        bool
}

var slug = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,127}$`)

func parseCommand(command string, p []string) (requestPlan, error) {
	plan := requestPlan{method: http.MethodGet}
	invalid := func() (requestPlan, error) {
		return plan, fmt.Errorf("invalid arguments for %s; see grid --help", command)
	}
	switch command {
	case "profile show", "auth logout":
		if len(p) != 0 {
			return invalid()
		}
	case "auth login", "auth status", "cluster status", "workers list":
		if len(p) != 0 {
			return invalid()
		}
		plan.path = "/v1/cluster"
		if command == "workers list" {
			plan.path = "/v1/workers"
		}
		if command == "cluster status" {
			plan.path = "/v1/console/overview"
		}
	case "runtimes list":
		plan.path = "/v1/runtime-profiles"
		if len(p) == 1 && slug.MatchString(p[0]) {
			plan.path = "/v1/workers/" + p[0] + "/runtimes"
		} else if len(p) != 0 {
			return invalid()
		}
	case "workload submit":
		if len(p) == 0 {
			return invalid()
		}
		opts := flag.NewFlagSet("submit", flag.ContinueOnError)
		opts.SetOutput(io.Discard)
		parallel := opts.Bool("parallel", false, "submit the approved graph")
		opts.StringVar(&plan.key, "idempotency-key", "", "idempotency key")
		if opts.Parse(p[1:]) != nil || opts.NArg() != 0 || len(plan.key) > 128 ||
			strings.ContainsFunc(plan.key, func(r rune) bool { return r < 33 || r > 126 }) {
			return invalid()
		}
		emptyKey := false
		opts.Visit(func(f *flag.Flag) {
			if f.Name == "idempotency-key" && plan.key == "" {
				emptyKey = true
			}
		})
		if emptyKey {
			return invalid()
		}
		plan.method, plan.path, plan.mode, plan.file = http.MethodPost, "/v1/workloads/specifications", "submit", p[0]
		if *parallel {
			plan.path += "?execution=parallel"
		}
	case "workload status", "workload cancel":
		if len(p) < 1 || uuid.Validate(p[0]) != nil {
			return invalid()
		}
		plan.path = "/v1/jobs/" + p[0]
		if command == "workload status" && len(p) == 2 {
			switch p[1] {
			case "--tasks":
				plan.path += "/tasks"
			case "--graph":
				plan.path += "/application"
			default:
				return invalid()
			}
			p = p[:1]
		}
		if len(p) != 1 {
			return invalid()
		}
		if command == "workload cancel" {
			plan.method = http.MethodPost
			plan.path += "/cancel"
		}
	case "artifact download-job":
		if len(p) != 2 || uuid.Validate(p[0]) != nil {
			return invalid()
		}
		plan.path, plan.mode, plan.file = "/v1/jobs/"+p[0]+"/artifact", "download", p[1]
	case "workload logs", "artifact list", "artifact download":
		if len(p) < 2 || uuid.Validate(p[0]) != nil || uuid.Validate(p[1]) != nil {
			return invalid()
		}
		plan.path = "/v1/jobs/" + p[0] + "/tasks/" + p[1]
		if command == "workload logs" {
			opts := flag.NewFlagSet("logs", flag.ContinueOnError)
			opts.SetOutput(io.Discard)
			opts.Int64Var(&plan.cursor, "after", 0, "last event ID")
			opts.BoolVar(&plan.follow, "follow", false, "follow until terminal")
			if opts.Parse(p[2:]) != nil || opts.NArg() != 0 || plan.cursor < 0 {
				return invalid()
			}
			plan.path += "/events"
			plan.mode = "logs"
		} else {
			plan.path += "/artifacts"
			if command == "artifact download" && len(p) == 4 && slug.MatchString(p[2]) {
				plan.path += "/" + p[2]
				plan.mode, plan.file = "download", p[3]
			} else if command != "artifact list" || len(p) != 2 {
				return invalid()
			}
		}
	default:
		return plan, errors.New("unknown command; see grid --help")
	}
	return plan, nil
}

func (a app) execute(ctx context.Context, c *controller, p requestPlan) error {
	var body []byte
	headers := map[string]string{}
	switch p.mode {
	case "logs":
		return c.logs(ctx, a.out, p.path, p.cursor, p.follow)
	case "download":
		result, err := c.download(ctx, p.path, p.file)
		if err != nil {
			return err
		}
		return emit(a.out, result)
	case "submit":
		f, err := os.Open(p.file)
		if err != nil {
			return err
		}
		defer f.Close()
		body, err = readBounded(f, 512<<10)
		if err != nil {
			return err
		}
		body = bytes.TrimSpace(body)
		if len(body) == 0 || body[0] != '{' || !json.Valid(body) {
			return errors.New("expected a JSON workload specification object")
		}
		if p.key != "" {
			headers["Idempotency-Key"] = p.key
		}
	}
	raw, err := c.json(ctx, p.method, p.path, body, headers)
	if err != nil {
		return err
	}
	if raw == nil {
		return emit(a.out, map[string]string{"status": "accepted"})
	}
	return emit(a.out, raw)
}

func main() {
	dir, err := os.UserConfigDir()
	if err != nil {
		// Offline packaging and help require no user profile.
		dir = ""
	} else {
		dir = filepath.Join(dir, "grid-cli")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	a := app{os.Stdin, os.Stdout, dir, os.Getenv}
	if err := a.run(ctx, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "grid:", err)
		os.Exit(1)
	}
}
