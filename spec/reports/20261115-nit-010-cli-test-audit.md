# Audit of the internal/cli e2e tests

Date: 2026-11-15. This audit is milestone M1 of `spec/proposals/NIT-010-cli-test-package-time-budget.md`. It follows
the bug `spec/bugs/20261114-cli-tests-near-go-timeout.md`. All times come from one macOS development machine (Darwin
25.6.0, Go 1.27.1 from Homebrew), on branch `develop`, with the working tree at the commit whose subject is "spec: accept
the cli test time budget proposal and queue it" plus the edits this audit made.

## Summary

The package ran 564.9 s under `-race` before the audit and 551.0 s after it. An earlier run, before the final review
edits, took 545.8 s. The audit retired three tests and kept
every other e2e test. Most tests that look alike prove different contracts: different git channels, different
processes, or different sides of one exchange. The remaining time is mostly rig setup, so the savings must come from
sharing rigs (M2) or from a split (M3), not from retirements.

## How the numbers were taken

Prerequisites: the repository checkout, `go`, `git`, and `python3`. Each run used the whole `internal/cli` package alone,
with nothing else heavy running.

Baseline, run from the repository root:

```
go test -race -count=1 -json ./internal/cli
```

The package line of the JSON stream reports `Elapsed` of 564.931 s, with 463 top-level tests and 405 subtests, all
passing. Per-test durations are the `Elapsed` of each `pass` event. The sum of the top-level test durations was 563.8 s,
so the tests run one after another and the package time is their sum.

Extraction of the package time and the per-test durations from the saved stream:

```
python3 -I - <<'EOF'
import json, sys
for line in open(sys.argv[1]):
    if line.startswith("{"):
        d = json.loads(line)
        if d.get("Action") == "pass" and "Elapsed" in d:
            print(d.get("Test", "PACKAGE"), d["Elapsed"])
EOF
```

After the retirements, the same command gave `Elapsed` 545.837 s, with 461 top-level tests and 405 subtests, all passing.
After the review edits, which added a stopped-node step of about 0.5 s per row to one test, it gave 551.03 s with the same
counts. The two runs of the same code apart from that step differ by 5.2 s, so single runs carry about 5 s of noise. Two untouched rows that were
compared, "an unset fence mode" and "a fence mode of true", moved by 0.01 s and 0.12 s.

Reconciliation of the 19.1 s drop of the first post-retirement run. The three retirements account for 20.2 s: 6.9 s for the update-hook row, 8.1 s for
the atomic-push test, and 5.2 s for the mirror merge (14.1 s + 26.9 s before, 35.8 s after). The other 1.1 s is the difference in the remaining tests.

## Method

For each e2e test the audit read the test, the production code it drives, and the tests that touch the same code. A
contract is the caller-visible behavior the test would catch a regression in. The primary owner of a contract is the test
at the strongest boundary that proves it. A test is retired only when another test owns every assertion it makes, or the
distinct assertions move into that owner first. Time saved is never the reason.

Boundaries, weakest to strongest:

- A table row of `classifyPushFailure` over canned porcelain text. No git runs.
- The wide fixture (`newWideFixture`, `newTwoMachines`, `newPushWorld`). It has a live broker and node over httptest.
  Git hooks are not installed, and a stub hook stands in where a test needs one.
- The shell rig (`newRig`, `newPairedRig`). It has the real git hooks installed, real git, and the test binary acting
  as `nit` in child processes. It has no broker, so a broker lease is planted as a sidecar.

## Retired tests

Each entry names its owner and the assertions that moved.

1. `TestAHostWithoutAtomicPushGetsALabeledLeaseCheckNotFencing` (`push_e2e_test.go`, 8.08 s). Owner of each assertion:
   - A non-atomic host falls back to a lease check, lands no fence, and the reason leads the error: the fence-mode
     tests `TestAnUnsetFenceModeFallsBackForOnePushAndTriesTheFenceOnTheNext` (row "a host without atomic push") and
     `TestAFenceModeOfFalseInTheGlobalConfigSkipsTheFenceAndNamesTheKeyOnlyWhenItMatters`. The second one gained the
     assertion that the cause comes before "could not verify". Both reach `leaseCheck`, which builds the error with the
     cause first for every cause.
   - Exit `CouldNotVerify` with "not a lost lease" when the node cannot answer: the same false-mode test, and
     `TestThePushOfAnAgentWithNoLeaseNeedsTheBrokerOnlyWhereAFenceSitsAbove`.
   - A plain `git push` under `fence=false` is refused by the real hook with the lease-check message: row "false runs
     the lease check and names the key" of `TestThePrePushHookReadsTheFenceModeAndAcceptsOnlyTheSanctionedFallback`.
   - The user's own plain push passes: the subtest "the user's own push is never held to an invalid value or the
     notice" of the same test.
   The fallback lease check runs before `git push` (`pushWithoutFence` in `internal/cli/push.go`), so in this rig the
   real hook never saw the fallback. The retired test did not exercise a hook path the owners lack.

   The retired test asserted that the host's refusal leads a `CouldNotVerify` error. The false-mode assertion above
   covers only the `fence=false` cause. The refusal causes are now pinned by a stopped-node step added to
   `TestAnUnsetFenceModeFallsBackForOnePushAndTriesTheFenceOnTheNext`. After the second push, the step makes the host
   refuse again, stops the node, and pushes. It expects `CouldNotVerify`, "lease check and not fencing", "not a lost
   lease", and the row's refusal text before "could not verify". It runs for both rows: the non-atomic host and the host
   that refuses the fence ref. It adds about 0.5 s per row, and builds no rig.

   The retired test used a whole-repo lease (`claim("")`). The owners use path scopes (`src`, `svc`). Nothing on the
   fallback path treats the whole-repo key differently. The pusher builds its keys from the sidecars with the entry's
   path unchanged (`pusherKeys`, `internal/cli/fencepush.go:184`). `leaseCheck` matches a touched path to a key with
   `fenceplan.Covering` (`internal/cli/fencepush.go:350-358`, `internal/fenceplan/plan.go:241-251`). Covering calls
   `within` (`internal/fenceplan/plan.go:415-421`), whose comment says the empty key is the repo root and covers every
   path. The hook reaches the same code through `leaseCheckPush` (`internal/cli/prepush.go:373-386`). The only
   whole-repo case is a key with an empty path inside that shared containment rule. No test now drives a whole-repo
   lease through the lease check. `internal/fenceplan/plan_test.go` builds fence plans from whole-repo keys at lines 122
   and 287, which covers the same `within` rule through the planner.
