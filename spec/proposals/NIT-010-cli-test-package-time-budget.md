# NIT-010: Bring the internal/cli test package back under its time budget

**Status:** implemented
**Created:** 2026-11-15
**Updated:** 2026-11-16

## Dependencies

- None.

## Impacts

- None.

## Summary

The `internal/cli` test package runs 560 s under `-race`. Go's default per-package limit is 600 s. This proposal
restores a safe margin without raising the limit.

## Motivation

`make test` runs `go test -race ./...` with no `-timeout`. Each package gets go's default of 10 minutes.

`internal/cli` took 501 s after the porcelain classifier landed. It took 568 s to 587 s after the fence modes landed. One
run during the fence-mode work hit the limit and failed with a timeout panic, though no test had failed. A verification
on 2026-11-15 measured 560.4 s, about 40 s under the limit.

A slower machine, or a few more e2e tests, will fail `make ci` with no test at fault. The margin shrinks with every new
e2e test.

The package holds most of the e2e tests. Each rig test re-runs the test binary as `nit` through shell scripts against
local bare remotes. The wide tests start httptest brokers and nodes. The package is one unit for go's timeout, so its
whole wall time counts against the limit.

The bug is `spec/bugs/20261114-cli-tests-near-go-timeout.md`.

## Design Decisions (Settled)

- Raising `-timeout` is out. It hides the cost and does not reduce it. The testing standard rules it out.
- The audit comes first. It names the contract each e2e test proves and that contract's primary owner. A test is retired
  only when another test already owns its contract. Cutting time is never a reason by itself to retire a test.
- Rigs and fixtures are shared where sharing has a clear benefit. Each change that shares a rig records what it saves,
  such as seconds of setup per row. It also records why the rows stay isolated. Repetition is fine where sharing would
  save little or would couple rows that should stay independent.
- The package is split only if the audit and rig sharing do not reach the target. A split moves e2e groups into their
  own packages, so each one gets its own timeout. Shared helpers then live in one test utility package.
- No per-file budget. Its upkeep costs more than it buys here.
- The target is half of go's default limit: 300 s for each test package, measured with
  `go test -race -count=1 <package>` on the development machine. One feature, the fence modes, added roughly 70 s to
  85 s. Half the limit leaves room for several such features. It also absorbs a run slowed by machine load. If the
  package is split, each resulting package carries the same 300 s target.

## Design Decisions (Open)

None.

## Risks

- **Retiring tests drops coverage another test did not own** — likelihood: medium, impact: medium.
  Mitigation: the audit names each contract's primary owner before retiring any test.
- **Shared rigs leak state between rows** — likelihood: medium, impact: medium.
  Mitigation: run the shared-rig tests in the original order and in shuffled order before landing.
- **The package grows back past the margin** — likelihood: medium, impact: low.
  Mitigation: a per-file budget or a recorded package time catches the drift early.

## Milestones

### M1: Audit the internal/cli tests

**Status:** DONE

Find which tests prove a contract that another test already owns.

- A baseline wall time for `go test -race -count=1 ./internal/cli` is recorded in the As built block
- Each e2e test in the package has its contract and that contract's primary owner recorded in the audit report
- Every retired test names the test that owns its contract, and that owner still passes
- No contract loses its only proving test
- The wall time after the retirements is recorded in the As built block

**As built:**

The baseline of `go test -race -count=1 ./internal/cli` was 564.9 s on 2026-11-15, with every test passing. The package
time is the sum of its tests, since none run in parallel. The package took 551.0 s after the retirements and the review
edits, 13.9 s lower. An earlier run of the retirements alone took 545.8 s. The two differ by about 5 s of run-to-run
noise, plus a stopped-node step of about 1 s.
Both figures, the per-test durations, and the audit are in `spec/reports/20261115-nit-010-cli-test-audit.md`.

- The audit listed every e2e test with its contract and owner, including the 56 broker and node tests, and found no
  duplicate among them. It retired three rig tests and kept the rest. Each retired test's owner is named in the report.
  Their distinct assertions moved into the owners first, and the owners still pass. The three are the non-atomic host
  test in `push_e2e_test.go`, the update-hook row of the remote-failure table in `push_classify_test.go`, and the
  user-mirror test in `push_e2e_test.go`, which became a row of the mirror table.
- Most tests that look alike prove different contracts. The leads for host refusal, legacy keys, no-lease agents, branch
  deletion, and commit refusal were each checked against the code and kept, with the reason in the report.
