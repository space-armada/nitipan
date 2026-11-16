# NIT-010 M1-M3: bring the internal/cli test package under its time budget

Date: 2026-11-15. Trigger: a `/work-queue` run over the queue row `NIT-010 M1-M3`, which fixes
`spec/bugs/20261114-cli-tests-near-go-timeout.md`. The proposal is
`spec/proposals/NIT-010-cli-test-package-time-budget.md`. All measurements come from the development machine, a macOS
checkout of nitipan on branch `develop`.

## Summary

Every test package now runs well under 300 s under `go test -race -count=1`. Before the run, the single `internal/cli`
package took 564.9 s against go's 600 s limit. Now `internal/cli` takes 216.4 s, `internal/cli/e2e/githook` 119.4 s,
and `internal/cli/e2e/push` 115.3 s. All three milestones ran:

- M1 audit: three tests retired, each folded into the test that owns its contract. 564.9 s to 551.0 s.
- M2 rig sharing: five tables build their rig once and restore a snapshot per row. 551.0 s to 454.4 s.
- M3 split: the shell-rig tests moved into two e2e packages, with shared helpers in `internal/cli/clitest`.

The review found that the split had opened a hole in Go's test cache, and it was fixed. NIT-010 is implemented, and
`spec/bugs/20261114-cli-tests-near-go-timeout.md` is closed as fixed.

## Run state

Base commit for the run and for the row: the commit with subject "spec: accept the cli test time budget proposal and
queue it".

| Milestone | Run status |
|-----------|------------|
| NIT-010 M1 | DONE |
| NIT-010 M2 | DONE |
| NIT-010 M3 | DONE |

No row is held or blocked. The specs live in the code repo, so every code commit is also a specs commit. The run is
finished.

Plan approval covers dropping M3 if M2 ends at or under 300 s. The proposal requires the user's approval for that drop.

## Run-level best guesses

- The audit report M1 names is a dedicated file, `spec/reports/20261115-nit-010-cli-test-audit.md`. The proposal names
  an audit report apart from the As built block. If wrong, it folds into this report with no other change.
- Per-test durations come from `go test -race -count=1 -json ./internal/cli`, since the repo has no timing tooling. No
  Makefile target is added, since the proposal rules out a per-file budget.
- Shared rigs reset the state each row depends on at the row's start, rather than relying on row order. This follows
  the proposal's isolation requirement and the existing pattern in `internal/cli/fence_mode_test.go`.
- A measurement taken while the machine is under load is re-run before it decides M3.

## M1: Audit the internal/cli tests

Commit: "cli: retire three e2e tests whose contracts other tests own". The audit itself is
`spec/reports/20261115-nit-010-cli-test-audit.md`. It lists every e2e test with its contract, primary owner, and
baseline duration.

Wall times, each from one run of `go test -race -count=1 -json ./internal/cli` on the development machine, with all
tests passing:

| Run | Package time |
|-----|--------------|
| Baseline, before any change | 564.9 s |
| After the three retirements | 545.8 s |
| After the review fixes | 551.0 s |

The 5 s rise after the review fixes is run-to-run noise plus a stopped-node step added to one test. The package's
top-level test times sum to the package time, since no test runs in parallel. The four shell-rig files
(`githook_e2e_test.go`, `push_e2e_test.go`, `push_classify_test.go`, `fence_mode_test.go`) hold 394.2 s of the 563.8 s
baseline sum. The package still sits about 250 s above the 300 s target.

Retired, each with the test that owns its contract:

- `TestAHostWithoutAtomicPushGetsALabeledLeaseCheckNotFencing` (8.1 s). Owned by the fence-mode tests' "a host without
  atomic push" row, the `fence=false` global-config test, and the hook-mode table. The `fence=false` test gained a
  check that the cause leads the error.
- The "an update hook that refuses the fence namespace" row of `TestAFencedPushFailsAsTheRulesSayForEachKindOfRemote`
  (6.9 s). Owned by the `hostRefusalTests` row "a host that refuses the fence ref only". That table gained a
  `WantOutput` field for git's own output lines.
- `TestTheUserPushesThroughTheHookWithNoFenceAndMirrorIsRefusedWithTheFetchHint` (14.1 s). Merged as a literal
  `git push --mirror origin` row into the mirror table, renamed `TestAMirrorPushInAnySpellingIsRefusedUntilTheFenceRefsAreHere`.

The `plantBrokerLease` helper lost a parameter that was always `"src"` once its one other caller was retired. Lint's
`unparam` check flagged it.

