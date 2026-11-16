package push

import (
	"cmp"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/space-armada/nitipan/internal/cli/clitest"
	"github.com/space-armada/nitipan/internal/exitcode"
)

// These tests drive the real hooks and a real bare remote through the rig of clitest.

func TestThePrePushHookRefusesAPlainPushThatLacksTheFenceAndNitipanPushCarriesIt(t *testing.T) {
	r := clitest.NewRig(t)
	r.Must(r.User(clitest.RemoteSetup))

	alpha := r.Agent("alpha")
	lease := alpha.Claim("src")
	r.PlantBrokerLease(lease, 5)

	alpha.Must(t, `echo x >> src/a.txt; git commit -qam c`)

	plain := alpha.Run(`git push origin main`)
	if plain.Status == 0 || !strings.Contains(plain.Stderr, "nitipan push origin") {
		t.Fatalf("a plain push of a fenced path must be refused and name nitipan push:\n%s", plain.Stderr)
	}

	if got := r.FenceRefs(); got != "" {
		t.Fatalf("a refused push left a fence behind: %s", got)
	}

	wrapped := alpha.Run(`nit push origin main`)
	if wrapped.Status != 0 {
		t.Fatalf("nitipan push failed: %d\n%s%s", wrapped.Status, wrapped.Stdout, wrapped.Stderr)
	}

	if got := r.FenceRefs(); !strings.Contains(got, r.FenceName("src")) {
		t.Fatalf("no fence ref on the remote: %q", got)
	}

	body := r.Must(r.User(`git --git-dir "$ROOT/origin.git" cat-file blob ` + r.FenceName("src") + `:fence.json`)).Stdout
	if !strings.Contains(body, `"token":5`) || !strings.Contains(body, `"path":"src"`) {
		t.Fatalf("fence.json = %s", body)
	}

	author := r.Must(r.User(`git --git-dir "$ROOT/origin.git" log -1 --format='%an <%ae>' ` + r.FenceName("src"))).Stdout
	if strings.TrimSpace(author) != "nitipan <nitipan@invalid>" {
		t.Errorf("the fence names %q", author)
	}

	main := r.Refs("main")[0]
	if got := strings.TrimSpace(r.Must(r.User(`git --git-dir "$ROOT/origin.git" rev-parse main`)).Stdout); got != main {
		t.Errorf("remote main = %s, want %s", got, main)
	}
}

func TestOnlyTheUsersOwnTerminalCanDeleteAFenceRef(t *testing.T) {
	r := clitest.NewRig(t)
	r.Must(r.User(clitest.RemoteSetup))

	alpha := r.Agent("alpha")
	r.PlantBrokerLease(alpha.Claim("src"), 5)
	alpha.Must(t, `echo x >> src/a.txt; git commit -qam c`)
	alpha.Must(t, `nit push origin main`)

	asAgent := alpha.Run(`nit fence delete origin ` + r.RootSHA() + `/src`)
	if asAgent.Status != exitcode.Refused || strings.Contains(asAgent.Stderr, "--no-verify") {
		t.Fatalf("an agent's fence delete: status %d\n%s", asAgent.Status, asAgent.Stderr)
	}

	rawDelete := alpha.Run(`git push origin :` + r.FenceName("src"))
	if rawDelete.Status == 0 {
		t.Fatal("an agent deleted a fence ref with git push")
	}

	userRaw := r.User(`cd "$REPO"; git push origin :` + r.FenceName("src"))
	if userRaw.Status == 0 {
		t.Fatal("the user deleted a fence ref without fence delete")
	}

	if got := r.FenceRefs(); !strings.Contains(got, r.FenceName("src")) {
		t.Fatalf("the fence is gone: %q", got)
	}

	res := r.User(`cd "$REPO"; nit fence delete origin '` + r.RootSHA() + `/src'`)
	if res.Status != 0 {
		t.Fatalf("fence delete: %d\n%s", res.Status, res.Stderr)
	}

	if got := r.FenceRefs(); got != "" {
		t.Fatalf("the fence is still there: %q", got)
	}
}

