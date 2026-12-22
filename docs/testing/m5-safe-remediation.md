# M5 safe remediation validation

Date: 2026-12-22. Branch: `feat/m5-implementation`, published to origin. Baseline: merged M4
`a2f101eae28fd9e1632958393849034764f7f10d` (PR #4). Core implementation through `1f17d89`.
The subsequent test-only commit adds explicit CLI resume coverage; runtime source is unchanged.
[ADR 0007](../adr/0007-m5-guarded-remediation.md) was committed as `6117826` before code.
Its administrative date label says December 21; the actual commit and implementation date is December 22.
Accepted ADR content remains immutable.

## Executed gates

Go floor 1.26.0, toolchain **go1.26.12**, Windows amd64. Native race uses CGO and the installed
MSYS2 UCRT64 GCC. `make build` disables CGO for its static output. Baseline M4 test/build passed
before implementation with go1.26.11; M5 updates the patched toolchain without changing the floor.

| Check | Result |
|---|---|
| `make VERSION=m5-local test race lint build check-docs` | Passed; all packages, Windows race, vet, generated rule pages, static build; golangci-lint **0 issues** |
| `govulncheck -test ./...` with go1.26.12 | **No vulnerabilities found** |
| Linux `go test -race -count=1 -timeout 120s ./...` | Passed in `golang:1.26.12`, non-root UID/GID 65534, 3 CPU/3 GiB limits, read-only source mount |
| Added CLI resume tests under native `-race` | Passed in CLI and built-binary integration packages; subsequent lint/docs checks passed |
| CGO=0 Windows/Linux/Darwin, amd64/arm64 | All six builds passed; sizes below |

The canonical native run includes all 172 unchanged golden cases, schema checks, M4 bundle and
report tests. Native integration took 20.610 s; Windows race integration took 23.233 s.
Linux race integration took 30.777 s. Native macOS runtime tests and the final three-OS GitHub
matrix now pass in [M5 CI](https://github.com/Shellghostt/EnvDoctor/actions/runs/50930880430). Static Darwin compilation remains separate evidence.
The branch is now published; no PR or merge has been performed. Final M5 CI passes.

The first native lint run reported four simplification findings, fixed without exclusions.
Native ACL testing exposed the informational Windows auto-inheritance flag; validation now accepts
that flag while still requiring a protected DACL with exactly current-user/SYSTEM entries.
Docker was initially stopped; the Linux check was rerun successfully after starting Desktop hidden.
No existing project services, volumes or data were removed.

## Acceptance and failure coverage

| Contract | Executed evidence |
|---|---|
| Dry run has no writes | Planner/CLI and built CLI compare target, process PATH and missing state directory before/after; list and recovery previews are read-only |
| Only bounded safe ENV003 proposals authorize mutation | Pure proposal and planner tests retain unknown/relative/variable/UNC/empty/duplicate entries; require fresh missing evidence and a surviving directory; denied/cancelled inspection fails closed |
| Profile and registry preservation | Exact bytes, line endings and supported metadata restore; native private test keys exercise REG_SZ/REG_EXPAND_SZ and preserve unknown tokens; real user Environment key is untouched |
| Elevation/manual guard | CLI/planner tests refuse elevation-required or irreversible proposals even with `--yes`; other rules print advice |
| Persist before mutation | Prepared journal and output-error tests; before/after images are checked independently of displayed output |
| Resume and undo | Injected interruption before/after apply and undo; prepared cancellation; completed calls inert; explicit CLI resume finalizes an already-written target without changing its modification time |
| Real process interruption | Child processes pause after intent, stage write, target write and undo boundaries; another process cannot acquire the lock; kill releases lock; resume restores a complete supported image and removes owned stages |
| Conflicts and bounds | External edits, stale missing evidence, symlink/reparse/permission errors, cancellation, unsupported types, corrupt/noncanonical/duplicate JSON, history and byte capacity fail closed |
| Private state | Unix permission checks plus native Windows ACL inspection require protected current-user/SYSTEM access; state namespace cannot be selected as profile |
| Actual CLI | Isolated HOME/USERPROFILE and real built executable test preview/apply/list/resume/undo, output privacy and conflict refusal |

Tests live in `internal/fix/*_test.go`, `internal/cli/fix_test.go` and
`tests/integration/m5_test.go`. Private native registry keys are under
`HKCU\Software\EnvDoctorM5Tests`, never `HKCU\Environment`. Profiles and homes are temporary.
No repair was applied to the developer's actual profile or PATH. Process-pause hooks exist only
in tests; the product binary has no environment-controlled crash or target override.

## Resource observation and limits

`go test -count=1 -v -run TestM5RepeatedApplyUndoReleasesResources ./internal/fix` measured
12 apply/undo cycles after warmup: **1.0258825 s**, retained Go heap after GC
**428,088 → 510,376 bytes** (82,288 bytes), goroutine delta **0**. The test checks exact restored
target and no owned stage leaks, with retained-heap delta bounded at 8 MiB and goroutine delta at 2.
This measures a bounded synthetic lifecycle, not peak RSS or universal leak freedom.

Independent limits cover 64 KiB PATH, 1,024 entries, 4,096-byte entries, 1 MiB profiles,
4,096 newline characters, 128 records and 16 MiB journal. Oversized history is refused before
target mutation; no automatic pruning loses recovery images. Large journal allocation is bounded.

| Static target | Bytes |
|---|---:|
| windows/amd64 | 5,692,928 |
| windows/arm64 | 5,285,376 |
| linux/amd64 | 5,341,346 |
| linux/arm64 | 5,111,970 |
| darwin/amd64 | 5,419,776 |
| darwin/arm64 | 5,156,690 |

These six sizes describe the initial local build. After the Windows metadata correction below,
native windows/amd64 rebuilt at 5,700,608 bytes and windows/arm64 at 5,292,032 bytes. Unix source
is unchanged. These remain verification artifacts, not signed releases. Raw logs and binaries remain under
the workspace's ignored `.codex-temp/envdoctor-m5-*` paths. Primary logs: `envdoctor-m5-final-native.log`,
`envdoctor-m5-linux-race.log`, `envdoctor-m5-security.log` and `envdoctor-m5-resources.log`.
The read-only Linux container used temporary caches and was removed on completion.

## Practical limits

Only supported static profiles and current-user registry PATH can be repaired. See the
[usage/recovery guide](../guides/safe-remediation.md) for exact syntax, privacy and metadata scope.
Persisted readback does not update existing process environments. Exact comparison guards detect
unrelated edits but do not create a transaction with other editors. Atomic local profile replacement
and recorded recovery cover tested process termination; network filesystem and arbitrary power-loss
guarantees are outside scope. Checksums detect corruption, not malicious edits by the journal owner.
Three-OS published CI passes; no merge or release has been performed.

## Published CI follow-up

The first published Windows run caught a platform difference absent on the developer host:
legacy ACLs gained the automatic-inheritance bookkeeping marker, and an unrequested primary-group
field appeared in the original descriptor but not the replacement. `9c32487` explicitly queries
and restores the primary group and normalizes only `SE_DACL_AUTO_INHERITED` in comparable images.
It retains exact owner/group/ACE rights, ACE inheritance flags, protection and content checks.
The regression test rejects changes to each of these fields, including the auto-inherit request flag.
Microsoft documents the marker set by the modern setter in
[automatic propagation](https://learn.microsoft.com/en-us/windows/win32/secauthz/automatic-propagation-of-inheritable-aces).

After this fix, every Windows repair/recovery test passed except an independent privacy assertion
that compared a numeric current-user SID with Windows' `LA` alias. `6cc9c94` changes that assertion
to inspect native ACEs and compare SID identities, requiring exactly current-user/SYSTEM allow
entries with full file rights and a protected DACL. Production privacy checks were unchanged.
The final local relevant Windows race packages pass (fix 5.886 s, CLI 18.709 s, integration 23.550 s),
as do native lint/build/docs, the repeated audit and the Windows arm64 static build. The final
privacy/metadata tests also pass under race detection. Published final CI status is recorded below.

Final source CI: [run 50930880430](https://github.com/Shellghostt/EnvDoctor/actions/runs/50930880430) at `6cc9c94` passed all five jobs: Windows, Ubuntu and macOS
race/tests/builds, lint and the vulnerability scan. This supersedes the initial failed Windows
runs; no test, safety guard, budget or permission requirement was disabled.