Checks: `make fmt` passed. `make ci` passed with 0 lint issues, and its `internal/cli` time was 552.5 s.
`proposals.py check` and `proposals.py freeze` were clean.

Best guesses from the implementer:

- The audit covers every test that uses the shell rig or the broker-and-node fixture, plus the subprocess race tests.
  Cheap in-process unit tests are grouped.
- The mirror test was renamed to say it covers every spelling. If the old name is preferred, only the name changes.
- Measurements carry the date 2026-11-15, when they ran. The machine date rolled to 2026-11-16 mid-run.

Review findings and dispositions:

- The audit grouped 56 broker-and-node tests by file, short of the check that names each test. Fixed: each test now has
  its own row. No duplicate turned up among them.
- A comment on `remoteFailureTests` narrated the removed row. Fixed: cut.
- After the retirements, no test proved that the host-refusal cause leads a "could not verify" error. The trace
  confirmed it. Fixed: `TestAnUnsetFenceModeFallsBackForOnePushAndTriesTheFenceOnTheNext` now stops the node at the end
  of each row and checks the ordering, on its existing rig.
- The retired non-atomic test used a whole-repo lease, while its owners use path-scoped ones. The trace found no
  difference: `fenceplan.Covering` treats the empty key as the repo root (`internal/fenceplan/plan.go:415-421`), and
  both the pusher and the hook reach it. Recorded in the audit, no code change.
- The ADR check found the diff consistent with ADR-09 and touching no other ADR.

Leads for M2, from the audit: the channel and pass tables in `githook_e2e_test.go` (65.7 s and 57.8 s, 17 paired rigs),
`TestAFencedPushFailsAsTheRulesSayForEachKindOfRemote` (about 6.5 s per row, one rig each), the two stray-fence-ref
tests that could share one rig, and the three commit-refusal tests that could share a paired rig.

Bugs found: none. ADR candidates: none. Unowned test failures: none.

## M2: Share rigs where the benefit is clear

Commit: "cli: share one rig per e2e table and restore it before each row".

Five tables now build their rig once. The new `rig.snapshot` copies everything under the rig root with `cp -a`. The
new `rig.restore` runs at each row's start. It empties the scratch directory, deletes the rest of the root, and copies
the snapshot back. It also points the rig at the row's own `t`, so failures land on the row. Only the long-lived agent
shells persist across rows. They hold no per-row state, since every script runs as a fresh `sh` process.

| Test | Rows | Before (s) | After (s) | Saved (s) |
|------|------|------------|-----------|-----------|
| `TestTheHookRefusesEveryChannelToTouchAnotherHoldersKeys` | 9 | 65.45 | 38.16 | 27.3 |
| `TestTheHookPassesWhatDoesNotCollide` | 8 | 57.82 | 33.89 | 23.9 |
| `TestAMirrorPushInAnySpellingIsRefusedUntilTheFenceRefsAreHere` | 4 | 35.59 | 13.47 | 22.1 |
| `TestAFencedPushFailsAsTheRulesSayForEachKindOfRemote` | 5 | 32.18 | 13.36 | 18.8 |
| `TestAHigherTokenOnTheRemoteIsRefusedBeforeGitRuns` | 2 | 10.77 | 5.90 | 4.9 |

Before is the post-M1 run (551.0 s package). After is the post-M2 run. A paired rig costs about 3.6 s to build, and a
restore about 0.2 s.

Wall time: `go test -race -count=1 ./internal/cli` took 454.4 s. Two `make ci` runs measured the package at 439.6 s and,
after the review fixes, 441.1 s. That is still above 300 s, so M3 runs.

Isolation proof: the package passed under `-shuffle=on` with seeds 1794819278207409000 and 1794819731852224000, and the
five shared tests passed again with seed 1794821002426872000 after the review fixes. `-shuffle` reorders only top-level
tests, so each of the 28 shared rows also ran alone with `-run '^Test$/^row$'`, before and after the review fixes. Each
run showed exactly one row PASS.

Sharing considered and rejected:

- The stray-fence-ref pair and the commit-refusal trio are separate top-level tests. Sharing needs a merge or a
  package-level rig, for about 3.6 s each.
- The fence-mode broker-and-node tables hold a live broker and node. A byte copy cannot restore them, and a hand-written
  reset would couple rows. Each row costs 1 s to 3 s.
- The small broker-and-node leads save about 1 s each, with live brokers.

The channel and pass tables still take about 72 s together. That time is git work under the hook, not setup, so more
sharing cannot reach 300 s.

Best guesses from the implementer:

