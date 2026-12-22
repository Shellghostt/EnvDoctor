# M5: add guarded ENV003 PATH remediation and recoverable undo

## What this changes

ENV-027/028: developers can preview confirmed missing literal PATH entries, then explicitly
apply bounded cleanup to supported static home profiles or current-user Windows registry PATH.
Private before/after history supports guarded undo and interruption recovery. `diagnose` retains
its existing behavior; twelve rules, schemas and 172 golden cases are unchanged.

## Why

ENV003 previously offered manual advice only. [ADR 0007](../adr/0007-m5-guarded-remediation.md)
permits this narrowly scoped automatic action with fresh evidence, no shell execution or elevation,
private intent before mutation, exact image comparison, atomic profile replacement, readback and
recoverable history. Complex profiles and other rules remain manual, including under `--yes`.

## How it was verified

```text
GOTOOLCHAIN=go1.26.12 make VERSION=m5-local test race lint build check-docs
GOTOOLCHAIN=go1.26.12 govulncheck -test ./...
```

Windows native gates pass; lint reports 0 issues and the audit reports no vulnerabilities.
The full Linux race suite passes in a non-root, read-only-source container. All six static
Windows/Linux/Darwin amd64/arm64 builds pass. Tests use temporary homes/profiles and private
registry test keys, cover real process termination and OS locking, and refuse external edits,
unsafe targets, corrupt history and capacity violations. Twelve apply/undo cycles retained
82,288 bytes after GC with zero goroutine growth. See [validation](../testing/m5-safe-remediation.md).

[Final native Windows/Ubuntu/macOS GitHub CI](https://github.com/Shellghostt/EnvDoctor/actions/runs/50930880430) passes, including race, tests, builds,
lint and the vulnerability scan. Native macOS evidence comes from CI. Profile metadata preservation is limited to supported
mode/group or owner/DACL; persisted configuration does not update existing process environments.
Complete before/after history can contain secrets and must remain private. See
[usage and recovery](../guides/safe-remediation.md) for exact scope and failure handling.

## Checklist

- [x] Tests added for behavior and failure boundaries
- [x] Native lint passes
- [x] Usage, architecture, milestone and status documentation updated
- [x] ADR accepted before implementation
- [x] Claims distinguish local checks from published native CI
- [x] No real environment repair, secrets or customer data added
- [x] Final published three-OS CI passes before merge

This is a review draft for the published `feat/m5-implementation` branch. No PR has been created.
