# A behind branch makes the hook refuse the fence ref as one the leases do not call for

**Status:** fixed 2026-11-15

**Fixed:** 2026-11-15

**Estimate:** medium; settled with the lease-based hint and exit status 3.

Fix: `nitipan push` now checks each unforced branch against the remote tip before it runs git, when the plan has fence
writes. A behind branch ends the push with "nitipan did not push ... is behind <remote> ... Fetch and rebase" and exit
status 3. The hook's extra-fence refusal adds a hint that a branch may have been rejected as behind, only when the
agent's own leases call for every extra fence ref. A fence ref no lease calls for gets no hint. Files changed:
`internal/cli/push.go`, `internal/cli/prepush.go`, `internal/cli/push_classify_test.go`,
`internal/cli/push_e2e_test.go`, and `docs/reference/pushing.md`.

## Observed

An agent that holds a lease runs `nitipan push origin main` while `origin/main` has moved ahead, so the push is not a
fast-forward. The push fails with:

```
nitipan: git refused to push to origin. The push carries fence refs that the leases you hold do not call for:
refs/nitipan/fence/<root>/src. Only nitipan push writes fence refs, and only for your own keys
```

The fence ref is the one the lease calls for. The real cause is that the branch is behind, and the message does not say
so.

## Cause

Git rejects a non-fast-forward branch locally and leaves it out of the pre-push hook's input. The hook sees only the
fence ref. `runPrePush` in `internal/cli/prepush.go` finds no branch update, so the plan has no write for that fence.
`requireFences`, around line 242, then counts the fence ref as extra and refuses it. The remote is never asked.

The pusher's own plan, built from `ls-remote`, does call for the fence. The two plans disagree because the hook cannot
see the branch.

## Repro

The test case "a branch that is not a fast-forward" in `TestAFencedPushFailsAsTheRulesSayForEachKindOfRemote`, in
`internal/cli/push_classify_test.go`, pins today's behavior. The agent holds a lease on `src`, commits, and the remote
branch advances by a commit under `src` from another clone, which the agent then fetches. `nit push origin main` fails
with the message above and the output "git did not push".

To reproduce by hand, push a behind branch with a held lease and read the hook's message.

## Fix

This needs a design call. The options:

- The hook skips the extra-fence check when no branch ref survives in its input. A push of fence refs alone from an
  agent would then pass the hook, which weakens the guard against an agent pushing an arbitrary fence ref with a huge
  token. The hook would need another way to tell that case from a rejected branch.
- The pusher detects a non-fast-forward before it pushes, by comparing the remote tip with the branch, and fails with
  "the branch is behind, fetch and rebase" without running git. The hook still refuses a hand-run push of the same shape
  with the misleading message.
- Both: the pusher gives the clear message for its own pushes, and the hook words its refusal to name a rejected branch
  as a possible cause when the fence refs it sees would be called for by the agent's leases.

The third option fixes the message in both paths without relaxing the guard. The first weakens a guard, and the second
leaves the hook message wrong for hand-run pushes. NIT-009 M1 does not touch this: a behind branch already ends the
push with no fallback.