- The four shell-rig files hold 394 s of the 565 s. A paired rig costs about 3.8 s at most. The audit marks the
  channel and pass tables of `githook_e2e_test.go` as the main lead for M2. The stray fence ref pair in `push_e2e_test.go`
  is a smaller one.
- The retirements cut about 20 s of test time. The package is still about 250 s above the target, so M2 and M3 remain.

### M2: Share rigs where the benefit is clear

**Status:** DONE

Cut repeated setup in the tests that remain after the audit.

- Each change that shares a rig records the seconds it saves and why its rows stay isolated
- The shared-rig tests pass with `-shuffle=on` as well as in their written order
- The wall time after the sharing is recorded in the As built block

**As built:**

`go test -race -count=1 ./internal/cli` took 454.4 s after the sharing, from 551.0 s. A second run of the same code
through `make ci` took 439.6 s. The package is about 154 s above the 300 s target, so M3 runs. The per-table savings, the
isolation argument, and the leads left alone are in `spec/reports/20261115-nit-010-cli-test-audit.md`, section "Rig
sharing".

- Five tables now build one rig and restore it for each row: the channel and pass tables of `githook_e2e_test.go`, the
  mirror table of `push_e2e_test.go`, and the remote-failure and higher-token tables of `push_classify_test.go`. They
  saved 27.3 s, 23.9 s, 22.1 s, 18.8 s, and 4.9 s, 97 s in all.
- A row starts from a byte copy of the rig as it was after setup. The copy holds the repository, the state directory,
  the home directory, and any remote. The scratch directory is emptied too. Only the agent shells persist across rows.
  They hold no per-row state, since each script they run is a fresh process. This is stronger than the reset by hand
  that `fence_mode_test.go` uses for its hook-mode table, and it needed no per-row cleanup list.
- The rest of each table's time is git work under the hook, not setup. A paired rig costs 3.6 s, and a restore 0.2 s.
  The channel and pass tables still take 72 s, so sharing cannot reach the target alone.
- Sharing stopped at tables. The tests that each build a paired rig on their own need a rig shared across top-level
  tests, or a merge under a new name, for about 3.6 s each. The fence-mode rows hold a live broker that a copy cannot
  restore. Both are recorded in the report with their reasons.
- The package passed twice under `-shuffle=on`, with seeds 1794819278207409000 and 1794819731852224000, and once in
  written order. `-shuffle` reorders only top-level tests, not the rows within a table. Row-order
  independence rests on each of the 28 rows passing alone under `-run '^Test$/^row$'`.

### M3: Split the package if it still misses 300 s

**Status:** DONE

Move e2e groups into their own packages, so each gets its own timeout. This runs only if M2 ends above 300 s. If M2
ends at or under 300 s, this milestone is dropped, with the user's approval and a Decision Log entry.

- Every resulting test package runs in 300 s or less under `go test -race -count=1`, and each time is recorded in the
  As built block
- Shared test helpers live in one test utility package, with no copies across packages
- `make ci` passes

**As built:**

The shell rig tests moved into two test packages, so each has its own go timeout. `go test -race -count=1` of each
package alone took these times on 2026-11-16, with every test passing. The three together are 451 s, against 454.4 s
before the split, so the split moved the work without changing its cost.

| Package | Time | Holds |
|---------|------|-------|
| `internal/cli` | 216.4 s | Everything that was not moved, including the wide fixture tests, the fence modes on the wide fixture, and the race subprocess tests. |
| `internal/cli/e2e/githook` | 119.4 s | The channel and pass tables, the rebase and salvage tests, and the opt-in rebase timing test. |
| `internal/cli/e2e/push` | 115.3 s | The real-hook push tests, the remote-failure and higher-token tables, and the hook-mode table. |

`make ci` passed, and ran the three packages in parallel at 215.8 s, 116.6 s, and 113.8 s. Each new package passed once
under `-shuffle=on`, with seeds 1794822497198388000 and 1794822615661589000. `internal/cli` has 84 s of margin under the
target, and the two new packages about 180 s. Where each audited test went is in `spec/reports/20261115-nit-010-cli-test-audit.md`,
section "Test locations after the split".

- The shared helpers are in `internal/cli/clitest`. It holds the rig, its agent shells, the remote and fence helpers,
  the env names, the fake process table's start times, and the two assertions that both the rig packages and `internal/cli`
  use. `internal/cli` reaches the assertions and the start times through it, so there is one copy of each.
