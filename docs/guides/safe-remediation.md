# Safe remediation and recovery

M5 implements one automatic action: remove confirmed missing literal absolute PATH entries
under ENV003. `diagnose` continues to give advice without applying changes. Other rules,
elevation-required proposals and unsupported profiles remain manual even with `--yes`.

## Preview and apply

On Windows the default target is the current user's `HKCU\Environment\Path`, preserving
`REG_SZ` versus `REG_EXPAND_SZ`. Machine registry values are outside scope. On Unix the
known shell selects an existing `.bashrc`, `.zshrc` or `.profile`; unknown shells require
manual selection. An explicit `--profile` selects an existing regular file inside your home.

```text
envdoctor fix
envdoctor fix --profile /home/me/.profile
envdoctor fix --profile /home/me/.profile --yes
```

Use your actual existing profile path. Windows can explicitly select a supported PowerShell
profile with `--profile`. Preview prints the target and exact before/after PATH values.
Without `--yes`, no target, state directory, lock or journal is created or modified.
Apply previews again, prints a recovery ID, checks fresh evidence and records intent before
changing the target. Successful apply reads the persisted value back. A no-change plan creates
no history. No shell command or interpreter is executed.

Supported profiles contain only blank lines, comments and static single-quoted assignments,
with exactly one PATH assignment: POSIX `export PATH='/usr/bin:/missing'` (export is optional),
or PowerShell `$env:Path = 'C:\Tools;C:\missing'`. PowerShell doubled apostrophes are supported.
Complex scripts, interpolation, multiple PATH assignments and creating new profiles are manual.
Unrelated bytes and line endings remain intact. POSIX mode/group or Windows owner/DACL are
preserved; inode, timestamps and arbitrary extended metadata are outside this contract.
Windows also preserves the primary group. Comparable security descriptors omit only Windows'
auto-inherited bookkeeping marker; owners, groups, ACE rights/flags and inheritance protection
remain part of conflict detection and readback verification.

Order, duplicate entries, empty entries, relative paths, variable references and UNC paths are
retained. Inspection errors are not missing-directory evidence. At least one known existing
directory must remain. Symlinks, reparse points, read-only targets and paths outside home are
refused. The `.envdoctor` state namespace cannot be a profile target.

Persisting PATH does not change the invoking shell or other running processes. Reload the
selected profile when appropriate, or use a fresh login session. Windows registry persistence
does not broadcast an environment-change notification.

## History, interruption and undo

```text
envdoctor fix --list
envdoctor fix --undo <32-character-record-id>
envdoctor fix --undo <32-character-record-id> --yes
envdoctor fix --resume <32-character-record-id>
envdoctor fix --resume <32-character-record-id> --yes
```

`--list` is read-only; undo and resume also preview by default. Recovery selects its recorded
target, so it cannot be combined with `--profile` or `--rule`. A pending operation blocks new
applies. Resume compares the actual target with both recorded images: it completes the intended
change from before, or finalizes history if after is already present. Undo can cancel a prepared
apply that has not changed its target. Interrupted undo is resumed toward the original image.
Repeated completed resume/undo operations are inert.

An unrelated edit produces a conflict. There is no force option. Preserve the file and private
history and inspect the conflict before making a manual change. If output fails after mutation,
`--list` still discovers the recovery ID. An OS lock prevents concurrent EnvDoctor transactions
and releases on process exit. Profiles use a synced same-directory stage and atomic rename;
recovery reclaims only validated stages owned by the corresponding record. Registry updates
write one value. There is no transaction with unrelated editors, network-filesystem guarantee
or general power-loss guarantee.

The private canonical JSON journal is `~/.envdoctor/fixes.log`. Records move through `prepared`,
`applied`, `undo-prepared` and `undone`; each includes complete before/after target images and a
corruption-detection digest. This digest does not authenticate the journal against its owner.
Unix state uses directory mode 0700 and file mode 0600. Windows uses protected current-user and
SYSTEM ACLs. **History can contain secrets from other assignments in a profile.** Keep it private;
it is excluded from diagnostic bundles and is not suitable for sharing. Preview also exposes
the selected PATH to the output destination.

## Bounds and exits

PATH is limited to 64 KiB, 1,024 entries and 4,096 bytes per entry. Profiles are limited to
1 MiB and 4,096 newline characters. History is limited to 128 records and 16 MiB. Capacity,
permission, cancellation, corruption and unsupported metadata failures stop before a new target
change. History is never silently pruned or truncated; keep it intact for recovery.

`fix` exits 0 for success, preview or no eligible change; 1 for manual-only advice; 3 for an
operation/output failure; and 4 for invalid usage. Fixture and bundle evidence cannot authorize
repairs. See [validation](../testing/m5-safe-remediation.md) and [ADR 0007](../adr/0007-m5-guarded-remediation.md).
