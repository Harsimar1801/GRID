# GRID development instructions

**Before making any change, read [docs/PROJECT_STATE.md](docs/PROJECT_STATE.md).** Follow its links to the roadmap and relevant decisions. Inspect the working tree and preserve unrelated changes. At the end of each implementation task, update that file with delivered behavior, exact checks run, failures, skipped checks and next prerequisites.

## Scope and invariants

- Prototype 1 accepts dataset partitions only. Keep the adapter allowlist local and compiled. Reject commands, dynamic code, user-defined plugins, URLs and paths outside the dataset namespace. Never execute data.
- Use CPU-first processing, no paid cloud dependencies and no AI or LLM services. Keep both Windows and Linux workers viable.
- Require deliberate worker participation and explicit limits. No automatic enrollment, silent background installation or hidden persistence. The desktop UI must never start a worker by itself.
- PostgreSQL owns execution state. Preserve atomic submit, parent-before-child locking, bounded retries, database-clock lease fencing, immutable committed checkpoints and monotonic terminal states. Redis loss must leave polling functional.
- Follow [ADR 0020](docs/adr/0020-execution-consistency.md) for execution writes. Preserve the per-task attempt ordinal as the fencing token. Check registration, authenticated owner, attempt and lease together. Select checkpoint fallbacks only at claim time.
- Keep execution metadata on gRPC, large immutable inputs in object storage and host configuration outside source control. Never log secrets, lease tokens, raw object data or connection strings. Use structured slog events and stable IDs.
- Keep network listeners local by default. The development stack assumes trusted participants. Require a transport and credential design review before exposing any new service.
- Keep orchestration independent of concrete adapters. Add an ADR for changes to ownership, trust, protocol boundaries, recovery guarantees or prototype scope.

## Change and review

1. Run commands at the repository root. Read [README.md](README.md) for bootstrap and test environment variables. Use a disposable database for integration tests. Never run volume deletion or destructive migrations against user data.
2. Add tests for behavior changes, including the failure path. Format with `gofmt -w cmd internal`. Run `go vet ./...`, `go test ./...` and the relevant integration tests. Prefer `go test -race ./...` where supported. Skips are not passes.
3. Edit schemas under `internal/postgres/migrations` by adding new zero-padded SQL files. Applied migrations are checksummed. Test both a fresh database and existing installations. Keep SQL state rules and the execution model aligned.
4. Edit contracts under `api/grid/v1`. Preserve field numbers and reserve removed fields. Regenerate with `npm run generate` and include the generated Go sources. Never hand-edit `gen/`.
5. Use `npm ci` with the root lockfile. Run `npm run lint` and `npm run build` for console changes. Keep a static export and no privileged Tauri commands. Check native changes with Cargo and Tauri on supported hosts. Check Compose changes with `docker compose config -q` and a local smoke test.
6. Record limitations precisely. Distinguish cross-compilation, actual runtime tests and future plans. Do not commit local secrets, runtime data, build outputs or toolchains.
