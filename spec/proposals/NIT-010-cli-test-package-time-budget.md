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

## Design Decisions (Open)

### Which lever, or which combination?

Each option below can stand alone. They can also combine.

- Audit the package's e2e tests with `/test-audit`. Retire the ones another test already proves. This cuts cost with no
  structural change. It needs a judgment about which contract each test owns. A wrong retirement drops coverage.
- Split the e2e tests into their own package. The unit tests and each e2e group then get their own budget. This
  moves test helpers and changes the layout. Shared helpers must live in one test utility package.
- Share rigs and fixtures across table rows. The fence-mode hook table already does this. It cuts setup cost per row.
  It couples rows through shared state, so isolation must be checked.
- Adopt a per-file budget for the package, per the testing standard's "Per-File Budgets". This gives a measured target
  and a gate for new tests. It does not cut the current cost by itself.

### What margin is the target?

The package needs a target wall time. Candidates are 50 percent of the limit, 70 percent, or a number tied to a slower
reference machine. The choice sets how far the options above must go.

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

## References

- `spec/bugs/20261114-cli-tests-near-go-timeout.md`