- A byte-copy restore instead of a hand-written reset per row, as in `fence_mode_test.go`. It is stronger isolation
  than the plan's reference pattern. If wrong, only `restore` changes.
- No `t.Parallel` was added.
- In the higher-token test, the row's `git config` now runs after the agent's claim and commit. The review confirmed the
  fence key is read only at push time (`internal/cli/fencemode.go`, `internal/cli/push.go`), so the order is harmless.

Review findings and dispositions:

- `restore` skipped the scratch directory, so fixed-name paths such as `$SCRATCH/other` outlived a row. A second row
  cloning to the same name would fail. Only one row uses that name today. The trace confirmed the leak and that emptying
  scratch is safe, since no script is in flight when a row starts. Fixed: `restore` empties scratch. No regression test
  was added. No row fails on the leak today, so a test could only pin the fix, not reproduce the bug. The 28 rows-alone
  runs cover the change.
- The `restore` comment and the As built line overstated isolation. Fixed: both name the agent shells as the only state
  that persists.
- The `snapshot` and `restore` doc comments were dense single blocks. Fixed: split into paragraphs.
- The As built shuffle bullet did not say `-shuffle` leaves row order alone. Fixed.
- The ADR check found the diff consistent with ADR-09. Snapshot restores leave the agent processes alone, so the leases
  in the restored state directory stay paired with live holders, as ADR-04's liveness check needs.

Checks: `make fmt` clean. `make ci` passed with 0 lint issues. `proposals.py check` and `proposals.py freeze` clean.

Bugs found: none. ADR candidates: none. Unowned test failures: none.

## M3: Split the package if it still misses 300 s

Commit: "cli: move the shell rig tests into their own e2e packages".

M2 ended at 454.4 s, above 300 s, so M3 ran. The shell-rig tests moved out of `internal/cli` into two test packages, so
each gets its own go timeout. Times are `go test -race -count=1 <pkg>`, run one at a time, with all tests passing:

| Package | Time |
|---------|------|
| `internal/cli` | 216.4 s |
| `internal/cli/e2e/githook` | 119.4 s |
| `internal/cli/e2e/push` | 115.3 s |

A later `make ci`, with the three packages running in parallel, measured 216.4 s, 116.1 s, and 113.9 s.

Layout:

- `internal/cli/clitest` holds the shared helpers: the rig, the agent shells, the remote and fence helpers, the env
  names, and the assertions. It does not import `cli`, so `internal/cli`'s own tests can use it too.
- `internal/cli/clitest/nit` is a small `main` that does what the old `runAsNitipan` re-exec did. It calls the existing
  exported `cli.Execute` with the same fake process table.
- `internal/cli/e2e/githook` holds the channel and pass tables, the rebase and salvage tests, and the opt-in rebase cost
  measurement.
- `internal/cli/e2e/push` holds the real-hook push tests, the remote-failure and higher-token tables, and the hook-mode
  table.
- `internal/cli` keeps every test that needs package internals: the broker-and-node fixture tests, the race subprocess
  tests, the classifier table, one collateral-rejection rig test, and the fence key unit tests in the new
  `fencekey_test.go`.

No production export was added.

Best guesses from the implementer:

- Rig tests run a built `nit` command instead of re-executing the test binary. A re-exec would need the dispatch copied
  into each package's `TestMain`, which the proposal's "no copies across packages" rules out. The review compared the
  command with the old `runAsNitipan` line by line and found the same behavior. The `NITIPAN_TEST_AS_NITIPAN` switch is
  gone, since the built command is always nitipan.
- The command is built with `-race` when the test binary has it, so the subprocess keeps its race checking. The review
  confirmed the detection with a scratch module.
- The broker-and-node tests stayed in `internal/cli`, because their fixture is internal. That leaves 84 s of margin.
- The bug file kept its original "large" estimate line when closed.

Review findings and dispositions:

- `clitest.Cleanup` was exported but called only from `clitest.Main`. Fixed, folded into the next finding.
- The command was built into a temp dir that `Cleanup` removed after `m.Run`. A `-timeout` panic, an `os.Exit` inside a
  test, or a kill skipped the cleanup and left a race-built binary in `$TMPDIR`. The trace confirmed it. Fixed:
  `NitBinary` builds into a fixed per-user path under `os.UserCacheDir()`, through a temp file renamed over the target.
  Nothing needs cleanup, concurrent packages never see a partial binary, and every test binary rebuilds, so the copy
  never goes stale. `Cleanup`, `Main`, and the e2e packages' `TestMain` functions are gone. `make ci` ran both e2e
  packages concurrently and passed. No regression test was added, since a leak on a killed process cannot be asserted
  from inside that process.
