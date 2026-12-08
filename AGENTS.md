# AGENTS.md — Huginn Flock

## Mission

Build the replaceable Huginn discovery service: a public directory of self-hosted nests with signed listings, health checks, and search. A flock stores only public nest metadata. It is never in the message or media path, and anyone can run their own.

## Repository boundary

This repo owns:

- Public flock API and well-known metadata.
- Signed nest registration, updates, and deletion.
- Health checking of registered nests.
- Search and discovery over public listings.
- Admin moderation and abuse reports.
- Optional flock-to-flock federation (later).

This repo does **not** own:

- End-user accounts or authentication.
- Messages, channels, rooms, attachments, or media.
- Nest permissions or community data.
- The wire protocol. `huginn-protocol` is normative.
- The desktop client. `huginn-client` owns that.

## Read order (every session)

1. `AGENTS.md`
2. `docs/PLAN.md`
3. `docs/PROGRESS.md` — read the **Hand-off** section first
4. `plans/<current-chunk>.md`

Do not read every chunk file or the whole repository. Read only what the current chunk references.

## Hard rules

- Work **one chunk at a time**. A chunk has 3–5 tasks. Stop at the chunk boundary even if there is time left.
- Update the task checkboxes in the current chunk file as you complete them.
- Update `docs/PROGRESS.md` before ending every session, including a complete hand-off note.
- Do not start the next chunk.
- If the current chunk file does not exist, create it from the chunk index in `docs/PLAN.md` before writing code.
- Never invent endpoints, fields, or signature formats. If the spec is missing something, stop and record the gap in `docs/PROGRESS.md`.
- API v1 is additive-only: never remove or rename a v1 field.
- Never trust an unsigned registration, update, or delete.
- All outbound fetches to nest URLs must be SSRF-safe: HTTPS only, DNS/IP checks, timeouts, size limits, no redirects to private ranges.
- Store only public nest metadata. Do not store messages, media, end-user accounts, or private community data.
- Admin tokens are hashed at rest; never ship a default admin token.
- PostgreSQL 18 is the only datastore. Migrations are forward-only; back up before destructive changes.
- Never commit secrets, tokens, database dumps, or production data.
- Every source file must start with the AGPL-3.0-or-later header defined in **License headers**. A file without the header is not done.
- Run `make check` before claiming a task is done.
- Commit after each task with a conventional commit message.
- If `.git` does not exist, initialize it in F01 and make the initial commit.

## Session protocol

1. Read the four files in the read order.
2. Check `docs/PROGRESS.md` for the exact next task and known traps.
3. If code exists, start PostgreSQL and run `make check` to establish a green baseline.
4. Work tasks in order, checking boxes and committing after each task.
5. Stop at the chunk boundary.
6. Update `docs/PROGRESS.md` with status, what works, what is broken, next task, traps, and commands.
7. Push the branch if a remote exists.

## Commands

These commands are created in F01. Until then, they are targets, not guarantees.

```bash
make dev       # run flock locally
make test      # go test ./...
make lint      # go vet + golangci-lint
make check     # lint + test + build
make migrate   # apply database migrations
make sync-spec # update the vendored protocol snapshot
docker compose up -d postgres
```

Direct commands:

```bash
go test ./...
go test -race ./...
go vet ./...
golangci-lint run
go run ./cmd/flock
```

## License headers

Every source file must begin with the AGPL-3.0-or-later header below. It is the
notice described by `LICENSE`; the license file contains the project notice and
the terms and conditions, without the how-to-apply appendix.

```text
Huginn Flock — a replaceable public discovery service for self-hosted Huginn nests.
Copyright (C) 2026 Artemii Fedotov (n45037)

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as published
by the Free Software Foundation, either version 3 of the License, or
(at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program.  If not, see <https://www.gnu.org/licenses/>.
```

Use the file's comment syntax: `//` for Go and Rust, `--` for SQL and Lua, and
`#` for shell scripts, Makefiles, and Dockerfiles. Put a shebang first when one
exists. Leave one blank line between the header and the first package comment
or code.

