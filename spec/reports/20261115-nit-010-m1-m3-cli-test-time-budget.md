# NIT-010 M1-M3: bring the internal/cli test package under its time budget

Date: 2026-11-15. Trigger: a `/work-queue` run over the queue row `NIT-010 M1-M3`, which fixes
`spec/bugs/20261114-cli-tests-near-go-timeout.md`. The proposal is
`spec/proposals/NIT-010-cli-test-package-time-budget.md`. All measurements come from the development machine, a macOS
checkout of nitipan on branch `develop`.

## Summary

In progress.

## Run state

Base commit for the run and for the row: the commit with subject "spec: accept the cli test time budget proposal and
queue it".

| Milestone | Run status |
|-----------|------------|
| NIT-010 M1 | DONE |
| NIT-010 M2 | DONE |
| NIT-010 M3 | IN PROGRESS |

No row is held or blocked. The specs live in the code repo, so every code commit is also a specs commit.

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

Queued.

## Status

In progress.
