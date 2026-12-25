---
name: project-godbcompare-policy
description: "GoDBCompare's never-destructive policy (what may be dropped vs never) and Firebird 2.5 gotchas discovered building it"
metadata: 
  node_type: memory
  type: project
  originSessionId: 77ba0bac-c84d-4177-ae46-eba46804f099
  modified: 2026-08-15T01:02:14.986Z
---

## Core policy (evolved through user decisions across the build)

**MAJOR POLICY SHIFT (confirmed by user 2026-08-14): the tool now mirrors master faithfully, including drops.** Orphaned tables (exist on target, not on master) are dropped **even when they contain data** — user explicitly chose "Manter como está" over an empty-only guard after seeing real data loss (COMANDA/GARCOM/DIA/CONTROLE, 14 rows) flagged by the row-count check on DADOS-09-2023. The row-count safety net reports the loss and exits 1, but does not prevent it. Orphaned procedures and orphaned triggers (user decision 2026-08-14) are dropped too. The paragraph below reflects the ORIGINAL policy and is superseded for orphans; column drops and destructive column alters remain forbidden.

- **Tables, columns, data: never dropped, ever.** (superseded for orphaned tables — see above) Adding/altering only. A column type change is only auto-applied when it's a safe widen, OR (added later) when the target table has zero rows (`Table.IsEmpty`) **and** the change doesn't narrow size/precision and doesn't flip NULL→NOT NULL — Firebird's `ALTER COLUMN TYPE` structurally rejects narrowing and nullability changes regardless of row count (confirmed live), so those always stay warnings even on an empty table.
- **Constraints (PK/UNIQUE/FK/CHECK) and views: CAN be dropped and recreated.** Rationale the user confirmed explicitly: these hold no data themselves (a constraint is a rule, a view is a stored query), so DROP+CREATE is safe. This unlocked:
  - Detecting and fixing PK/UNIQUE/FK composition or rule mismatches (previously silently ignored if a table "already had a PK" — now compared by exact column list; FK also compares `ON UPDATE`/`ON DELETE` rules).
  - Dropping orphaned constraints target has that master no longer wants at all (order matters: FK drops before PK/UNIQUE drops before CHECK, since an FK can block dropping the PK/UNIQUE it references).
  - Views always render as `DROP VIEW`+`CREATE VIEW` (not `CREATE OR ALTER`) when already on target.
  - **Guardrail added**: never drop an existing PK/UNIQUE if the replacement can't actually be created yet (e.g. blocked by a still-nullable column) — leaves the working-but-imperfect old one in place rather than dropping to nothing.
- **Generators**: only ever created when missing; the *value* of an existing generator is never touched (no `SET GENERATOR`), even if master's value is higher.
- **Column order (`RDB$FIELD_POSITION`) is synced** to match master exactly, via direct `UPDATE RDB$RELATION_FIELDS` (no clean DDL exists for this) — matters because legacy SQL using positional `INSERT ... VALUES (...)` / `SELECT *` depends on column order, not just presence.
- **`DEFAULT` mismatches** are detected and warned about, never auto-changed (no clean pre-FB3 DSQL for it without system-table hacks, which this project avoids for column defaults — though it does use system-table hacks for column *position*, a narrower/safer case).
- Full scope is compared every run; nothing is filtered by object type (no `-only=` flag yet).

## Real Firebird 2.5 gotchas discovered (all confirmed against a live instance / real production DBs)

