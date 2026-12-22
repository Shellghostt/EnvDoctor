# ADR 0007 — Guarded user PATH remediation

- Status: accepted for local M5 implementation before code
- Date: 2026-12-21
- Extends: ADRs 0001/0005/0006; preserves diagnosis, rule and bundle contracts
- Supersedes: ADR 0003's Go 1.26.11 patch pin only

## Scope

M4 is merged through PR #4 at `a2f101eae28fd9e1632958393849034764f7f10d`.
M5 implements ENV-027/028: preview, explicit apply, verification, interruption recovery and undo.
The initial automatic action removes only literal absolute PATH entries whose fresh metadata
conclusively proves absence and which the pure ENV003 rule proposes. It preserves entry order,
duplicates, empty entries, variable references, relative entries and other unknown evidence.
At least one inspected existing directory must remain. Other rules remain manual advice.
Diagnosis and bundles never execute remediations; their v1 schemas and 172 golden cases remain unchanged.

## Targets and authority

- Windows defaults to the current user's `HKCU\Environment\Path`, preserving its string value type.
  No machine registry target exists. Tests use isolated keys, never the real user PATH.
- `--profile` selects an existing regular file inside the user's home. Linux/macOS support exactly
  one single-quoted literal `export PATH='...'` line. Windows supports exactly one literal
  `$env:Path = '...'` line, with doubled single quotes. All surrounding bytes/line endings remain.
  Complex, interpolated or multiple PATH assignments require manual editing; no shell is evaluated.
- POSIX default profiles follow a known shell (`.bashrc`, `.zshrc`, `.profile`); unknown shells need
  an explicit profile. No automatic creation of a shell profile or change to the caller's environment.
  Persistent changes apply to future environments; the CLI cannot modify its parent shell.
- Symlink/reparse targets and unsafe ancestors are rejected. File I/O is anchored to the user's
  home and pinned parent directories. Only local supporting filesystems are in scope.
- Outside-home/elevation-required and nonreversible proposals are displayed only, including with
  `--yes`. No arbitrary command, package installation, process termination or privilege escalation
  executor is introduced. Rules propose operations; a fixed operation allowlist controls execution.

## Preview, apply and journal

`fix` defaults to ENV003. Without `--yes`, planning reads live target metadata but creates no directory,
lock, journal, backup or target. Before/after PATH assignments and verification scope are shown.
`--rule`, `--profile`, `--list`, `--resume ID` and `--undo ID` are bounded additive command options;
unsupported combinations fail before writes. Saved fixtures/bundles never authorize a live fix.

Actual mutation acquires an OS-released exclusive lock in private `~/.envdoctor`, rereads the target,
and checks its before image and fresh absence evidence. Every target update is preceded by a synced,
atomically published version-1 record in `~/.envdoctor/fixes.log`. The record contains ID, time, rule,
target, complete before/after images and state. This private local recovery material is never bundled.
Profile mode/permission metadata and registry value type participate in verification/undo.

States are `prepared`, `applied`, `undo-prepared`, `undone`. Only an explicit `--yes` mutation updates
them. Read-back verification precedes `applied`/`undone`. A pending record prevents a second apply.
Resume compares the actual target with both recorded images: perform the missing step only if the
before image matches, recognize an already completed step if the after image matches, otherwise stop
with a conflict. Undo writes its intent first and restores only an unchanged recorded after image.
Prepared apply can also be undone without first completing it. Repeated completed resume/undo is inert.

File replacement stages a private same-directory file, writes/syncs/closes it, preserves supported
permission metadata, then atomically renames it. Registry replacement uses one string-value write
and a read-back check. The record remains recoverable if interruption occurs between these steps.
Profile/registry replacement and the journal cannot share one OS transaction; the state machine
resolves this gap without claiming power-loss or network-filesystem guarantees.

The lock serializes EnvDoctor processes. Exact image checks detect intervening external edits;
this is not an atomic transaction with unrelated editors that ignore the lock. Conflicts never
trigger a force overwrite. Journal corruption, missing history, unsupported targets and metadata
errors fail closed. Undo does not overwrite later unrelated changes.

## Bounds and packaging

PATH: 64 KiB / 1,024 entries; individual entry: 4,096 bytes; profile: 1 MiB; journal: 16 MiB /
128 records; one target per operation. No silent truncation or automatic history pruning. Full
history rejects another apply before target mutation. IDs are independent random 128-bit hex values.
Errors use fixed messages; local previews intentionally show the selected local PATH changes.

`internal/fix` is an explicit OS boundary for selected targets, private journal and locks, alongside
`internal/system`, bundle publication and terminal control. Pure proposal code remains in diagnostic.
Use existing dependencies and Go 1.26.12 (same language floor 1.26.0), incorporating the December
standard-library security patch already validated for EventRelay. Audit this repository independently.

## Acceptance

Real filesystem/isolated-registry tests must establish preview nonmutation, fresh-evidence/conflict
guards, exact apply/undo, elevation refusal, before/after records, private permissions, bounded work,
concurrent process locking and interruption before/after target replacement. Built CLI cases must
exercise the flags, fixed errors and recoverable IDs. Existing golden/schema/bundle/purity tests,
canonical test/race/lint/build/docs gates, six target builds and vulnerability audit must pass.
Cross-platform CI/publication is recorded separately; no merge, release or actual machine repair is
authorized by the implementation task. Local validation uses synthetic homes, profiles and keys.
