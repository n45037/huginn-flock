# PROGRESS.md — Huginn Flock

Updated: 2026-12-08 by OpenCode (bootstrap)

## Hand-off

- **Last session:** 2026-12-08 — wrote repository operating docs only. No application code.
- **Current chunk:** F01 — Foundation. Status: not started.
- **Build/test:** no Go module, no Makefile, no CI. `make check` does not exist yet.
- **What works:** `AGENTS.md`, `docs/PLAN.md`, `plans/01-foundation.md`, and this hand-off define the repo contract and the first chunk.
- **What is stubbed/broken:** everything else. No `go.mod`, no migrations, no `spec/` snapshot, no git repository.
- **Next task:** F01 task 1 — initialize the Go module and a Fiber v3 app with config, `slog`, and graceful shutdown.
- **Traps:**
  - PostgreSQL 18 is the only datastore. Do not add SQLite.
  - Every outbound fetch to a nest must use the SSRF-safe client, never raw `http.Get`.
  - Signature verification must happen before any database write.
  - Store only public nest metadata. No user accounts, messages, media, or tokens.
  - Admin tokens are hashed at rest; never ship a default credential.
  - Do not invent protocol fields or signature formats. The vendored spec is normative.
- **Commands:** none yet. F01 adds `make dev`, `make test`, `make lint`, `make check`, `make migrate`, and `make sync-spec`.
- **Open questions:**
  - Which migration library to use with pgx? Choose in F01 and record an ADR.
  - What is the initial health-check interval and failure threshold?
  - When does federation move from design to implementation?

## Current state

| Item | State |
|---|---|
| Git repository | not initialized |
| Go module | missing |
| Fiber app | missing |
| PostgreSQL schema | missing |
| Protocol snapshot | missing |
| Docker image | missing |
| CI | missing |
| First chunk file | `plans/01-foundation.md` |

## Session log

### 2026-12-08 — bootstrap docs
- Wrote `AGENTS.md`, `docs/PLAN.md`, `docs/PROGRESS.md`, and `plans/01-foundation.md`.
- No code, tests, or commits.