// A competing writer moves the fence between nitipan push's check and the push itself. The push loses
// the compare-and-swap, fetches again, and goes through. The chained hook runs after nitipan's own
// check, so it is where the race can be forced without a sleep.
func TestALostCompareAndSwapIsRetried(t *testing.T) {
	r := clitest.NewRig(t)
	r.Must(r.User(clitest.RemoteSetup))

	alpha := r.Agent("alpha")
	r.PlantBrokerLease(alpha.Claim("src"), 5)
	alpha.Must(t, `echo x >> src/a.txt; git commit -qam c`)
	alpha.Must(t, `nit push origin main`)

	alpha.Must(t, `echo y >> src/a.txt; git commit -qam c2`)

	racer := `#!/bin/sh
if [ -e "$ROOT/raced" ]; then exit 0; fi
touch "$ROOT/raced"
cd "$ROOT/origin.git"
ref=` + r.FenceName("src") + `
tree=$(git rev-parse "$ref^{tree}")
new=$(GIT_AUTHOR_NAME=n GIT_AUTHOR_EMAIL=n@invalid GIT_COMMITTER_NAME=n GIT_COMMITTER_EMAIL=n@invalid git commit-tree "$tree" -p "$ref" -m racer)
git update-ref "$ref" "$new"
`

	hook := filepath.Join(r.Repo, ".git", "hooks", "pre-push.nitipan-orig")
	if err := os.WriteFile(hook, []byte(racer), 0o755); err != nil {
		t.Fatal(err)
	}

	res := alpha.Run(`nit push origin main`)
	if res.Status != 0 {
		t.Fatalf("status %d\n%s%s", res.Status, res.Stdout, res.Stderr)
	}

	if _, err := os.Stat(filepath.Join(r.Root, "raced")); err != nil {
		t.Fatal("the racing writer never ran, so the test proved nothing")
	}

	count := strings.TrimSpace(r.Must(r.User(`git --git-dir "$ROOT/origin.git" rev-list --count ` + r.FenceName("src"))).Stdout)
	if count != "3" {
		t.Errorf("the fence has %s commits, want 3: first push, the racer, and the retry", count)
	}
}

func TestAnAgentWithNoLeaseIsNotAskedForAFenceWhereNoFenceExists(t *testing.T) {
	r := clitest.NewRig(t)
	r.Must(r.User(clitest.RemoteSetup))

	beta := r.Agent("beta")
	beta.Must(t, `echo x >> README; git commit -qam c; git push -q origin main`)

	if got := r.FenceRefs(); got != "" {
		t.Errorf("a push by an agent with no broker lease created a fence: %q", got)
	}
}