2. Row "an update hook that refuses the fence namespace" of `TestAFencedPushFailsAsTheRulesSayForEachKindOfRemote`
   (`push_classify_test.go`, 6.9 s). Owner: row "a host that refuses the fence ref only" of `hostRefusalTests`, run by
   `TestAnUnsetFenceModeFallsBackForOnePushAndTriesTheFenceOnTheNext` and `TestAFenceModeOfTrueMakesAHostRefusalAnError`
   (`fence_mode_test.go`). Both use a real bare remote and the same `update` hook. The owner already checked the
   refusal reason, the lease-check fallback, no fence landed, and nothing recorded in the config. The retired row also
   checked git's own output, so `hostRefusalTest` gained `WantOutput` with the same three strings:
   `[remote rejected] (hook declined)`, `[remote rejected] (atomic push failure)`, and `no fence here`. The retired row's
   "not a lost lease" check came from the missing node of the rig, and the false-mode test owns that. The remaining
   rows of the retired row's table still cover a pre-receive refusal, an update hook refusing every ref, and the
   transaction failures.
3. `TestTheUserPushesThroughTheHookWithNoFenceAndMirrorIsRefusedWithTheFetchHint` (`push_e2e_test.go`, 14.1 s). Owner:
   `TestAMirrorPushInAnySpellingIsRefusedUntilTheFenceRefsAreHere`, renamed from
   `TestAbbreviatedAndAliasedMirrorPushesAreRefusedUntilTheFenceRefsAreHere`. The owner's table gained a row for the
   literal `git push --mirror origin`, the only spelling the retired test used. Every row now also checks the phrase "fence
   refs differ from the remote's" and the hand-fetch hint `git fetch origin '+refs/nitipan/fence/*:refs/nitipan/fence/*'`.
   The retired test's manual fetch before the second push added nothing, because the hook has fetched the refs by the
   time it refuses. Its push of an unrelated user branch is the user's own push through the hook, which the fence-mode
   hook test owns.

## Candidates examined and kept

| Lead | Finding |
|------|---------|
| Host without atomic push: `push_wide_test.go` `TestAHostWithoutAtomicPushGetsALeaseCheckThatRenewsThenRefusesALostLease` | Kept. Its first half repeats a fence-mode row. Its second half is unique: after the fallback, a lease the broker lost is refused by the lease check. |
| Host without atomic push: `TestTheCurrentHookAcceptsTheSanctionedFallbackAndRunsItsOwnLeaseCheck` | Kept. It is the only test that runs the real hook with the fallback variable against a live broker and sees the push land. The hook-mode rows end at the missing broker. |
| Host refusal rows run by two tests (`hostRefusalTests`) | Kept. One test checks the unset mode (fallback, then the next push fences again). The other checks `true` (an error naming the key, nothing lands). The two modes are different contracts over the same fixture rows. |
| Plain push lacking fence refs: `TestThePrePushHookRefusesAPlainPushThatLacksTheFenceAndNitipanPushCarriesIt` vs the first hook-mode row | Kept. The refusal half overlaps, apart from the "nitipan push origin" hint. The test's own contract is that `nit push` writes the right fence: token, path, author, and an unmoved remote branch. |
| Legacy atomic key and invalid values: `TestTheOldAtomicKeyActsAsFalseWhenFenceIsUnsetAndIsNeverRewritten`, `TestAnInvalidFenceOrOldValueFailsThePusherByNamingTheKeyAndFile` vs hook-mode rows | Kept. The pusher and the hook are different processes that each read the setting. The legacy test runs the real hook beside the pusher and checks the notice prints once across both. |
| Agent with no lease: `TestAnAgentWithNoLeaseIsNotAskedForAFenceWhereNoFenceExists` vs `TestThePushOfAnAgentWithNoLeaseNeedsTheBrokerOnlyWhereAFenceSitsAbove` | Kept. The first drives a plain `git push` through the real hook. The second drives `nit push` with no hooks installed. Different boundaries. |
| Branch deletion: row "a branch deletion" vs `TestARealDeleteOfALooseAndPackedBranchIsRefused` | Kept. The row deletes a loose ref. The test deletes after `git pack-refs --all`, a different transaction shape in git. The unit tests in `internal/gitfence/touched_test.go` own the touched-path computation, not the hook wiring. |
| Commit refusal on a fresh paired rig: channel row "a commit", `TestARefusalNamesHowTheLeaseEndedAndNoCommand`, `TestARefusedCommitPrintsAPinThatWorks` | Kept. They assert three different outputs: the holder text, the wording after a broken lease, and a salvage pin that works. They could share a paired rig. That is M2. |
| Stray fence ref: `TestAnAgentCannotPushAFenceRefItsLeasesDoNotCallFor` vs `TestAHookRefusalOfALoneFenceRefNamesABehindBranchOnlyWhenTheLeasesCallForIt` | Kept. The second test's "stray" half is weaker than the first, but its "called" half is unique. They could be one test on one rig. That is M2. |
| Update-hook rows against the classifier table | Kept. `TestAFailedFencedPushIsClassifiedByTheFirstRuleThatMatches` has canned porcelain. The rig rows prove the strings are the ones git and receive-pack print. |

## Contracts and owners: shell rig tests

Durations are from the baseline run of 2026-11-15, in seconds, for the whole test with its subtests.

### githook_e2e_test.go

| Test | Contract | Primary owner | s | Verdict |
|------|----------|---------------|---|---------|
| `TestTheHookRefusesEveryChannelToTouchAnotherHoldersKeys` | The reference-transaction hook refuses each way a holder can move or delete a ref over another holder's keys, names the keys, and leaves the refs unmoved. One row per channel: a commit (3.8), `reset --hard` (4.8), `update-ref` in a sibling worktree (12.4), `branch -f` (8.0), `update-ref` in the same worktree (8.0), `reset --soft` (8.0), a detached HEAD commit (4.8), a branch deletion (7.9), a commit in a linked worktree (8.0). | Itself. No other test drives the installed hook per channel. | 65.7 | Keep. Every row is a different git channel. Each row builds its own paired rig, which is an M2 lead. |
| `TestAFinishedRebaseIsRefusedAtItsFinalBranchUpdate` | A rebase whose replayed commits pass is still refused at its final branch update, after the lease is broken, and is left in progress. | Itself. | 13.7 | Keep. |
| `TestAPinnedSalvageCommitLandedOnABranchIsStillChecked` | A commit pinned under the salvage namespace is still checked when a branch is made to point at it. | Itself. | 3.7 | Keep. |
| `TestTheHookPassesWhatDoesNotCollide` | The hook lets through what touches nothing of another holder's. Eight rows: own keys (4.6), uncovered paths (4.7), branches and tags (5.7), a checkout between branches (7.9), `gc` and `pack-refs` (11.1), a pull (6.0), a rebase onto upstream (10.5), a checkout of `origin/main` (7.2). | Itself. | 57.8 | Keep. Each row is a different operation that must pass. Each builds its own paired rig. |
| `TestTheUsersOwnTerminalIsNeverRefused` | The user's terminal can commit over, and reset away, a commit on a held key. | Itself. The commit half also runs as setup in other tests. The user's `reset --hard` runs nowhere else. | 5.7 | Keep. |
| `TestARefusalNamesHowTheLeaseEndedAndNoCommand` | After a forced break, a refusal says how the lease ended and offers no command. Two subtests: with a fence mark, and with only the tombstone. | Itself. | 4.8 | Keep. |
| `TestARefusedCommitPrintsAPinThatWorks` | The refusal prints a salvage pin command. Running it pins the refused commit. | Itself. | 3.7 | Keep. |
| `TestARealDeleteOfALooseAndPackedBranchIsRefused` | A real `git branch -D` of a packed branch is refused. | Itself. The loose case is the channel row "a branch deletion". | 11.2 | Keep. |
| `TestTheHookCreatesNothingInTheStateDirectory` | The hook run by an agent with no lease creates no state directory. | Itself. | 2.4 | Keep. |

### push_e2e_test.go

| Test | Contract | Primary owner | s | Verdict |
|------|----------|---------------|---|---------|
| `TestThePrePushHookRefusesAPlainPushThatLacksTheFenceAndNitipanPushCarriesIt` | `nit push` writes the fence ref with the right token, path, and author, and moves the branch. A plain push of a fenced path is refused. | Itself for the fence content. The refusal is also owned by the first hook-mode row. | 8.5 | Keep. |
| `TestTheUserPushesThroughTheHookWithNoFenceAndMirrorIsRefusedWithTheFetchHint` | A mirror push from a clone lacking the fence refs is refused with the fetch hint. | `TestAMirrorPushInAnySpellingIsRefusedUntilTheFenceRefsAreHere` | 14.1 | Retired. See above. |
| `TestOnlyTheUsersOwnTerminalCanDeleteAFenceRef` | An agent cannot delete a fence ref by `nit fence delete` or `git push`. The user cannot by raw `git push`. The user can by `nit fence delete`. | Itself. | 9.9 | Keep. |
| `TestAMergedHistoryRepoNameMapsToTheFirstParentRoot` | A repo name of a merged history maps to the first-parent root. | Itself. In-process, 0.0 s. | 0.0 | Keep. |
| `TestFenceDeleteReadsTheKeyTheUserTypes` | The forms of the key `fence delete` accepts. A table, in-process. | Itself. | 0.0 | Keep. |
| `TestALostCompareAndSwapIsRetried` | A writer that moves the fence between the check and the push causes one retry, and the push lands. | Itself. | 13.6 | Keep. |
| `TestAHostWithoutAtomicPushGetsALabeledLeaseCheckNotFencing` | A non-atomic host gets a labeled lease check. | Fence-mode tests. See above. | 8.1 | Retired. |
| `TestAnAgentWithNoLeaseIsNotAskedForAFenceWhereNoFenceExists` | A plain push by an agent with no lease creates no fence, through the real hook. | Itself. | 4.9 | Keep. |
| `TestOneRemoteHoldsFencesOfThreeVersions` | The pusher reads a newer minor, refreshes it without dropping unknown fields, writes its own version, and refuses a newer major with the upgrade message. | Itself. | 10.0 | Keep. |
| `TestAFenceRefNameThatDoesNotDecodeRefusesEveryPushToThatRemote` | A fence ref name the pusher cannot decode refuses every push to that remote with the upgrade message. | Itself. | 5.1 | Keep. |
| `TestACheckoutWithOnlyTheFirstHookIsToldToInstallAgain` | A claim in a checkout that lacks the pre-push hook says to install again. | Itself. | 1.4 | Keep. |
| `TestAMirrorPushInAnySpellingIsRefusedUntilTheFenceRefsAreHere` | Any spelling of a mirror push is refused until the fence refs are here, with the fetch hint. The hook's own fetch lets the next push through. Four rows, about 9 s each. | Itself. | 26.9 before, 35.8 after | Keep. Absorbed the retired test above. |
| `TestAnAgentCannotPushAFenceRefItsLeasesDoNotCallFor` | An agent cannot push a fence ref its leases do not call for. The user can. | Itself. | 4.9 | Keep. M2 lead with the next row. |
| `TestAHookRefusalOfALoneFenceRefNamesABehindBranchOnlyWhenTheLeasesCallForIt` | A lone fence ref refusal hints at a rejected branch only when the leases call for it. | Itself. | 3.7 | Keep. |

### push_classify_test.go

| Test | Contract | Primary owner | s | Verdict |
|------|----------|---------------|---|---------|
| `TestAFailedFencedPushIsClassifiedByTheFirstRuleThatMatches` | The order and evidence of the four classification rules, over canned porcelain. Sixteen rows, in-process. | Itself. | 0.0 | Keep. |
| `TestAFencedPushFailsAsTheRulesSayForEachKindOfRemote` | Real git and receive-pack print the strings the classifier reads. Five rows now: a pre-receive hook declining every ref, an update hook refusing every ref, a branch that is not a fast-forward, a lock on the fence ref, and a directory and file conflict at commit. | Itself. | 39.5 before, 32.3 after | Keep. Each row is a different failure of the remote. One row retired above. |
| `TestAFencedPushToARemoteThatVanishesFailsWithoutFallingBack` | A remote that vanishes mid-push fails with "could not be asked", with no fallback. | Itself. | 6.6 | Keep. |
| `TestAPushToAnUnreachableRemoteFailsBeforeGitPushRuns` | An unreachable remote fails at the pusher's own `ls-remote` and never reaches the classifier. | Itself. The classifier row for "no ref lines" owns the classifier side. | 5.1 | Keep. |
| `TestAHigherTokenOnTheRemoteIsRefusedBeforeGitRuns` | A higher token on the remote is refused before git runs. Two rows: the key unset (5.4) and `true` (5.3). | Itself. | 10.7 | Keep. The two rows reach the same pusher check. They differ in the mode state the test's comment names. |
| `TestGitsOwnClientWordsACollateralRejectionAsLocalNotRemote` | Git's own client words a collateral rejection as `[rejected]`, and the classifier does not read it as a host refusal. | Itself. | 2.8 | Keep. |

### fence_mode_test.go

| Test | Contract | Primary owner | s | Verdict |
|------|----------|---------------|---|---------|
| `TestAnUnsetFenceModeFallsBackForOnePushAndTriesTheFenceOnTheNext` | With the key unset, a host refusal gets one lease-check push and a warning, records nothing, and the next push fences again. Two rows. | Itself. | 5.7 | Keep. |
| `TestAFenceModeOfTrueMakesAHostRefusalAnError` | With `true`, the same refusals fail the push with an error naming the key, and nothing lands. Two rows, one world. | Itself. | 2.4 | Keep. |
| `TestAFenceModeOfFalseInTheGlobalConfigSkipsTheFenceAndNamesTheKeyOnlyWhenItMatters` | A `false` in the global config skips the fence silently. A lease check that cannot run names the key and leads with it. | Itself. | 2.1 | Keep. |
| `TestTheOldAtomicKeyActsAsFalseWhenFenceIsUnsetAndIsNeverRewritten` | The old key acts as `false` when the fence key is unset. The notice prints once across the pusher and the real hook. The config is never rewritten. Four rows, about 3 s each. | Itself. | 12.2 | Keep. |
| `TestAnInvalidFenceOrOldValueFailsThePusherByNamingTheKeyAndFile` | An invalid value fails the pusher naming the key and the file. Three rows. | Itself. The hook reads the setting too, and its rows are in the hook-mode test. | 4.7 | Keep. |
| `TestOnlyTheFallbackPushCarriesTheFallbackVariableEvenWhenTheCallerExportsIt` | The pusher sets the fallback variable only on the fallback git call. | Itself. | 3.3 | Keep. |
| `TestAPusherMeetingAnOldHookFailsClosedAndNamesTheReinstall` | An old hook fails the pusher closed and names the reinstall. Two rows. | Itself. | 5.5 | Keep. |
| `TestTheCurrentHookAcceptsTheSanctionedFallbackAndRunsItsOwnLeaseCheck` | The current hook accepts the sanctioned fallback and the push lands. | Itself. | 4.6 | Keep. |
| `TestThePrePushHookReadsTheFenceModeAndAcceptsOnlyTheSanctionedFallback` | The hook reads the mode and accepts only the sanctioned fallback. Eleven rows and one user subtest on one shared rig. | Itself. | 9.3 | Keep. |
| `TestTheModeReaderHonorsARemoteNamedWithASlash` | The mode reader honors a remote named with a slash. Two rows, in-process. | Itself. | 0.1 | Keep. |

### push_wide_test.go

| Test | Contract | Primary owner | s | Verdict |
|------|----------|---------------|---|---------|
| `TestAHolderThatWasPartitionedAndLostItsLeaseHasItsStalePushRefused` | A holder that lost its lease while partitioned has its stale push refused by the fence token. | Itself. | 3.9 | Keep. |
| `TestAHostWithoutAtomicPushGetsALeaseCheckThatRenewsThenRefusesALostLease` | The lease check on a non-atomic host renews, then refuses a lease the broker lost. | Itself for the lost-lease half. | 4.2 | Keep. |
| `TestThePushOfAnAgentWithNoLeaseNeedsTheBrokerOnlyWhereAFenceSitsAbove` | A push needs the broker only where a fence sits above. A live lease is refused. A silent broker gives `CouldNotVerify`. | Itself. | 3.4 | Keep. |

## Contracts and owners: broker and node tests

These tests use the wide fixture or the mail world, both built on a live broker and node over httptest. Tests marked
"in-process" use the plain `newWorld` and no broker. The audit read each test's assertions and the helper it builds on.
It found no duplicate. Every test below is the only one to assert its contract. Where two tests share a setup or an
assertion, the table says so, and the pair is a rig-sharing lead for M2 and not a retirement. Durations are from the
baseline run of 2026-11-15, in seconds.

### wide_test.go

| Test | Contract | Primary owner | s | Verdict |
|------|----------|---------------|---|---------|
| `TestUserClaimsFromCheckoutsOnTwoMachinesConflict` | A user-reach claim prints its lease, repo name, and anchor. A nested user claim from the other machine is refused naming the lease and releases the anchor it took. A disjoint scope succeeds. | Itself. | 1.55 | Keep. |
| `TestSharedAndUserLeasesConflictAcrossMachines` | A shared-reach claim over a scope a user lease holds is refused. | Itself. The reach pair differs from the test above. | 1.07 | Keep. |
| `TestWiderClaimsOfAnUnusableRepoAreRefusedWithAdvice` | An unborn HEAD, a non-checkout, and a shallow clone are each refused with advice and take nothing. Three rows. | Itself. The machine-claim test in `who_test.go` covers the shallow clone from the other side: that claim succeeds. | 0.53 | Keep. |
| `TestClaimTimeoutDeliversTheOutcomeAsANoticeAndARetryNeverGrantsTwice` | A claim whose reply times out says the outcome is unknown. The late grant arrives as a notice. A retry does not grant twice. | Itself. | 1.69 | Keep. |
| `TestReleasingAUserLeaseReleasesOnlyAnAnchorItCreatedAndLeftUnchanged` | Releasing a user lease ends the broker lease. The anchor goes only if the claim created it and nothing changed it. Three rows. | Itself. | 3.45 | Keep. |
| `TestAnchorWidenedMergedOrSharedStaysAndTheSecondLeaseSurvives` | An anchor widened by replace, covered by a second user lease, or covered by a later report stays after release. Three subtests. | Itself. It is the keep-side of the test above. | 3.45 | Keep. |
| `TestBreakForceOfAnotherMachinesLeaseNamesTheBreakerInTheHoldersNotice` | A break without `--force` is refused. With `--force` it ends the lease and the holder's notice names the breaker. | Itself. | 1.46 | Keep. |
| `TestListShowsBrokerLeasesWithReachAndState` | `list` shows broker leases with reach and state in text and JSON. With the node down it shows state `unknown`. | Itself. The offline `unknown` assertion is repeated in the token list test, which adds the token. | 1.25 | Keep. |
| `TestCommandsSayLeasesAreAtRiskWhileTheNodeIsDisconnectedAndLapsedAfter` | `list` says a lease is at risk while the node is disconnected, and says it lapsed after the deadline. | Itself. The cause of its 10.9 s was not examined. | 10.85 | Keep. |
| `TestRenewPrintsTheNewExpiry` | `renew` prints the lease and its expiry. A machine with none says so. An unknown ID exits `NoSuchLease`. | Itself. The token renew test asserts the same "renewed" line and adds the token. | 1.24 | Keep. |
| `TestTypedNameReleasesTheCallersLease` | Releasing by the typed repo name ends the caller's lease only. The other machine gets `NoSuchLease`. | Itself. | 1.26 | Keep. |
| `TestSkewErrorsAreNamed` | Five skew errors are named: node not running (in-process, 0.18), node too old for a claim (0.38), node too old for `who` (0.40), broker too old for `who` (0.68), broker too old for a claim (0.73). Each leaves no anchor. | Itself for the claim and `who` kinds. The mail and acting-for kinds have their own tests, since each command checks its own request kind. | 2.37 | Keep. |
| `TestUsageErrorsOfWiderReach` | A bad reach, a resource with a user reach, and `--wait` with a user reach are usage errors. | Itself. | 0.39 | Keep. |
| `TestRepeatClaimReturnsTheSameLeaseAndNoLossNotice` | A repeated claim returns the same lease, leaves one sidecar, and writes no loss notice. | Itself. The claim-timeout test retries after an unknown outcome, which is a different path. | 1.45 | Keep. |
| `TestLateRefusalReleasesTheNewAnchorOnTheNextCall` | A refusal that arrives late is delivered as a notice and releases the new anchor on the next call. | Itself. | 1.78 | Keep. |
| `TestRetriedReleaseAfterALostReplyStillReleasesACreatedAnchor` | A release whose reply was lost, retried, still releases an anchor the claim created. | Itself. | 1.15 | Keep. |

### who_test.go

| Test | Contract | Primary owner | s | Verdict |
|------|----------|---------------|---|---------|
| `TestWhoHoldsAcrossMachinesForARepoNameAndACheckoutPath` | `who holds` finds user, anchor, and mirrored leases by repo name and by checkout path, in JSON and text. Nothing holds an unrelated path. | Itself. | 1.68 | Keep. |
| `TestWhoHoldsAPathOutsideAnyCheckoutSearchesOnlyThisMachine` | A path outside any checkout searches only this machine, says so, and does not match another machine's mirror. | Itself. | 0.96 | Keep. |
| `TestWhoHoldsAResourceNameAcrossMachines` | `who holds` finds a resource lease by name across machines. | Itself. | 0.72 | Keep. |
| `TestWhoHoldsAQualifiedNameAndRefusesAnUnseenLabel` | `who holds` takes a qualified `name@node` address and refuses a label the broker never saw. | Itself. | 1.46 | Keep. |
| `TestWhoIsFindsTheNameOnEveryMachineAndFlagsADuplicate` | `who is` finds a name on every machine, flags two holders as a duplicate, and a handle names one holder. | Itself. | 1.48 | Keep. |
| `TestWhoHoldsReadsAV1RecordAndAnUnreadableSidecarAndAQuietNode` | The node derives entries of a V1 record. An unreadable sidecar reads as `unknown`. A quiet node's mirror reads `stale`. | Itself. | 1.22 | Keep. |
| `TestClaimWarnsAboutAMirroredMachineLeaseAndNoticesReachTheNewBinaryHolder` | A user claim over a mirrored machine lease warns once per overlap. The machine lease's holder gets a notice. A V1 holder gets none. | Itself. The claim-time direction. | 1.80 | Keep. |
| `TestOverlapAppearingAfterTheClaimNoticesBothSides` | A machine claim made after a user claim notices both sides. | Itself. The overlap-after direction. It differs from the test above in who claims second. | 1.46 | Keep. |
| `TestMachineClaimRecordsItsRepoEntriesOnlyWhereANodeIsConfigured` | A machine claim records repo entries only with a node configured. A failed derivation never fails the claim. Four in-process subtests. | Itself. | 1.00 | Keep. |
| `TestWhoAmIReachesTheBroker` | `who am-i` gets an answer through the node and prints the exact text for a bound and an unbound node. | Itself. | 0.74 | Keep. |
| `TestWhoAmIPrintsJSONWhenAsked` | `who am-i --json` prints a schema 1.0 object that keeps the `user_label` key. | Itself. It runs the same two rows on the same fixture as the test above. The text and the JSON are different outputs. | 0.78 | Keep. |

### token_test.go

| Test | Contract | Primary owner | s | Verdict |
|------|----------|---------------|---|---------|
| `TestGrantPrintsTheTokenAndKeepsItInTheSidecar` | A grant prints the fence token and keeps it in the sidecar. The printed token is the broker's stored counter. | Itself. | 0.73 | Keep. |
| `TestRenewPrintsTheToken` | `renew` prints the token of the lease. | Itself for the token. The "renewed" line is also in the expiry test. | 0.94 | Keep. |
| `TestSaveTokenFillsAMissingTokenAndNeverCreatesASidecar` | `saveToken` repairs a missing token in a sidecar and never creates a sidecar. | Itself. | 0.77 | Keep. |
| `TestListShowsTheTokenInTextAndJSONAndFromTheSidecarWhenTheNodeIsDown` | `list` shows the token in text and JSON, and from the sidecar when the node is down. | Itself for the token. The offline `unknown` line is also in the list test of `wide_test.go`. | 1.24 | Keep. |
| `TestFenceReportTravelsThroughTheNodeToTheBroker` | A fence report reaches the broker through the node. A known token reads `known`, one past the counter reads `raised` and moves the counter, one past the bound reads `unusable`. Three rows of about 1 s. | Itself. | 2.90 | Keep. |
| `TestFenceReportToABrokerWithoutTheCallSaysTheBrokerIsTooOld` | A fence report to a broker without the call says broker too old. | Itself. | 0.45 | Keep. |

### mail_test.go

| Test | Contract | Primary owner | s | Verdict |
|------|----------|---------------|---|---------|
| `TestASessionSendsMailAcrossMachinesAndTheRecipientReadsItFramedOutsideTheBody` | Mail sent across machines is read once, framed with the verified sender outside the body. The sender sees the read stage and hears of it on a later call. | Itself. | 0.92 | Keep. |
| `TestAResumedSessionReadsMailSentBeforeTheResumeAndAnAddressOutlivesItsProcess` | A resumed session reads mail sent while no process held its address. | Itself. | 0.80 | Keep. |
| `TestMailToAPreClearAddressReachesTheLiveProcessAndSaysSo` | Mail to a pre-`/clear` address reaches the live process and says it is from before the clear. | Itself. | 0.50 | Keep. |
| `TestTwoLiveSessionsWithOneSessionIDBounceTheMailToItsSender` | Mail to an address two live sessions share is bounced to its sender and stored nowhere. | Itself. | 0.55 | Keep. |
| `TestAClaudeHolderWithNoSessionIDIsNotMailable` | A holder with no session ID is refused as not mailable by `mail status` and `mail send`. | Itself. | 0.10 | Keep. |
| `TestMailRefusesABodyOverTheCapBeforeTheBrokerSeesIt` | A body over the cap is a usage error before any broker call. | Itself. | 0.10 | Keep. |
| `TestANodeOnPlainHTTPGetsNoMailAndTheErrorSaysWhy` | A node on plain HTTP gets no mail and the error says to use HTTPS. | Itself. | 0.31 | Keep. |
| `TestANewNodeWithAnOldBrokerReportsBrokerTooOldForMail` | A broker without the mail-send call gives "broker too old". | Itself. The other broker-too-old tests cover other calls. | 0.44 | Keep. |
| `TestAnOldNodeIsToldToUpgradeBeforeMailIsHandedToIt` | A node without the mail kinds gives "node too old". | Itself. The other node-too-old tests cover other kinds. | 0.11 | Keep. |
| `TestTheWaiterWakesAnIdleSessionWithStatusTwoAndLeavesTheMailInPlace` | The waiter wakes an idle session with status 2, shows no content, leaves the mail, and does not ring twice for one message. | Itself. | 0.75 | Keep. |
| `TestANewerWaiterReplacesTheOlderAndADayOfTurnsLeavesOneWaiter` | A newer waiter replaces the older. One presence file stays and it goes on exit. | Itself. | 0.56 | Keep. |
| `TestAWaiterFacingCrossSessionInboundRefuseStandsDownInEveryScope` | A `refuse` setting in any of five settings scopes makes the waiter stand down quietly. In-process. | Itself. | 0.01 | Keep. |
| `TestTurnHooksAndIdentifiedHolderCallsRingWithoutRecordingOrRemoving` | The turn hooks and `list` ring for waiting mail without writing the ring ledger or removing mail. | Itself. The refused-claim notice test checks that a notice never rings, the opposite side. | 0.96 | Keep. |
| `TestMailOfAnUnknownVersionIsNeverRungOrReadAndStatusSaysWhy` | Mail and registrations of an unknown version are never rung or read, never removed, and `status` says to upgrade. | Itself. | 0.14 | Keep. |
| `TestSetupClaudePrintsTheMailHooksWithTheWaiterAsAsyncRewake` | `setup claude` prints valid hooks JSON with the waiter as async rewake. In-process. | Itself. | 0.00 | Keep. |
| `TestTheApprovalCommandsReachTheBrokerOnlyThroughItsAdminSocket` | The approve, forget, pending, bindings, admit, link, and revoke commands work over the admin socket and no handoff kind carries an approval. Approve names the broker owner. | Itself. | 0.33 | Keep. |

### acting_for_test.go, node_pair_test.go, refusal_notice_test.go, githook_cost_test.go

| Test | Contract | Primary owner | s | Verdict |
|------|----------|---------------|---|---------|
| `TestClaimWithActingForWritesNewRequestVersion` | A claim with `--acting-for` writes the claim request at the version that marks it explicit. The unbound label is refused with the approve step. | Itself. | 0.59 | Keep. |
| `TestClaimWithoutActingForKeepsOldVersion` | A plain claim writes the claim kind's first version, so an older node can read it. | Itself. | 0.59 | Keep. |
| `TestClaimWithActingForRefusedByOldNode` | A node with an older request version refuses `--acting-for` as "node too old" and writes no request. | Itself. | 0.20 | Keep. |
| `TestAUserReleasesTheAgentsLeaseForThemByID` | A user releases, by ID from their own machine, a lease an agent holds for them on another machine. | Itself. | 1.29 | Keep. |
| `TestNodePairBindsAnUnboundMachineThroughThePage` | `node pair` reaches the broker over the node's TLS setup, prints the label, and the page binds the label with the printed code. | Itself. | 0.10 | Keep. |
| `TestBrokerCrossUserPrintsTheUnboundLabelsBeforeTurningOn` | `broker cross-user true` lists the unbound labels before it says cross-user is on. | Itself. | 0.06 | Keep. |
| `TestARefusedClaimNoticeNeverRingsAndArrivesOnTheNextCall` | A refused-claim notice never rings the turn hooks and arrives on the next call, then goes. | Itself. | 0.81 | Keep. |
| `TestMeasureTheHookOnALongRebase` | A timing run, off unless `NITIPAN_MEASURE_REBASE=1` is set. It asserts nothing. | Not a test of a contract. | 0.00 | Keep. |

Rig-sharing leads from this group, for M2. The two `who am-i` tests build the same four fixtures. `TestRenewPrintsTheToken`
and `TestRenewPrintsTheNewExpiry` both claim and renew. The two list tests both claim and list. The three together
cost about 3 s, so these are small leads.

## Contracts and owners: subprocess race tests

| Test | Contract | Primary owner | s | Verdict |
|------|----------|---------------|---|---------|
| `TestAcquireRaceNeverLetsTwoOverlappingClaimsSucceed` | Eight processes claim overlapping keys, six rounds. Exactly one wins. | Itself. | 6.6 | Keep. |
| `TestAcquireRaceNeverExceedsTheSlotCount` | Eight processes claim a resource with two slots, six rounds. Exactly two win. | Itself. The exclusion rule is different from the one above. | 6.5 | Keep. |
| `TestSubLeaseRaceNeverLetsTwoOverlappingGrantsOrClaimsSucceed` | Overlapping sub-lease grants race claims by other holders. One grant wins and no claim does. | Itself. | 18.9 | Keep. |
| `TestWaiterKilledMidWaitLeavesNothingInTheStateDirectory` | A waiter killed mid-wait leaves no file behind. | Itself. | 1.1 | Keep. |

## In-process tests (not e2e)

The other test files use the in-process `world` and no subprocess or broker. Their baseline total is 59.6 s across
about 360 tests, of which `recall_test.go` is 12.6 s, `sublease_test.go` 10.2 s, and `lifecycle_test.go` 8.4 s.
`githook_recall_test.go` (2.3 s) calls the hook in-process. `githook_cost_test.go` does nothing unless
`NITIPAN_MEASURE_REBASE=1` is set. The audit did not examine these tests for overlap, since they are outside the proposal's
subject of e2e tests.

## Where the time is

Time by file, from the baseline run (top-level tests only, seconds):

| File | s | Tests |
|------|---|-------|
| `githook_e2e_test.go` | 168.7 | 9 |
| `push_e2e_test.go` | 111.1 | 14 |
| `push_classify_test.go` | 64.6 | 6 |
| `fence_mode_test.go` | 49.8 | 10 |
| `wide_test.go` | 34.9 | 16 |
| `race_test.go` | 33.1 | 4 |
| every other file | 101.6 | 404 |

The four shell-rig files hold 394.2 s of 564.9 s. In the channel and pass tables, a paired rig costs at most 3.8 s
(the cheapest row, a single refused commit, took 3.8 s in total). The two tables build 17 paired rigs.

## Findings

Confirmed:

- Three tests were redundant once their distinct assertions moved. They are listed under "Retired tests".
- The 56 broker and node tests, read assertion by assertion, hold no duplicate. Each is the only test of its contract.
- The package time is the sum of its tests. No test runs in parallel with another.

Not confirmed, and left as leads for rig sharing:

- The 24 rig constructions in `githook_e2e_test.go` (17 of them in the channel and pass tables) dominate the 168.7 s of
  that file. Whether sharing a rig between rows keeps the rows independent needs the shuffled-order run that M2 requires.
- The stray fence ref pair in `push_e2e_test.go` could be one test on one rig.

Open question: none.

## Status

Changed by this audit: the three retirements, the `WantOutput` field, the false-mode ordering check, and the stopped-node step in
`internal/cli/fence_mode_test.go`, the removal of tests and a row in `internal/cli/push_e2e_test.go` and
`internal/cli/push_classify_test.go`, and the renamed mirror test. No production code changed. Open: the package is still
at 551.0 s against the 300 s target, so M2 and M3 remain.

## Rig sharing (milestone M2)

Date: 2026-11-16, same machine and branch. All times are from `go test -race -count=1 -json ./internal/cli`, before
(551.0 s run of the M1 review state) and after.

Five tables now build their rig once and give every row a restored copy of it. The package went from 551.03 s to 454.35 s.
A second run of the same code through `make ci` took 439.6 s, so single runs carry about 15 s of noise at this size. The
per-table savings below are the difference of the top-level test times of the two runs.

| Test | Rows | Before (s) | After (s) | Saved (s) |
|------|------|-----------|-----------|-----------|
| `TestTheHookRefusesEveryChannelToTouchAnotherHoldersKeys` | 9 | 65.45 | 38.16 | 27.3 |
| `TestTheHookPassesWhatDoesNotCollide` | 8 | 57.82 | 33.89 | 23.9 |
| `TestAMirrorPushInAnySpellingIsRefusedUntilTheFenceRefsAreHere` | 4 | 35.59 | 13.47 | 22.1 |
| `TestAFencedPushFailsAsTheRulesSayForEachKindOfRemote` | 5 | 32.18 | 13.36 | 18.8 |
| `TestAHigherTokenOnTheRemoteIsRefusedBeforeGitRuns` | 2 | 10.77 | 5.90 | 4.9 |

The rest is about 0.2 s per row to restore, then the git work the row exists for. A paired rig costs about 3.6 s. Each
table pays that once. The channel and pass rows still take 1 s to 9 s each, because every ref update runs the hook, and
the hook is a process of the test binary under the race detector. More sharing cannot reduce that.

How the rows stay isolated. `rig.snapshot` copies the repository, the state directory, the home directory, and everything
else under the rig's root except the scratch directory. `rig.restore` runs at the start of each row. It deletes all of that
and copies the snapshot back with `cp -a`. It also empties the scratch directory, which held script files and any clone a
row made. A row therefore starts from the same bytes whatever an earlier row did. That
covers branches, tags, worktrees, a bare remote and its clones, git config, hooks, lease records, and fence marks. The
agent shells survive, so the leases in the snapshot still belong to live processes. An agent holds no per-row state,
because every script it runs is a fresh `sh` process, and none is running when a row starts. Emptying scratch is safe
for the same reason: a script is written and run within one call, and nothing reads an earlier script's files.

The rows asserted the same things before and after. Two orderings changed. In the higher-token test, the row's `git config`
now runs after the agent's claim and commit and not before them. In the remote-failure test, `Arrange` still runs after
the commit. The mode key is read by the push, so it does not matter whether it was set before the claim.

Row independence was proven directly: each of the 28 rows of these five tables ran alone, with
`go test -race -count=1 -v -run '^Test$/^row$' ./internal/cli`, and every one passed. A `-shuffle` run shuffles only
top-level tests, so it is a separate check.

Considered and left alone:

| Lead | Why it stays |
|------|--------------|
| The two stray fence ref tests | Two top-level tests with two contracts. Sharing a rig means merging them under a new name, or a package-level rig. It would save about 3.6 s. |
| The commit-refusal tests and the other single-test paired rigs of `githook_e2e_test.go` | Same reason. Each saves about 3.6 s and needs a package-level rig that tests share across top-level tests. |
| The rows of the fence-mode tests on the wide fixture | The state is a live broker, node, two clones, and a remote. A byte copy cannot restore a running broker. A reset by hand would leave room for a row to rely on an earlier one. Each row costs 1 s to 3 s. |
| The small broker and node leads | They save about 1 s each, and the fixtures hold live brokers. |

## Test locations after the split

The audit's file names are the ones before the split. The shell rig tests moved to their own test packages. The rig, which
the sections above call `rig`, is `clitest.Rig` in `internal/cli/clitest`.

| Audited file | Now |
|--------------|-----|
| `githook_e2e_test.go` | `internal/cli/e2e/githook/githook_test.go`. The rig moved to `internal/cli/clitest/rig.go`. |
| `githook_cost_test.go` | `internal/cli/e2e/githook/cost_test.go`. |
| `push_e2e_test.go` | The rig tests are in `internal/cli/e2e/push/push_test.go`. The fence key unit tests are in `internal/cli/fencekey_test.go`. |
| `push_classify_test.go` | The remote-failure and higher-token tables are in `internal/cli/e2e/push/push_test.go`. The classifier table and the collateral-rejection test stay in `internal/cli`. |
| `fence_mode_test.go` | The hook-mode table is in `internal/cli/e2e/push/push_test.go`. The rest stays in `internal/cli`, because it uses the wide fixture. |
