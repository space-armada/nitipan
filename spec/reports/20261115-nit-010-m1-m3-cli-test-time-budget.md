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
| NIT-010 M2 | IN PROGRESS |
| NIT-010 M3 | QUEUED |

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

Queued.

## M3: Split the package if it still misses 300 s

Queued.

## Status

In progress.