// One remote holds fence objects of three versions. The binary reads the newer minor, refreshes it
// without dropping a field it does not know, writes its own at its own minor, and refuses the newer
// major with the upgrade message.
func TestOneRemoteHoldsFencesOfThreeVersions(t *testing.T) {
	r := clitest.NewRig(t)
	r.Must(r.User(clitest.RemoteSetup))

	r.PlantFence("src", `{"version":"1.1","token":3,"path":"src","lease":"X","future":1}`)
	root := r.PlantFence("%00", `{"version":"1.1","token":2,"path":"%00","lease":"Y","future":2}`)
	r.PlantFence("docs", `{"version":"2.0","token":"seven","path":42}`)

	rootTree := strings.TrimSpace(r.Must(r.User(`git --git-dir "$ROOT/origin.git" rev-parse ` + r.FenceName("%00") + `^{tree}`)).Stdout)

	alpha := r.Agent("alpha")
	r.PlantBrokerLease(alpha.Claim("src"), 6)

	alpha.Must(t, `echo x >> src/a.txt; git commit -qam c`)
	alpha.Must(t, `nit push origin main`)

	own := r.Must(r.User(`git --git-dir "$ROOT/origin.git" cat-file blob ` + r.FenceName("src") + `:fence.json`)).Stdout
	if !strings.Contains(own, `"version":"1.0"`) || !strings.Contains(own, `"token":6`) || strings.Contains(own, "future") {
		t.Errorf("the key the pusher holds is rewritten at its own version: %s", own)
	}

	if got := strings.TrimSpace(r.Must(r.User(`git --git-dir "$ROOT/origin.git" rev-parse ` + r.FenceName("%00") + `^{tree}`)).Stdout); got != rootTree {
		t.Errorf("the ancestor was refreshed with a new tree %s, want the old one %s", got, rootTree)
	}

	if got := strings.TrimSpace(r.Must(r.User(`git --git-dir "$ROOT/origin.git" rev-parse ` + r.FenceName("%00") + `^`)).Stdout); got != root {
		t.Errorf("the refreshed ancestor's parent = %s, want %s", got, root)
	}

	alpha.Must(t, `echo y >> docs/b.txt; git commit -qam d`)

	refused := alpha.Run(`nit push origin main`)
	if refused.Status != exitcode.Refused || !strings.Contains(refused.Stderr, "newer nitipan") || !strings.Contains(refused.Stderr, "Upgrade nitipan") {
		t.Fatalf("status %d\n%s", refused.Status, refused.Stderr)
	}
}

func TestAFenceRefNameThatDoesNotDecodeRefusesEveryPushToThatRemote(t *testing.T) {
	r := clitest.NewRig(t)
	r.Must(r.User(clitest.RemoteSetup))

	r.Must(r.User(`cd "$ROOT/origin.git"; git update-ref refs/nitipan/fence/` + r.RootSHA() + `/Not-Canonical main`))

	alpha := r.Agent("alpha")
	r.PlantBrokerLease(alpha.Claim("src"), 5)
	alpha.Must(t, `echo x >> src/a.txt; git commit -qam c`)

	res := alpha.Run(`nit push origin main`)
	if res.Status != exitcode.Refused || !strings.Contains(res.Stderr, "Upgrade nitipan") || !strings.Contains(res.Stderr, "Not-Canonical") {
		t.Fatalf("status %d\n%s", res.Status, res.Stderr)
	}
}

// A checkout installed before the pre-push hook existed has only the first hook. The claim says to
// install again.
func TestACheckoutWithOnlyTheFirstHookIsToldToInstallAgain(t *testing.T) {
	r := clitest.NewRig(t)

	if err := os.Remove(filepath.Join(r.Repo, ".git", "hooks", "pre-push")); err != nil {
		t.Fatal(err)
	}

	res := r.Agent("alpha").Run(`nit acquire --checkout "$REPO" --name alpha`)
	if res.Status == 0 || !strings.Contains(res.Stderr, "there is no pre-push hook") || !strings.Contains(res.Stderr, "nitipan setup git --install") {
		t.Fatalf("status %d\n%s", res.Status, res.Stderr)
	}
}

