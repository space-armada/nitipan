# NIT-010: Bring the internal/cli test package back under its time budget

**Status:** accepted
**Created:** 2026-11-15
**Updated:** 2026-11-15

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

**Status:** NOT STARTED

Find which tests prove a contract that another test already owns.

- A baseline wall time for `go test -race -count=1 ./internal/cli` is recorded in the As built block
- Each e2e test in the package has its contract and that contract's primary owner recorded in the audit report
- Every retired test names the test that owns its contract, and that owner still passes
- No contract loses its only proving test
- The wall time after the retirements is recorded in the As built block

### M2: Share rigs where the benefit is clear

**Status:** NOT STARTED

Cut repeated setup in the tests that remain after the audit.

- Each change that shares a rig records the seconds it saves and why its rows stay isolated
- The shared-rig tests pass with `-shuffle=on` as well as in their written order
- The wall time after the sharing is recorded in the As built block

### M3: Split the package if it still misses 300 s

**Status:** NOT STARTED

Move e2e groups into their own packages, so each gets its own timeout. This runs only if M2 ends above 300 s. If M2
ends at or under 300 s, this milestone is dropped, with the user's approval and a Decision Log entry.

- Every resulting test package runs in 300 s or less under `go test -race -count=1`, and each time is recorded in the
  As built block
- Shared test helpers live in one test utility package, with no copies across packages
- `make ci` passes

## Decision Log

- 2026-11-15: Drafted from the bug report. No decision is settled beyond keeping `-timeout` at its default.
- 2026-11-15: Audit first, and retire a test only when another test owns its contract. Share rigs where the benefit is
  clear and recorded. Split the package only if those two miss the target. No per-file budget, since its upkeep is
  tedious for this package.
- 2026-11-15: The target is 300 s per test package, half of go's default limit. Milestones written as audit, rig
  sharing, and a split that runs only if the first two miss the target.

## References

- `spec/bugs/20261114-cli-tests-near-go-timeout.md`
