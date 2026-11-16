# NIT-010: Bring the internal/cli test package back under its time budget

**Status:** draft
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

## Design Decisions (Open)

### What margin is the target?

The package needs a target wall time. Candidates are 50 percent of the limit, 70 percent, or a number tied to a slower
reference machine. The choice sets how far the work above must go, and whether the split is needed.

## Risks

- **Retiring tests drops coverage another test did not own** — likelihood: medium, impact: medium.
  Mitigation: the audit names each contract's primary owner before retiring any test.
- **Shared rigs leak state between rows** — likelihood: medium, impact: medium.
  Mitigation: run the shared-rig tests in the original order and in shuffled order before landing.
- **The package grows back past the margin** — likelihood: medium, impact: low.
  Mitigation: a per-file budget or a recorded package time catches the drift early.

## Milestones

Milestones are written once the open decisions settle.

## Decision Log

- 2026-11-15: Drafted from the bug report. No decision is settled beyond keeping `-timeout` at its default.
- 2026-11-15: Audit first, and retire a test only when another test owns its contract. Share rigs where the benefit is
  clear and recorded. Split the package only if those two miss the target. No per-file budget, since its upkeep is
  tedious for this package.

## References

- `spec/bugs/20261114-cli-tests-near-go-timeout.md`