// git accepts an abbreviated long option, and an alias can hide the flag. The hook does not look for
// the flag. It refuses any push while the clone's fence refs differ from the remote's, and says how to
// fetch them by hand. Its own fetch lets the next push through.
func TestAMirrorPushInAnySpellingIsRefusedUntilTheFenceRefsAreHere(t *testing.T) {
	pushes := []string{
		`git push --mirror origin`,
		`git push --mir origin`,
		`git -c alias.p='push --mirror' p origin`,
		`git -c remote.origin.mirror=true push origin`,
	}

	r := clitest.NewRig(t)
	r.Must(r.User(clitest.RemoteSetup))

	alpha := r.Agent("alpha")
	r.PlantBrokerLease(alpha.Claim("src"), 5)
	alpha.Must(t, `echo x >> src/a.txt; git commit -qam c`)
	alpha.Must(t, `nit push origin main`)
	r.Snapshot()

	for _, push := range pushes {
		t.Run(push, func(t *testing.T) {
			r.Restore(t)

			r.Must(r.User(`cd "$REPO"; git update-ref -d ` + r.FenceName("src")))

			refused := r.User(`cd "$REPO"; ` + push)
			if refused.Status == 0 {
				t.Fatalf("a push from a clone that lacks the fence refs must be refused\n%s%s", refused.Stdout, refused.Stderr)
			}

			clitest.WantContains(t, "stderr", refused.Stderr, "fence refs differ from the remote's", "fetched them just now, so push again",
				"git fetch origin '+refs/nitipan/fence/*:refs/nitipan/fence/*'")

			if got := r.FenceRefs(); !strings.Contains(got, r.FenceName("src")) {
				t.Fatalf("the refused push deleted the fence: %q", got)
			}

			r.Must(r.User(`cd "$REPO"; ` + push))

			if got := r.FenceRefs(); !strings.Contains(got, r.FenceName("src")) {
				t.Fatalf("the second push deleted the fence: %q", got)
			}
		})
	}
}

// An agent could otherwise push a fence ref with a huge token and lock every other holder out. The
// user's own terminal holds no lease and is not held to the plan, so it may create a well-formed ref.
func TestAnAgentCannotPushAFenceRefItsLeasesDoNotCallFor(t *testing.T) {
	r := clitest.NewRig(t)
	r.Must(r.User(clitest.RemoteSetup))

	alpha := r.Agent("alpha")
	r.PlantBrokerLease(alpha.Claim("src"), 5)

	extra := `git push origin HEAD:refs/nitipan/fence/` + r.RootSHA() + `/%00`

	refused := alpha.Run(extra)
	if refused.Status == 0 || !strings.Contains(refused.Stderr, "fence refs that the leases you hold do not call for") {
		t.Fatalf("status %d\n%s", refused.Status, refused.Stderr)
	}

	if got := r.FenceRefs(); got != "" {
		t.Fatalf("the refused push left a fence behind: %q", got)
	}

	r.Must(r.User(`cd "$REPO"; ` + extra))
}

// A branch git rejects as behind drops out of the hook's input, which leaves a fence ref that no branch
// carries. The refusal must then name a rejected branch as a possible cause, but only when the leases
// call for the fence ref. A fence ref no lease calls for gets no such hint.
func TestAHookRefusalOfALoneFenceRefNamesABehindBranchOnlyWhenTheLeasesCallForIt(t *testing.T) {
	r := clitest.NewRig(t)
	r.Must(r.User(clitest.RemoteSetup))

	alpha := r.Agent("alpha")
	r.PlantBrokerLease(alpha.Claim("src"), 5)

	called := alpha.Run(`git push origin HEAD:` + r.FenceName("src"))
	if called.Status == 0 || !strings.Contains(called.Stderr, "a branch in this push may have been rejected as behind") {
		t.Fatalf("a fence ref the leases call for must carry the hint: status %d\n%s", called.Status, called.Stderr)
	}

	stray := alpha.Run(`git push origin HEAD:refs/nitipan/fence/` + r.RootSHA() + `/%00`)
	if stray.Status == 0 || strings.Contains(stray.Stderr, "rejected as behind") {
		t.Fatalf("a fence ref no lease calls for must not carry the hint: status %d\n%s", stray.Status, stray.Stderr)
	}
}

type remoteFailureTest struct {
	Name string

	// Arrange sets the remote up after the agent committed.
	Arrange func(r *clitest.Rig)

	// Refused is set when the push must read as a host refusal of the fence ref. With the key unset it falls
	// back to a lease check, which has no broker to renew with in this rig.
	Refused bool

	// BranchMoves is set when another writer moves the remote branch, so the comparison to the old tip is
	// moot.
	BranchMoves bool

	// WantFailure is how the push ends when the rules fall through. It is git's status unless the
	// pre-push hook refused first.
	WantFailure string

	// WantOutput is what the user must see of git's own output, on stdout or stderr.
	WantOutput []string
}

