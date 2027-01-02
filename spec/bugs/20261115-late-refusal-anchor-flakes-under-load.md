# The late-refusal anchor test fails under load because the claim gives up before the node holds the anchor

**Status:** open

**Estimate:** small; one non-trivial decision. How the test learns that the node holds the anchor before the command
gives up is a judgment call between the first two options under Fix.

## Observed

`TestLateRefusalReleasesTheNewAnchorOnTheNextCall` in `internal/cli/wide_test.go` failed once in a full `make ci` run
under `-race`. It failed at `wide_test.go:540` with "an unknown outcome keeps the anchor". The second machine's claim
exited with `exitcode.Error` as expected, but the node held no lease. The `internal/cli` package took 583 s in that run.

The change under test only reworded the plain-HTTP refusal in `internal/node/client.go`. That change does not touch the
claim path. `go test -race -count=10 -run '^TestLateRefusalReleasesTheNewAnchorOnTheNextCall$' ./internal/cli/` then
passed in 18.7 s on the same tree.

## Cause

The test sets `replyGrace` to 100 ms and `handoffWait` to 300 ms at `wide_test.go:527` and `wide_test.go:528`. It gates
the broker's claim path, then expects the claim to time out with the node already holding the new anchor. Both waits
run on real time. The likely cause: under a loaded `-race` run, the command's 300 ms `handoffWait` runs out before the
node writes its anchor, so the node holds no lease. The testing standard asks for injected clocks, not real timers.

The neighbouring test at `wide_test.go:144` and `wide_test.go:145` uses the same 100 ms and 300 ms pair. It has the same
exposure.

## Repro

Run `make test TEST_PKGS=./internal/cli TEST_ARGS='-run=TestLateRefusalReleasesTheNewAnchor -count=30 -cpu=1,2'`.
On 2026-11-15 this failed 5 times in 60 runs at `wide_test.go:540` with the same message. Each failing run took 1.3 s
to 1.6 s. The failure is intermittent, so a single run or a short `-count` can pass. The timing cause above is still a
reading of the code. No run has shown the order of events directly.

On 2027-01-02, a sweep on a 2-CPU Cloud Build machine ran `internal/cli` as 1, 2, and 4 processes beside the other
packages, 12 times each. This test failed in 3 of the 12 runs with 4 processes, and in none of the others.
`TestRetriedReleaseAfterALostReplyStillReleasesACreatedAnchor` in the same file failed in 2 of those 3 runs. It also sets
`handoffWait` to 300 ms. Its failure messages were not kept, so a shared cause is not confirmed.

## Fix

Order the test on completion signals instead of real-time margins. One design call is open: how the test learns that
the node holds the anchor before the command gives up. The options:

- Inject a clock into the command's handoff wait and the node's reply grace, and advance it only after the node
  signals that it wrote the anchor
- Add a wait point in the wide rig that fires once the node holds the anchor, and keep the real timers longer
- Record that the race cannot be reproduced deterministically, and lengthen the margins. The testing standard rules
  this out as a fix on its own
