---
name: project-godbcompare-overview
description: "What GoDBCompare is, its architecture, and current implementation status"
metadata: 
  node_type: memory
  type: project
  originSessionId: 77ba0bac-c84d-4177-ae46-eba46804f099
  modified: 2026-08-14T23:07:48.513Z
---

GoDBCompare (module `godbcompare`, root `D:\demoApps\go\GoDBCompare`) is a Go tool that compares the schema of a Firebird 2.5 **master** database against a **target** database and updates the target to match the master's structure: tables, columns (incl. exact column order), generators, indexes, constraints (PK/UNIQUE/FK/CHECK), triggers, stored procedures, domains, views, and (added later) grants.

**Framing, per the user (2026-08-14): the actual deliverable is the Go package** (`pkg/godbcompare` as the public facade over `pkg/schema`/`pkg/diff`/`pkg/ddl`/`pkg/apply`) — meant to be imported as a library. `cmd/godbcompare` is a **demo/reference application showing how to consume that package**, not the product itself: its `main.go` has no business logic of its own, it just parses flags, calls `godbcompare.Compare`/`godbcompare.Sync`, and formats the returned `Plan`/`Result`. Keep this distinction in mind — don't treat the CLI as the primary surface when discussing scope, testing priorities, or what "the application" means for this project.

**Why**: the user maintains a legacy Delphi/Firebird 2.5 application (many customer/store databases that have drifted from the current "master" schema over years) and needed a way to bring old customer databases up to date with the current schema without hand-writing migration scripts.

## Architecture
- `internal/fbclient` — hand-written cgo binding to the classic Firebird ISC C API (`isc_attach_database`, `isc_dsql_*`, XSQLDA marshaling, blob reading). Not a full `database/sql` driver — deliberately narrow (Connect/Begin/Commit/Rollback/ExecuteDDL/Query/OpenBlobText only).
- `pkg/schema` — reads a `Schema` model from `RDB$*` system tables (tables, columns, domains, generators, indexes, constraints, triggers, procedures, views, `Table.IsEmpty`).
- `pkg/diff` — pure, in-memory: compares two `Schema` values, produces a `Plan` (`[]Change` + `[]Warning`). No DB access — fully unit-testable with hand-built fixtures.
- `pkg/ddl` — renders a `Change` into one or more Firebird 2.5 DDL statements (`Generate` returns `[]string`, since some changes need multiple statements, e.g. DROP+CREATE for views/constraints).
- `pkg/apply` — executes a `Plan` against the target connection, one statement per transaction (commit-per-statement policy), never aborts the whole run on a single statement's failure.
- `pkg/godbcompare` — public facade (`Compare` for dry-run, `Sync` to apply for real). **This is the deliverable.**
- `cmd/godbcompare` — demo/reference CLI showing how to consume the package above (`-dry-run`, `-skip-row-count-check`, connection flags); not the product itself.

Build requires cgo + the Firebird 2.5 Client SDK; on this Windows/MinGW machine the MSVC-format `fbclient_ms.lib` had to be converted to a MinGW-compatible `libfbclient.a` (via `gendef`+`dlltool`), already committed under `internal/fbclient/lib/windows_amd64/`.

Extensive test infrastructure lives in `build/testdb/` (`master.fdb`, `target.fdb`, `apply_test.fdb`, seed `.sql` scripts) plus real production database snapshots at `C:\Progs5\AldistAlvos\DADOS-*.GDB` and `C:\Atualiza\DADOS.GDB` (master) used for end-to-end validation — see [[reference-godbcompare-test-databases]].

See [[project-godbcompare-policy]] for the never-destructive design policy and the list of real Firebird gotchas discovered while building this.