- A rig test no longer re-runs the test binary as `nit`. `clitest.NitBinary` builds `internal/cli/clitest/nit`, a small
  command that runs `nitlink.Run`, which calls the exported `Execute` with the same environment-driven fake process table that `runAsNitipan`
  had. It builds once per test binary, with `-race` when the test binary has it. The build goes to a fixed path in the
  user's cache directory, one file for each race setting in each checkout. The directory name holds a short hash of the
  checkout's root, found from the nearest `go.mod` above the test's working directory. Two checkouts, such as a worktree
  and the main tree, then never rename their binaries over each other. Each build writes a file of its own and renames
  it over that path, so packages that build at once never see a partial binary. An earlier draft built into a temporary directory
  that `TestMain` removed. A timeout panic, an `os.Exit` in a test, or a kill skips that removal and leaves a race-built
  binary behind, so the fixed path replaced it. No package needs a `TestMain` for this, and none copies the dispatch.
  The alternative was a copy of `runAsNitipan` in each package, since `clitest` cannot import `cli` and also be used by
  the tests inside `cli`.
- Go's test cache cannot see the subprocess build, so the first split left a hole. The e2e packages did not depend on
  `internal/cli`, and a change to production code could be served as `(cached)`. A blank import did not close it. The
  cache key is the hash of the linked test binary, and the linker drops code that nothing reaches, so the binary did not
  change. The body of the nit command lives in `clitest/nitlink.Run`, and `internal/cli/clitest/nit/main.go` only calls
  it. `nitlink.Hold` stores `Run` in a variable, and each e2e package calls it from an `init` function. The test binary
  then links exactly the code the built command runs, so no list of dependencies can drift from `main.go`. An edit to
  that code forces a rerun. The fix was shown by running one push test, editing a string inside `Execute`, and running
  it again. Before the fix
  the second run said `(cached)`. After it the second run executed. No test guards this, since one would have to
  edit source and rerun `go test` from inside a test. The `go list -deps -test` and rerun check pins the fix.
- The split adds no export to production code. The new command and the helpers use only `Deps` and `Execute`, which
  were already exported. `clitest` exports only what the three test packages call.
- Three tests that mix the rig with `cli` internals stayed in `internal/cli`. They are the classifier table, the
  collateral-rejection test, and the fence key unit tests, which call unexported functions. The wide fixture tests stayed
  as well, since the fixture is internal.
- The old environment switch `NITIPAN_TEST_AS_NITIPAN` is gone, because the built command is always nitipan.
  Developers run the opt-in rebase timing test as `NITIPAN_MEASURE_REBASE=1 go test ./internal/cli/e2e/githook -run MeasureTheHook -v`.
- The bug `spec/bugs/20261114-cli-tests-near-go-timeout.md` is closed.

## Decision Log

- 2026-11-15: Drafted from the bug report. No decision is settled beyond keeping `-timeout` at its default.
- 2026-11-15: Audit first, and retire a test only when another test owns its contract. Share rigs where the benefit is
  clear and recorded. Split the package only if those two miss the target. No per-file budget, since its upkeep is
  tedious for this package.
- 2026-11-15: The target is 300 s per test package, half of go's default limit. Milestones written as audit, rig
  sharing, and a split that runs only if the first two miss the target.
- 2026-11-15: The M1 audit retired three tests and moved their distinct assertions into the tests that own the same
  contracts. It kept every other e2e test, because the lookalikes proved different channels, processes, or sides of one
  exchange. No decision text changed. The package went from 564.9 s to 551.0 s, so M2 and M3 stay as written.
- 2026-11-16: M2 shared a rig across the rows of five tables, restoring it from a byte copy for each row. The package
  went from 551.0 s to 454.4 s, above the 300 s target. No decision text changed. M3 stays as written and runs.
- 2026-11-16: M3 moved the shell rig tests into `internal/cli/e2e/githook` and `internal/cli/e2e/push`, with their
  helpers in `internal/cli/clitest`. The three packages took 216.4 s, 119.4 s, and 115.3 s, each under the 300 s target.
  No decision text changed. The rig tests run a test command built into the user's cache directory in place of the test
  binary, so no package copies the dispatch.
- 2026-11-16: A row review found two defects in M3's build. The e2e packages could report `(cached)` after a change to
  production code, since the go test cache cannot see the subprocess build. Each package now links the command's code
  through `clitest/nitlink`, where the command's body lives. Two checkouts also shared one binary path. The path now holds a hash of the
  checkout's root. A hash of the source was the alternative. It would need a source walk and still leave a shared file
  to replace. No decision text changed.

## References

- `spec/bugs/20261114-cli-tests-near-go-timeout.md`
- `spec/reports/20261115-nit-010-cli-test-audit.md`