1. Auto-generated constraint names (`INTEG_n`) are **per-database** counters — copying master's literal name onto target risks colliding with an unrelated constraint. Fix: omit the `CONSTRAINT name` clause when the name matches `^INTEG_\d+$`, letting Firebird assign a fresh name.
2. `ALTER COLUMN TYPE` never narrows (confirmed: `INTEGER→SMALLINT` rejected, `VARCHAR` can't shrink below current size) and never crosses type categories (text↔numeric) — regardless of whether the table has rows. Only same-or-wider, same-category changes are safe to auto-apply.
3. Adding a PK requires every key column to already be `NOT NULL` — check this *before* attempting, and before dropping any existing PK being replaced (see guardrail above).
4. Triggers/views/procedures can depend on each other for CREATE-time validation: **procedures must be created before views and triggers** (a trigger calling a helper procedure, or a view selecting from a selectable procedure, needs it to already exist) — the opposite of the original plan's assumption.
5. Views can depend on other new views in the same plan (no fixed ordering available) — `pkg/apply` retries view creation across passes until no more progress is made.
6. A view over `SELECT * FROM t` freezes its column list at creation time; if `t` later gains a column, recreating the view fails ("number of columns does not match select list") **even against an unmodified copy of master** — fixed by rewriting `SELECT *` to the view's own explicit frozen column list before recreating.
7. `RDB$TRIGGER_SOURCE` includes the leading `AS`; `RDB$PROCEDURE_SOURCE` and `RDB$VIEW_SOURCE` do **not** include their `AS`/keyword — inconsistent across object types, verified empirically.
8. **Critical bug (fixed)**: some DDL failures (e.g. PK validation against existing NULL data) surface at `isc_commit_transaction` time, not at `isc_dsql_execute_immediate` time. Not calling `Rollback()` after a failed `Commit()` leaves the connection unable to acquire any further metadata lock on `RDB$RELATIONS` for the rest of the run ("lock conflict on no wait transaction") — looks like a stuck/persistent lock, not a timing issue (retries don't help). Fix: always `Rollback()` on a failed `Commit()` too, in `pkg/apply/orchestrator.go:executeDDLOnce`.
9. `RDB$FIELD_SUB_TYPE` distinguishes `NUMERIC` (1) from `DECIMAL` (2) on numeric columns with scale — Firebird stores both identically otherwise, so this is a safe, harmless divergence to fix when found.
10. Database-level triggers (`RDB$RELATION_NAME IS NULL`) exist in real master schemas (e.g. a periodic reindex trigger) and are explicitly out of scope — never read or synced.
11. Multi-event triggers (`BEFORE INSERT OR UPDATE`) use a different `RDB$TRIGGER_TYPE` bit-packing than single-event (1-6) that was deliberately not reverse-engineered (risk of silently firing on the wrong event) — detected and left as a warning.

## Confirmed live (2026-08-14): scale-only NUMERIC/DECIMAL widen is impossible in Firebird 2.5

Tested directly (throwaway clone, not a real DB): `ALTER TABLE t ALTER COLUMN c TYPE NUMERIC(15,5)` on a column that's `NUMERIC(15,3)` is **flatly rejected** by Firebird 2.5 itself — `"New scale specified for column ... must be at most 3"` — not a corruption risk, a hard engine limit: new scale must be ≤ current scale, never higher. The reverse (narrowing scale, e.g. 5→3) IS allowed and truncates silently (987.65432 → 987.654), confirming that direction is real data loss. Conclusion: the `NIT_VALORIPI`/`ITE_VALOR`-style warnings (master has more decimal places than target) can NEVER be resolved via ALTER COLUMN TYPE in either direction — this is not a gap in the tool, it's a Firebird 2.5 structural limitation. The only fix path is DROP+ADD column with a manual data migration, which the tool deliberately does not attempt.

A competing commercial tool ("IB DB Comparer") artifact was analyzed twice (`Artefatos\Result.SQL`, `Result2.SQL`) for cross-validation — see [[reference-godbcompare-test-databases]].

## Perpetual-loop bugs fixed 2026-08-14 (changes "applied successfully" that reappeared every run)

1. **Views with `SELECT *`**: ddl rewrites `*` to the frozen column list before creating (necessary — confirmed live that `CREATE VIEW v (27 cols) AS SELECT *` fails once the base table has 28; the commercial tool's own header-list+`SELECT *` script fails on this too). The rewrite is **context-qualified** (`"MOVSAIDA"."IPI"`, via `RDB$VIEW_CONTEXT`/`RDB$VIEW_RELATIONS`) because unqualified projections are ambiguous when joined tables share column names. **Final design**: after creating with the rewritten body, ddl patches `RDB$VIEW_SOURCE` back to master's ORIGINAL text via direct UPDATE (display-only metadata; BLR keeps the working projection — same system-table precedent as column positions). Result: stored source is byte-identical to master, so `viewsEqual` is plain strict equality, this tool converges to 0 changes, AND external compare tools (IB DB Comparer) stop flagging the views. Targets carrying an old rewritten source get recreated exactly once (self-healing).
2. **NUMERIC vs DECIMAL storage**: `DECIMAL(4,1)` = INTEGER + sub_type 2, `NUMERIC(4,1)` = SMALLINT + sub_type 1. DDL always emitted NUMERIC → ALTER was a silent no-op. Now emits DECIMAL when sub_type=2; `isSafeWiden` tolerates 1↔2.
3. **sub_type NULL on scaled integers** (old-restore artifact, e.g. CPE_TOTAL): normalized to 1 (NUMERIC) at schema read.
4. **Non-unique index definition mismatch** now auto DROP+CREATEd (`KindIndexRecreate`); UNIQUE stays a warning (create could fail on dup data after the drop).
5. **`decodeTriggerType` was wrong for multi-event triggers**: FB2.5 uses positional encoding `e1 + e2*8 + e3*32` (17=BEFORE INSERT OR UPDATE), NOT a bitmask — the old bitmask decode read 17 as single-event BEFORE INSERT, which would recreate triggers firing on the wrong events. Fixed + unit-tested against the known value table.
6. **`GRANT EXECUTE` needs `ON PROCEDURE`** — `GRANT EXECUTE ON "SP_X"` is a syntax error (~25 real errors across DBs).
7. **Cascade suppression**: constraints/triggers on a table being dropped whole are no longer dropped separately (they only produced "Table unknown" errors after the table drop).

## More perpetual-loop / ordering fixes (later on 2026-08-14, all validated live)

8. **Explicit ambiguous view projections FIXED**: when every view column has BaseField+Context, the whole projection is rebuilt fully qualified (guards: single plain SELECT, no DISTINCT/FIRST/SKIP, no top-level UNION, no computed columns — else source left untouched). Fixed VI_ITEMECF/VI_SAIDA, which failed to recreate even from master's own source.
9. **Orphan drops reordered dependents-first** (triggers → procedures → tables): an orphan procedure referencing TURNO blocked its DROP TABLE ("cannot delete COLUMN ... there are 1 dependencies", with RDB$DEPENDENCIES visibly involved only during the same run).
10. **Zero-scale NUMERIC**: `NUMERIC(1)` = SMALLINT + sub_type 1 + precision 1 + scale 0; rendering as plain SMALLINT never matches master (SP_DIGITOEAN's output param looped). `renderType` now emits NUMERIC/DECIMAL whenever sub_type∈{1,2} and precision>0, even at scale 0.
11. **Text columns compared in CHARACTERS, not bytes**: legacy master metadata can carry RDB$FIELD_LENGTH=22 with CHARACTER_LENGTH=20 (EMPRESA.INSCRICAO, MOVSAIDA.OBS) — no DDL reproduces the byte value, so byte comparison looped. Diff now compares CharLength for CHAR/VARCHAR.
12. **Descriptions of newly created tables/columns** are emitted in the SAME plan as the create (previously they only appeared on the next run — a 1628-change sync left a 10-description residue).

## Final state per real DB (2026-08-14, after user restored all targets to initial structure)

- 08-2023: 1 run → 0 changes. 10-2023: 0 changes. 08-2024: 1 run → 0 changes. All 0 errors, 0 data loss.
- 01-2024: converges except `constraint_add_pk VEICULO` — its single row has VEI_ID NULL; **user chose to leave the data as is** (permanent 1-error residue, exit 1) and **declined a data-checking NULL guard** for now.
- 09-2023: converges except **VIEW_RECEBIDOS** (+5 grant cascades): its UNION mixes RECEBER (old column types, changes policy-skipped: DATAE/DATAV are DATE on target vs TIMESTAMP on master; VALOR is DECIMAL(15,2) on target vs **FLOAT** on master — lossy, never automatic) with freshly created REC_NEGOCIADO (new types) → "Datatypes are not comparable in expression UNION". Genuinely data-blocked; permanent residue until columns are fixed manually. Orphan-table drops on this DB delete real rows (COMANDA etc.) by the user's mirror-master decision — flagged via row-count check + exit 1 each fresh restore.