var remoteFailureTests = []remoteFailureTest{
	{
		Name: "a pre-receive hook that declines every ref",
		Arrange: func(r *clitest.Rig) {
			r.RemoteHook("pre-receive", `echo "declined by policy" >&2; exit 1`)
		},
		Refused:    true,
		WantOutput: []string{"[remote rejected] (pre-receive hook declined)", "declined by policy"},
	},
	{
		Name: "an update hook that refuses every ref one by one",
		Arrange: func(r *clitest.Rig) {
			r.RemoteHook("update", `echo "no refs at all" >&2; exit 1`)
		},
		WantOutput: []string{"[remote rejected] (hook declined)", "[remote rejected] (atomic push failure)", "no refs at all"},
	},
	{
		Name: "a branch that is not a fast-forward",
		Arrange: func(r *clitest.Rig) {
			r.Must(r.User(`git clone -q "$ROOT/origin.git" "$SCRATCH/other"
cd "$SCRATCH/other"
echo n > src/other.txt
git add src/other.txt
git commit -qm newer
git push -q origin main
cd "$REPO"
git fetch -q origin
`))
		},
		BranchMoves: true,
		// The pusher compares the remote tip with the branch before it runs git. It says the branch is
		// behind and never reaches the hook, which would call the fence ref one the leases do not call for.
		WantFailure: "nitipan did not push",
		WantOutput:  []string{"refs/heads/main is behind origin", "Fetch and rebase"},
	},
	{
		Name: "a lock held on the fence ref",
		Arrange: func(r *clitest.Rig) {
			r.Must(r.User(`mkdir -p "$ROOT/origin.git/refs/nitipan/fence/` + r.RootSHA() + `"
: > "$ROOT/origin.git/` + r.FenceName("src") + `.lock"
`))
		},
		WantOutput: []string{"[remote rejected] (atomic transaction failed)", "cannot lock ref"},
	},
	{
		Name: "a fence ref that fails at commit on a directory and file conflict",
		Arrange: func(r *clitest.Rig) {
			// The parent name is hidden from ls-remote, so the pusher plans a fence under it. Receive-pack
			// still sees the file, and the transaction fails at commit.
			r.Must(r.User(`cd "$ROOT/origin.git"
git update-ref refs/nitipan/fence/` + r.RootSHA() + ` main
git config uploadpack.hideRefs refs/nitipan/fence/` + r.RootSHA() + `
`))
		},
		WantOutput: []string{"[remote rejected] (atomic transaction failed)", "error: cannot lock ref"},
	},
}

