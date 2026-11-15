# A fail-closed `nitipan push` says git refused, but git never ran

**Status:** open

**Estimate:** small if the siblings stay out, medium if they come in; one open design decision, the sibling scope.
`failClosedPush` is shared. `pushOnce` and `pushWithoutFence` in `push.go` call it before git runs. `leaseCheckPush`
and the pre-push path in `prepush.go` call it from inside the hook, where "git refused" is accurate. The fix gives the
helper the wording to use, so the pusher says nitipan refused and the hook keeps saying git refused. A caller-chosen
subject follows the pattern at `githook.go:168`. No test pins either message today. The regression test is new.

A bug sweep's design critic found this decision open:

- The sibling scope. Other texts reach the pusher before git runs and still say git refused. They share code with the
  hook the same way. They are the `verifyUncovered` text at `push.go:256`, duplicated at `prepush.go:196`, and
  `undecodableText` at `fencepush.go:474`. They are also `refusalTexts` and `higherTokenText` at `fencepush.go:412`
  through `fencepush.go:440`, and the `leaseCheck` text at `fencepush.go:403`. Fixing them here brings in
  `fencepush.go`, and `docs/operations/troubleshooting.md:360` quotes the `higherTokenText` wording. Leaving them out
  needs its own bug. The texts at `prepush.go:257`, `prepush.go:260`, and `prepush.go:298` are hook-only and stay as
  they are.

The critic also noted these for whoever fixes it:

- The regression test needs a held lease or fence refs on the remote. Otherwise `analyze` returns early at
  `fencepush.go:208`, and git pushes. The test should assert that the remote ref did not move, not only the wording.
- "nitipan did not push, because nitipan could not work out which paths it touches" repeats the subject. The exact text
  is still free.
- Not confirmed: `analyze` also fails in `pusherKeys` at `fencepush.go:201` and in `rootsFor` at `fencepush.go:233`.
  `failClosedPush` labels both as path analysis on both paths. A `pusherKeys` failure is not path analysis.

## Observed

`failClosedPush` in `internal/cli/push.go` words both of its errors as "git refused to push, because ...". It runs when
`analyze` cannot work out which paths a push touches. One example is a remote tip that is missing from the clone, so
`RemoteTouched` cannot walk the commits. `pushOnce` returns before `gitPush`, so git is never asked. The refusal is
nitipan's.

The hook's matching message in `internal/cli/githook.go`, "git refused to update a branch or HEAD", is accurate there.
A hook's refusal does make git refuse. The pusher reused the wording where it no longer holds.

## Repro

Hold a lease, then let the remote branch advance from another clone without fetching it. Run `nitipan push origin main`.
The error says git refused to push. No `git push` ran.

Found by the bug sweep's design critic during triage of
[20261114-nonff-branch-refused-as-extra-fence](20261114-nonff-branch-refused-as-extra-fence.md). The code path is
confirmed. The repro was not run by hand.

## Fix

Say that nitipan refused the push, for example "nitipan did not push, because ...". Keep the wrapped cause. A test
that pins the message must change with it.
