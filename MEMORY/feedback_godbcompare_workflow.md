---
name: feedback-godbcompare-workflow
description: "How this user likes to work on the GoDBCompare project — validation style, feedback style, root-cause expectations"
metadata: 
  node_type: memory
  type: feedback
  originSessionId: 77ba0bac-c84d-4177-ae46-eba46804f099
  modified: 2026-07-31T02:14:00.259Z
---

- **Always validate against real production databases, not just unit tests.** The user repeatedly pushes past "tests pass" to "run it against the actual customer databases." Real runs against `C:\Progs5\AldistAlvos\DADOS-*.GDB` (see [[reference-godbcompare-test-databases]]) have caught multiple real bugs that unit tests missed (PK naming collisions, wrong apply ordering, a Firebird lock-conflict bug from a missing Rollback). **Why**: this tool mutates real customer schemas, so confidence has to come from real data, not just synthetic fixtures. **How to apply**: after any change to `pkg/diff`/`pkg/ddl`/`pkg/apply`, rerun the CLI against the real DB set before considering the work done, and read the actual `Errors`/`Warnings` output rather than assuming success from exit code alone.

- **When something looks like a transient/environmental error, don't assume — reproduce and root-cause it.** A "lock conflict" error looked timing-related at first; the user's implicit expectation (established by how prior sessions went) is to actually isolate it (minimal repro program, compare against `isql` behavior) rather than paper over it with a retry-and-hope fix. The real cause turned out to be a missing `Rollback()` after a failed `Commit()` — a retry-with-delay band-aid was added first but kept failing identically, which was itself the signal to keep digging instead of accepting the mitigation. **How to apply**: if a fix doesn't fully resolve a bug on the first real-world retest, treat that as evidence the diagnosis was wrong, not as "needs more retries."

- **User gives short, direct correction/steering messages** (e.g. "views can be dropped since they have no data", "field order must match master exactly or legacy positional SQL breaks") and expects them translated into a full design + implementation, not just a narrow literal patch. Confirmed pattern: propose a plan (this project uses Plan Mode heavily), get a short confirmation or a redirect, then implement + test + validate against real DBs + update README.

- **The user proactively brings competing-tool output** (`Artefatos\*.SQL` from "IB DB Comparer") as a way to audit GoDBCompare's own gaps. Treat each new artifact as a diffing exercise: read it, cross-check specific claims against the actual live databases (don't trust the artifact blindly), then decide what's a real gap vs. a deliberate policy difference (e.g. the competing tool fully mirrors master including drops of things master never has; GoDBCompare deliberately does not drop tables/columns/data).

- Confirmed-good pattern (validated repeatedly without pushback): plan → implement → add unit tests → rebuild CLI → rerun against all 5 real target DBs → report a before/after error-count table. Keep using this loop for further GoDBCompare changes.