- A comment in `cost_test.go` still said the test binary records the machine. Fixed.
- `spec/proposals/NIT-005-fencing-tokens.md:956` still names `go test ./internal/cli -run MeasureTheHook`. Left as is. It
  sits in a Decision Log entry of an implemented proposal, which records the command used on 2026-10-25. NIT-010's M3
  As built block gives the new path.
- The ADR check found the diff consistent with ADR-09 and ADR-05. The implementer's ADR candidate failed the "What
  Earns an ADR" bar. It is an easily reversed test layout mechanism, not an architecture decision. Not recorded.

Checks: `make fmt` clean. `make ci` passed with 0 lint issues. Each new package passed once under `-shuffle=on` (githook
seed 1794822497198388000, push seed 1794822615661589000). `proposals.py check` reported only the row-finishing work.
`proposals.py freeze` was clean.

The bug `spec/bugs/20261114-cli-tests-near-go-timeout.md` is closed as fixed, and `spec/bugs/index.md` says so.

Bugs found: none. ADR candidates: none recorded. Unowned test failures: none.

## Row and final review

The run had one row, so the row's range and the run's range are the same: from the base commit through the M3 commit.
One review served as both the row review and the final review, ADR review included. The range adds and edits no ADR.

Commit: "cli: link the nit command into the e2e test binaries".

Findings and dispositions:

- Go's test cache served stale results for the e2e packages after a production change. Confirmed. The e2e packages did
  not depend on `internal/cli` at compile time. They run a `nit` built by a subprocess `go build`, which the cache cannot
  see. Reproduced: `go list -deps -test ./internal/cli/e2e/push` listed no `internal/cli`, and a push test reported
  `(cached)` after a reachable edit inside `cli.Execute`. A blank import did not fix it, since the linker drops
  unreachable code and the cache keys on the linked binary. Fixed: the command's body moved into the new
  `internal/cli/clitest/nitlink` as `Run`. `nit/main.go` is one call to it. Each e2e package calls `nitlink.Hold()` from
  an `init`, which links `Run` into the test binary. The test binaries link exactly what the command runs, so no list of
  dependencies can drift. After the fix, the same edit forced a re-run. No regression test was added: proving it means
  editing source and re-running `go test` from inside a test. The `go list` and edit-and-rerun checks pin the fix.
- The built command sat at one per-user path shared by every checkout. Two checkouts building at once could run each
  other's code. The repo has worktrees, so the case is real. The trace confirmed the interleaving. Fixed: the path is
  keyed by the first 8 bytes of the SHA-256 of the module root's absolute path.
- A stray blank line split two Decision Log bullets. Fixed.
- A `clitest.go` doc comment described the old re-exec. Fixed.
- The ADR check found the range consistent with ADR-09, ADR-05, and ADR-07. Only `_test.go` files and the test command
  import `clitest`, and only `clitest` names the `NITIPAN_TEST_AS_*` variables. No production code reads them.

ADR candidates from the fix implementer, checked against "What Earns an ADR" and not recorded: linking a
subprocess-built test binary's code into the test binary, and keying built test helpers per checkout. Both are
easily reversed test mechanisms local to `internal/cli`, not architecture decisions.

Checks: `make fmt` clean. `make ci` passed with 0 lint issues. Package times in `make ci`: `internal/cli` 219.1 s,
githook 117.7 s, push 114.9 s. `proposals.py freeze` clean.

Left for the user: `~/Library/Caches/nitipan-clitest/nit-race` is a stale file from the old shared path. The sandbox
refused to delete it. It is harmless.

## Status

Changed:

- Test code under `internal/cli`, in four commits on `develop`: "cli: retire three e2e tests whose contracts other tests
  own", "cli: share one rig per e2e table and restore it before each row", "cli: move the shell rig tests into their own
  e2e packages", and "cli: link the nit command into the e2e test binaries".
- No production code changed.
- NIT-010 is implemented. Its queue row moved to `history.md`. The bug is closed.

Open:

- `spec/proposals/NIT-005-fencing-tokens.md:956` names the old `go test ./internal/cli -run MeasureTheHook` path. It
  records the command used on 2026-10-25 in an implemented proposal, so it was left as is. The test now lives in
  `./internal/cli/e2e/githook`.
- `~/Library/Caches/nitipan-clitest/nit-race` is a stale file from before the per-checkout path. It is harmless and
  can be deleted by hand.
- No row was held or blocked. No stash was made. No ADR candidate passed the bar.
