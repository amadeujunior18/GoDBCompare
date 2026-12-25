---
name: reference-godbcompare-test-databases
description: Locations of real Firebird databases and comparison artifacts used to validate GoDBCompare
metadata: 
  node_type: memory
  type: reference
  originSessionId: 77ba0bac-c84d-4177-ae46-eba46804f099
  modified: 2026-07-31T02:13:42.486Z
---

- **Master (source of truth)**: `C:\Atualiza\DADOS.GDB`
- **Real production target snapshots** (used for end-to-end validation runs), in `C:\Progs5\AldistAlvos\`:
  - `DADOS-08-2023.GDB` (~10 MB, oldest/most drifted)
  - `DADOS-09-2023.GDB` (~45 MB)
  - `DADOS-01-2024.GDB` (~298 MB)
  - `DADOS-08-2024.GDB` (~280 MB)
  - `DADOS-10-2023.GDB` (~887 MB, largest)
- Another real target used earlier in the project: `C:\Progs5\AldistDakasa\DADOS.GDB`.
- Connection creds for all of the above: user `SYSDBA`, password `masterkey`.
- **`D:\demoApps\go\GoDBCompare\Artefatos\`** — where the user drops output from a competing commercial Firebird schema-compare tool ("IB DB Comparer v.1.15.Beta") run against the same master/target pair, for cross-validation of GoDBCompare's own diff logic. Two analyzed so far: `Result.SQL`, `Result2.SQL`. Expect more to appear here as the user keeps testing — worth re-analyzing each new one the same way (diff against what GoDBCompare currently does, look for gaps).
- Local synthetic test infra: `D:\demoApps\go\GoDBCompare\build\testdb\` — `master.fdb`/`target.fdb` (used by `pkg/godbcompare` end-to-end test), `apply_test.fdb` (used by `pkg/apply` live tests), `poc.fdb`, plus the `create_master.sql`/`create_target.sql`/`create_apply_test.sql` seed scripts that rebuild them from scratch when needed.
- `isql.exe` at `C:\Program Files\Firebird\Firebird_2_5\bin\isql.exe` — used throughout for manual verification/reproduction against real databases.