// Each case is a remote failing a fenced push in its own way. The branch is behind or refused in some,
// and the fence ref in others. Only a fence ref refused with a reason of its own is a host refusal.
// Everything else must fail with git's output on screen, and must record nothing.
func TestAFencedPushFailsAsTheRulesSayForEachKindOfRemote(t *testing.T) {
	r := clitest.NewRig(t)
	r.Must(r.User(clitest.RemoteSetup))

	alpha := r.Agent("alpha")
	r.PlantBrokerLease(alpha.Claim("src"), 5)
	alpha.Must(t, `echo x >> src/a.txt; git commit -qam c`)
	r.Snapshot()

	for _, test := range remoteFailureTests {
		t.Run(test.Name, func(t *testing.T) {
			r.Restore(t)

			before := strings.TrimSpace(r.Must(r.User(`git --git-dir "$ROOT/origin.git" rev-parse main`)).Stdout)

			test.Arrange(r)

			res := alpha.Run(`nit push origin main`)
			if res.Status == 0 {
				t.Fatalf("the push must fail\n%s%s", res.Stdout, res.Stderr)
			}

			out := res.Stdout + res.Stderr

			for _, want := range test.WantOutput {
				if !strings.Contains(out, want) {
					t.Errorf("the user must see %q of git's output:\n%s", want, out)
				}
			}

			if got := strings.Contains(res.Stderr, "refused the fence ref"); got != test.Refused {
				t.Errorf("fence refusal reported = %v, want %v\n%s", got, test.Refused, res.Stderr)
			}

			if test.Refused && !strings.Contains(res.Stderr, "not a lost lease") {
				t.Errorf("a fence refusal must say it is no lost lease:\n%s", res.Stderr)
			}

			wantFailure := cmp.Or(test.WantFailure, "git push failed with status")

			if !test.Refused && !strings.Contains(res.Stderr, wantFailure) {
				t.Errorf("rule 4 must fail with %q:\n%s", wantFailure, res.Stderr)
			}

			if fellBack := strings.Contains(res.Stderr, "lease check and not fencing"); fellBack != test.Refused {
				t.Errorf("fell back to a lease check = %v, want %v: only a host refusal of the fence falls back\n%s", fellBack, test.Refused, res.Stderr)
			}

			if got := r.FenceRefs(); strings.Contains(got, r.FenceName("src")) {
				t.Errorf("a failed push left a fence behind: %q", got)
			}

			if !test.BranchMoves {
				if got := strings.TrimSpace(r.Must(r.User(`git --git-dir "$ROOT/origin.git" rev-parse main`)).Stdout); got != before {
					t.Errorf("the remote branch moved to %s from %s", got, before)
				}
			}

			for _, key := range []string{"fence", "atomic"} {
				if got := r.User(`cd "$REPO"; git config nitipan.origin.` + key); got.Status == 0 {
					t.Errorf("nitipan.origin.%s = %q, want nothing recorded", key, got.Stdout)
				}
			}
		})
	}
}

// The remote's update hook moves the repository away while it refuses the fence ref. The refusal looks
// like rule 3, but the pusher cannot ask the remote whether a fence moved, and rule 1 comes first.
func TestAFencedPushToARemoteThatVanishesFailsWithoutFallingBack(t *testing.T) {
	r := clitest.NewRig(t)
	r.Must(r.User(clitest.RemoteSetup))

	alpha := r.Agent("alpha")
	r.PlantBrokerLease(alpha.Claim("src"), 5)
	alpha.Must(t, `echo x >> src/a.txt; git commit -qam c`)

	r.RemoteHook("update", `case "$1" in refs/nitipan/fence/*) cd /; mv `+filepath.Join(r.Root, "origin.git")+` `+
		filepath.Join(r.Root, "gone.git")+`; exit 1;; esac`)

	res := alpha.Run(`nit push origin main`)
	if res.Status == 0 {
		t.Fatalf("the push must fail\n%s%s", res.Stdout, res.Stderr)
	}

	if !strings.Contains(res.Stderr, "could not be asked whether a fence ref moved") {
		t.Errorf("the failure must say rule 1 could not run:\n%s", res.Stderr)
	}

	if strings.Contains(res.Stderr, "lease check") || strings.Contains(res.Stderr, "refused the fence ref") {
		t.Errorf("a vanished remote is no host refusal:\n%s", res.Stderr)
	}
}

// An unreachable remote fails at the pusher's own ls-remote, before git push runs. The classifier is
// never reached. The table row for a failure with no ref lines owns the classifier side of this case.
func TestAPushToAnUnreachableRemoteFailsBeforeGitPushRuns(t *testing.T) {
	r := clitest.NewRig(t)
	r.Must(r.User(clitest.RemoteSetup))

	alpha := r.Agent("alpha")
	r.PlantBrokerLease(alpha.Claim("src"), 5)
	alpha.Must(t, `echo x >> src/a.txt; git commit -qam c`)
	r.Must(r.User(`cd "$REPO"; git remote set-url origin "$ROOT/nowhere.git"`))

	res := alpha.Run(`nit push origin main`)
	if res.Status == 0 {
		t.Fatalf("the push must fail\n%s%s", res.Stdout, res.Stderr)
	}

	if strings.Contains(res.Stderr, "lease check") || strings.Contains(res.Stderr, "refused the fence ref") {
		t.Errorf("an unreachable remote is no host refusal:\n%s", res.Stderr)
	}
}