Scope: Go, Rust, SQL, shell, Makefile, Dockerfile, Lua, and any future source
language. Markdown, TOML, YAML, JSON, and compose files are exempt, as are
vendored or generated files that keep an upstream header. In a Dockerfile, keep
the `# syntax=...` parser directive on the first line and place the header after
it.

Rules:

- New files are not complete until the header is present.
- Keep the first line accurate for this repository; never change the copyright line.
- Never remove, shorten, or replace the header.
- If a generated or vendored file cannot carry the header, record the exception in `docs/PROGRESS.md`.

## Definition of done

A task is done only when:

- Code is implemented and follows the architecture boundaries below.
- Tests cover the new behavior, including signature failures, invalid URLs, and permission checks.
- `make check` is green.
- Every new or modified source file carries the AGPL header from **License headers**.
- The protocol fixtures still pass.
- The chunk checkbox is checked.
- The commit is made with a conventional message.
- `docs/PROGRESS.md` is updated before the session ends.

## Architecture map (intended)

```text
flock/
  AGENTS.md
  docs/
    PLAN.md
    PROGRESS.md
    architecture.md
    security.md
    deployment.md
    adr/
  plans/
    01-foundation.md
    ...
  spec/                    # pinned snapshot of huginn-protocol
  SPEC_VERSION
  cmd/
    flock/                 # main binary
  internal/
    config/                # env + TOML config
    http/                  # Fiber routes, middleware, handlers
    registry/              # signed registration, ownership proof
    verify/                # well-known fetch, SSRF-safe HTTP client
    health/                # background health checker
    search/                # PostgreSQL FTS/trigram queries
    admin/                 # admin auth, delist, reports
    federation/            # peer flocks and ingestion (later)
    store/                 # pgx pool, migrations, queries
  migrations/
  compose.yaml
  Dockerfile
```

Rules:

- Handlers do not contain SQL. Use store methods.
- Registry logic does not know about Fiber.
- Signature verification happens before any database write.
- Health checks run through the SSRF-safe client, never raw `http.Get`.
- Search queries are parameterized; never concatenate user input.
- Federation ingestion is opt-in and attributed; direct registrations win conflicts.

## Cross-repo contracts

- `huginn-protocol` is normative. The flock vendors a pinned snapshot in `spec/` and records the version in `SPEC_VERSION`.
- Do not change wire behavior in a flock-only session. If a protocol change is required, stop and record it in `docs/PROGRESS.md`; the change starts in `huginn-protocol`, then lands in nest/flock/client.
- Nest registration uses the signed challenge flow defined in the protocol and nest docs.
- The flock must remain replaceable: the client can add multiple flocks and must always be able to connect directly to a nest without any flock.

## Security rules

- Treat every registration, URL, name, description, and report as untrusted.
- Verify Ed25519 signatures over the exact documented bytes before writes.
- Prevent replay with single-use, expiring challenges.
- SSRF protection: HTTPS only; resolve DNS; reject loopback, private, link-local, multicast, and metadata addresses; cap redirects, response size, and time.
- Rate-limit registration, updates, reports, and search.
- Hash admin tokens and compare in constant time.
- Do not log tokens, signatures, or full request bodies.
- Do not expose a default admin credential.
- Back up PostgreSQL before destructive migrations.

## Hand-off note requirements

`docs/PROGRESS.md` must contain:

- Last session date and agent.
- Current chunk and exact next task.
- Build/test status.
- What works.
- What is broken or stubbed.
- Traps, environment quirks, and commands that matter.
- Open questions or protocol gaps.

The hand-off is written for an agent with no memory of the previous session. If it would not be enough to continue, it is not complete.

## What not to do

- Do not store end-user accounts or messages.
- Do not proxy nest media or GIF provider traffic.
- Do not trust a registration without signature verification.
- Do not fetch arbitrary URLs without SSRF protection.
- Do not add a second HTTP framework.
- Do not put SQL in handlers.
- Do not work on multiple chunks in one session.
- Do not modify the vendored `spec/` by hand; use `make sync-spec`.
- Do not add or edit a source file without the AGPL header.
