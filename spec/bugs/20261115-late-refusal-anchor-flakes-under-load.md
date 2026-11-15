# The late-refusal anchor test fails under load because the claim gives up before the node holds the anchor

**Status:** open

**Validation:** not confirmed; the failure showed once in a full `make ci` run, and the test passed 10 times in a row
when run alone. The cause below is a reading of the test, not a reproduction.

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

Run `make ci` on a loaded machine. Not reliable. The test alone does not reproduce it.

## Fix

Order the test on completion signals instead of real-time margins. One design call is open: how the test learns that
the node holds the anchor before the command gives up. The options:

- Inject a clock into the command's handoff wait and the node's reply grace, and advance it only after the node
  signals that it wrote the anchor
- Add a wait point in the wide rig that fires once the node holds the anchor, and keep the real timers longer
- Record that the race cannot be reproduced deterministically, and lengthen the margins. The testing standard rules
  this out as a fix on its own