type higherTokenTest struct {
	Name string

	// Config is the shell the user runs to set the remote's mode.
	Config string
}

var higherTokenTests = []higherTokenTest{
	{Name: "the key unset"},
	{Name: "the key true", Config: `git config nitipan.origin.fence true`},
}

// A fence ref with a higher token than the pusher's is refused before git runs, so git never sees the
// push and the remote is left as it was. This holds in the unset and true states, where the fenced
// attempt would have made it.
func TestAHigherTokenOnTheRemoteIsRefusedBeforeGitRuns(t *testing.T) {
	r := clitest.NewRig(t)
	r.Must(r.User(clitest.RemoteSetup))
	r.PlantFence("src", `{"version":"1.0","token":9,"path":"src","lease":"X"}`)

	alpha := r.Agent("alpha")
	r.PlantBrokerLease(alpha.Claim("src"), 5)
	alpha.Must(t, `echo x >> src/a.txt; git commit -qam c`)
	r.Snapshot()

	for _, test := range higherTokenTests {
		t.Run(test.Name, func(t *testing.T) {
			r.Restore(t)

			if test.Config != "" {
				r.Must(r.User(`cd "$REPO"; ` + test.Config))
			}

			res := alpha.Run(`nit push origin main`)
			if res.Status != exitcode.Refused {
				t.Fatalf("status %d, want %d\n%s%s", res.Status, exitcode.Refused, res.Stdout, res.Stderr)
			}

			if strings.Contains(res.Stdout+res.Stderr, "[remote rejected]") || strings.Contains(res.Stdout, "To ") {
				t.Errorf("git ran:\n%s%s", res.Stdout, res.Stderr)
			}
		})
	}
}

type hookModeTest struct {
	Name string

	// Setup is the shell the user runs, in the repository, to set the modes.
	Setup string

	// Push is how the agent pushes. It can set the fallback variable or point git at a global file.
	Push string

	// Want is what stderr must say, and the push must fail. The rig has no broker, so a lease check ends
	// at the broker and a refusal ends at the missing fence refs.
	Want []string

	// Once is a line that stderr must carry exactly once.
	Once string
}

const (
	hookLeaseCheck = "so the push gets a lease check and not fencing"
	hookRefuses    = "lacks the fence refs"
	hookPush       = "git push origin main"
)

var hookModeTests = []hookModeTest{
	{
		Name: "unset with no variable refuses the fence-less push",
		Push: hookPush,
		Want: []string{hookRefuses},
	},
	{
		Name: "unset with the variable naming the remote runs the lease check",
		Push: "NITIPAN_FENCE_FALLBACK=origin " + hookPush,
		Want: []string{hookLeaseCheck, "nitipan push chose a lease check for this push after origin refused the fence"},
	},
	{
		Name: "unset with the variable naming another remote refuses",
		Push: "NITIPAN_FENCE_FALLBACK=upstream " + hookPush,
		Want: []string{hookRefuses},
	},
	{
		Name:  "true refuses even with the variable",
		Setup: `git config nitipan.origin.fence true`,
		Push:  "NITIPAN_FENCE_FALLBACK=origin " + hookPush,
		Want:  []string{hookRefuses},
	},
	{
		Name:  "false runs the lease check and names the key",
		Setup: `git config nitipan.origin.fence false`,
		Push:  hookPush,
		Want:  []string{hookLeaseCheck, "nitipan.origin.fence is false"},
	},
	{
		Name:  "false in the global config runs the lease check",
		Setup: `printf '[nitipan "origin"]\n\tfence = false\n' > "$HOME/.gitconfig"`,
		Push:  `GIT_CONFIG_GLOBAL="$HOME/.gitconfig" ` + hookPush,
		Want:  []string{hookLeaseCheck, "nitipan.origin.fence is false"},
	},
	{
		Name:  "the old key acts as false",
		Setup: `git config nitipan.origin.atomic false`,
		Push:  hookPush,
		Want:  []string{hookLeaseCheck, "nitipan.origin.atomic is false, which acts as nitipan.origin.fence=false", "nitipan setup git --install"},
		Once:  "nitipan.origin.atomic is false in",
	},
	{
		Name:  "a fence of true beats a leftover old key",
		Setup: `git config nitipan.origin.atomic false; git config nitipan.origin.fence true`,
		Push:  hookPush,
		Want:  []string{hookRefuses, "nitipan.origin.fence wins"},
		Once:  "nitipan.origin.atomic is false in",
	},
	{
		Name:  "a remote named with a slash keeps its own mode",
		Setup: `git config nitipan.team/origin.fence false`,
		Push:  "git push team/origin main",
		Want:  []string{hookLeaseCheck, "nitipan.team/origin.fence is false"},
	},
	{
		Name:  "an invalid fence value fails the hook and names the key and file",
		Setup: `git config nitipan.origin.fence maybe`,
		Push:  hookPush,
		Want:  []string{"nitipan.origin.fence", `"maybe"`, ".git/config", "not a boolean"},
	},
	{
		Name:  "an invalid old value fails the hook and names the key and file",
		Setup: `git config nitipan.origin.atomic perhaps`,
		Push:  hookPush,
		Want:  []string{"nitipan.origin.atomic", `"perhaps"`, ".git/config", "not a boolean"},
	},
}

// The rig is slow to build, so every row shares one repository and an agent, and starts from no mode keys.
func TestThePrePushHookReadsTheFenceModeAndAcceptsOnlyTheSanctionedFallback(t *testing.T) {
	r := clitest.NewRig(t)
	r.Must(r.User(clitest.RemoteSetup))
	r.Must(r.User(`cd "$REPO"; git remote add team/origin "$ROOT/origin.git"`))

	alpha := r.Agent("alpha")
	r.PlantBrokerLease(alpha.Claim("src"), 5)
	alpha.Must(t, `echo x >> src/a.txt; git commit -qam c`)

	for _, test := range hookModeTests {
		t.Run(test.Name, func(t *testing.T) {
			r.Must(r.User(`cd "$REPO"
for key in nitipan.origin.fence nitipan.origin.atomic nitipan.team/origin.fence; do git config --unset-all "$key"; done
rm -f "$HOME/.gitconfig"
` + test.Setup + "\ntrue\n"))

			res := alpha.Run(test.Push)
			if res.Status == 0 {
				t.Fatalf("the push must fail\n%s%s", res.Stdout, res.Stderr)
			}

			for _, want := range test.Want {
				if !strings.Contains(res.Stderr, want) {
					t.Errorf("stderr lacks %q:\n%s", want, res.Stderr)
				}
			}

			if test.Once != "" && strings.Count(res.Stderr, test.Once) != 1 {
				t.Errorf("stderr has %q %d times, want once:\n%s", test.Once, strings.Count(res.Stderr, test.Once), res.Stderr)
			}

			if got := r.FenceRefs(); got != "" {
				t.Errorf("a refused push left a fence behind: %q", got)
			}
		})
	}

	t.Run("the user's own push is never held to an invalid value or the notice", func(t *testing.T) {
		user := r.Must(r.User(`cd "$REPO"
git config nitipan.origin.fence maybe
git config nitipan.origin.atomic false
echo y >> README
git commit -qam u
git push origin main 2>&1
`))

		if strings.Contains(user.Stdout+user.Stderr, "nitipan.origin") {
			t.Errorf("the user's own push printed about the keys:\n%s%s", user.Stdout, user.Stderr)
		}
	})
}
