package githook

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/space-armada/nitipan/internal/cli/clitest"
)

// These tests install the real hook into real repositories and drive real git. Each agent is a
// long-lived shell whose PID is its CLAUDE_PID, so the process walk finds it above every git command it
// runs, and two agents are two holders.

type channelTest struct {
	Name string

	// Setup runs as the user, who is never refused. SetupAlpha runs as alpha, after it.
	Setup      string
	SetupAlpha string

	// Run is what beta does, and the hook must refuse it.
	Run string

	// Want is what the refusal says.
	Want []string

	// Unchanged names the refs that must hold the same commit afterwards.
	Unchanged []string
}

const sideBranch = `
git checkout -q -b side
echo s >> src/a.txt
git commit -qam side
git checkout -q main
`

const siblingWorktree = sideBranch + `
git branch feat main
git worktree add -q "$ROOT/wt2" feat
`

var channelTests = []channelTest{
	{
		Name: "a commit",
		Run:  `echo x >> src/a.txt; git commit -qam c`,
		Want: []string{"git refused to update refs/heads/main", "src/a.txt", "is held by", "agent name \"alpha\""},

		Unchanged: []string{"main"},
	},
	{
		Name:      "reset --hard over a commit that touches another holder's keys",
		Setup:     `cd "$REPO"; echo more >> src/a.txt; git commit -qam usercommit`,
		Run:       `git reset -q --hard HEAD~1`,
		Want:      []string{"git refused to update refs/heads/main", "src/a.txt"},
		Unchanged: []string{"main"},
	},
	{
		Name:       "update-ref on a branch checked out in a sibling worktree",
		Setup:      `cd "$REPO"; ` + siblingWorktree,
		SetupAlpha: `nit acquire --checkout "$ROOT/wt2" --name alpha`,
		Run:        `git update-ref refs/heads/feat side`,
		Want:       []string{"git refused to update refs/heads/feat", "wt2/src/a.txt"},
		Unchanged:  []string{"feat"},
	},
	{
		Name: "branch -f off a branch's unique commits",
		Setup: `cd "$REPO"
git checkout -q -b feat
echo f >> src/a.txt
git commit -qam f
git checkout -q main`,
		Run:       `git branch -f feat main`,
		Want:      []string{"git refused to update refs/heads/feat", "src/a.txt"},
		Unchanged: []string{"feat"},
	},
	{
		Name:      "update-ref in the same worktree",
		Setup:     `cd "$REPO"; ` + sideBranch,
		Run:       `git update-ref refs/heads/main side`,
		Want:      []string{"git refused to update refs/heads/main", "src/a.txt"},
		Unchanged: []string{"main"},
	},
	{
		Name:      "reset --soft in the same worktree",
		Setup:     `cd "$REPO"; ` + sideBranch,
		Run:       `git reset -q --soft side`,
		Want:      []string{"git refused to update refs/heads/main", "src/a.txt"},
		Unchanged: []string{"main"},
	},
	{
		Name:      "a commit on a detached HEAD",
		Run:       `git checkout -q --detach; echo x >> src/a.txt; git commit -qam d`,
		Want:      []string{"git refused to move HEAD", "src/a.txt"},
		Unchanged: []string{"HEAD", "main"},
	},
	{
		Name: "a branch deletion",
		Setup: `cd "$REPO"
git checkout -q -b gone
echo g >> src/a.txt
git commit -qam g
git checkout -q main`,
		Run:       `git branch -D gone`,
		Want:      []string{"git refused to update refs/heads/gone", "src/a.txt"},
		Unchanged: []string{"gone"},
	},
	{
		Name: "a commit in a linked worktree",
		Setup: `cd "$REPO"
git worktree add -q "$ROOT/wt" -b wtb`,
		SetupAlpha: `nit acquire --checkout "$ROOT/wt" --name alpha`,
		Run:        `cd "$ROOT/wt"; echo x >> src/a.txt; git commit -qam c`,
		Want:       []string{"git refused to update refs/heads/wtb", "wt/src/a.txt"},
		Unchanged:  []string{"wtb"},
	},
}

func TestTheHookRefusesEveryChannelToTouchAnotherHoldersKeys(t *testing.T) {
	r, alpha, beta, alphaID, _ := clitest.NewPairedRig(t)
	r.Snapshot()

	for _, test := range channelTests {
		t.Run(test.Name, func(t *testing.T) {
			r.Restore(t)

			if test.Setup != "" {
				r.Must(r.User(test.Setup))
			}

			if test.SetupAlpha != "" {
				r.Must(alpha.Run(test.SetupAlpha))
			}

			before := r.Refs(test.Unchanged...)

			res := beta.Run(test.Run)
			if res.Status == 0 {
				t.Fatalf("beta got through\nstdout: %s\nstderr: %s", res.Stdout, res.Stderr)
			}

			clitest.WantContains(t, "stderr", res.Stderr, test.Want...)

			if test.Name == "a commit" {
				clitest.WantContains(t, "stderr", res.Stderr, alphaID, "Coordinate with the holder or ask the user")
			}

			if after := r.Refs(test.Unchanged...); strings.Join(after, " ") != strings.Join(before, " ") {
				t.Errorf("refs %v moved from %v to %v", test.Unchanged, before, after)
			}
		})
	}
}

func TestAFinishedRebaseIsRefusedAtItsFinalBranchUpdate(t *testing.T) {
	r, _, beta, _, betaID := clitest.NewPairedRig(t)

	r.Must(r.User(`cd "$REPO"
git checkout -q -b feat main
echo f >> docs/b.txt
git commit -qam f
git checkout -q main
echo m >> README
git commit -qam m`))

	tip := r.Refs("feat")[0]

	r.Must(r.User(`cat > "$SCRATCH/seq.sh" <<'EOF'
printf 'pick %s\nexec sh "$SCRATCH/wait.sh"\n' "$(git rev-parse feat)" > "$1"
EOF
cat > "$SCRATCH/wait.sh" <<'EOF'
touch "$SCRATCH/ready"
while [ ! -f "$SCRATCH/go" ]; do sleep 0.05; done
EOF`))

	results := make(chan clitest.ShellResult, 1)

	go func() {
		results <- beta.Run(`git checkout -q feat
GIT_SEQUENCE_EDITOR="sh $SCRATCH/seq.sh" git rebase -i main`)
	}()

	clitest.WaitForFile(t, filepath.Join(r.Scratch, "ready"))

	// Every replayed commit passed, since docs is beta's. Now the user breaks beta's lease, so only
	// the final branch update is left to judge.
	r.Must(r.User(`nit break --force ` + betaID + `; touch "$SCRATCH/go"`))

	res := <-results
	if res.Status == 0 {
		t.Fatalf("the rebase finished\nstdout: %s\nstderr: %s", res.Stdout, res.Stderr)
	}

	clitest.WantContains(t, "stderr", res.Stderr, "git refused to update refs/heads/feat", "fence mark", "Report this to the user")

	if got := r.Refs("feat")[0]; got != tip {
		t.Errorf("feat moved from %s to %s", tip, got)
	}

	if _, err := os.Stat(filepath.Join(r.Repo, ".git", "rebase-merge")); err != nil {
		t.Errorf("the rebase is not left in progress: %v", err)
	}
}

func TestAPinnedSalvageCommitLandedOnABranchIsStillChecked(t *testing.T) {
	r, _, beta, _, _ := clitest.NewPairedRig(t)

	// Some git versions put HEAD in the transaction beside the branch, so the refusal can carry
	// one salvage hint per ref. They all name the same commit, and one pin is enough here.
	res := beta.Run(`echo x >> src/a.txt
git commit -qam c 2> "$SCRATCH/err" && exit 90
cmd=$(sed -n 's/.*run: \(git update-ref refs\/nitipan\/salvage\/[A-Z0-9]* [0-9a-f]*\).*/\1/p' "$SCRATCH/err" | head -n 1)
test -n "$cmd" || { cat "$SCRATCH/err"; exit 91; }
$cmd || exit 92
set -- $cmd
git branch landed "$4"`)

	if res.Status == 0 || res.Status >= 90 && res.Status <= 92 {
		t.Fatalf("status %d\nstdout: %s\nstderr: %s", res.Status, res.Stdout, res.Stderr)
	}

	clitest.WantContains(t, "stderr", res.Stderr, "git refused to update refs/heads/landed", "src/a.txt")

	if got := r.Refs("landed")[0]; got != "none" {
		t.Errorf("landed holds %s", got)
	}

	pinned := r.Must(r.User(`cd "$REPO"; git for-each-ref refs/nitipan/salvage`)).Stdout
	if !strings.Contains(pinned, "refs/nitipan/salvage/") {
		t.Errorf("the pin did not land: %q", pinned)
	}
}

type passTest struct {
	Name  string
	Setup string
	Run   string
}

const upstreamSetup = `cd "$REPO"
git init -q --bare -b main "$ROOT/origin.git"
git remote add origin "$ROOT/origin.git"
git push -q origin main
git fetch -q origin
git branch -q --set-upstream-to=origin/main main
git clone -q "$ROOT/origin.git" "$ROOT/up"
cd "$ROOT/up"
echo u >> src/a.txt
git commit -qam upstream
git push -q origin main
`

var passTests = []passTest{
	{Name: "a commit on beta's own keys", Run: `echo x >> docs/b.txt; git commit -qam c`},
	{Name: "a commit on paths no lease covers", Run: `echo x >> README; git commit -qam c`},
	{Name: "branches and tags that touch nothing", Run: `git branch feature; git tag t1; git branch -D feature`},
	{Name: "a checkout between branches", Run: `git checkout -q -b other; git checkout -q main; git branch -D other`},
	{
		Name: "gc and pack-refs over a branch whose commits touch another holder's keys",
		Setup: `cd "$REPO"
git checkout -q -b unique
echo u >> src/a.txt
git commit -qam u
git checkout -q main`,
		Run: `git pack-refs --all --prune; git gc -q; git rev-parse --verify -q unique`,
	},
	{Name: "a pull that brings in commits on another holder's keys", Setup: upstreamSetup, Run: `git pull -q --ff-only origin main`},
	{
		Name:  "a rebase onto upstream commits on another holder's keys",
		Setup: upstreamSetup,
		Run: `echo l >> docs/b.txt
git commit -qam local
git fetch -q origin
git rebase -q origin/main`,
	},
	{
		Name:  "a checkout of origin/main",
		Setup: upstreamSetup,
		Run:   `git fetch -q origin; git checkout -q origin/main; git checkout -q main`,
	},
}

func TestTheHookPassesWhatDoesNotCollide(t *testing.T) {
	r, _, beta, _, _ := clitest.NewPairedRig(t)
	r.Snapshot()

	for _, test := range passTests {
		t.Run(test.Name, func(t *testing.T) {
			r.Restore(t)

			if test.Setup != "" {
				r.Must(r.User(test.Setup))
			}

			res := beta.Run(test.Run)
			if res.Status != 0 {
				t.Fatalf("status %d\nstdout: %s\nstderr: %s", res.Status, res.Stdout, res.Stderr)
			}
		})
	}
}

func TestTheUsersOwnTerminalIsNeverRefused(t *testing.T) {
	r, _, _, _, _ := clitest.NewPairedRig(t)

	r.Must(r.User(`cd "$REPO"; echo x >> src/a.txt; git commit -qam c; git reset -q --hard HEAD~1`))
}

func TestARefusalNamesHowTheLeaseEndedAndNoCommand(t *testing.T) {
	r, alpha, _, alphaID, _ := clitest.NewPairedRig(t)

	r.Must(r.User(`nit break --force ` + alphaID))

	commit := `echo x >> src/a.txt; git commit -qam c`

	t.Run("with a fence mark", func(t *testing.T) {
		res := alpha.Run(commit)
		if res.Status == 0 {
			t.Fatal("alpha got through")
		}

		clitest.WantContains(t, "stderr", res.Stderr, "was broken by an anonymous process", "A fence mark still guards",
			"Report this to the user")
		clitest.WantAbsent(t, "stderr", res.Stderr, "nitipan acquire", "nitipan request", "nitipan break", "--force")
	})

	t.Run("with only the tombstone, as an older binary leaves it", func(t *testing.T) {
		r.Must(r.User(`rm "` + r.State + `"/marks/*.json`))

		res := alpha.Run(`git checkout -q -- .; ` + commit)
		if res.Status == 0 {
			t.Fatal("alpha got through")
		}

		clitest.WantContains(t, "stderr", res.Stderr, "was broken by an anonymous process", "Your lease no longer exists",
			"Report this to the user")
		clitest.WantAbsent(t, "stderr", res.Stderr, "fence mark", "nitipan acquire", "nitipan request", "nitipan break")
	})
}

func TestARefusedCommitPrintsAPinThatWorks(t *testing.T) {
	r, _, beta, _, _ := clitest.NewPairedRig(t)

	res := beta.Run(`echo x >> src/a.txt; git commit -qam c`)
	if res.Status == 0 {
		t.Fatal("beta got through")
	}

	match := regexp.MustCompile(`git update-ref (refs/nitipan/salvage/[A-Z0-9]+) ([0-9a-f]{40})`).FindStringSubmatch(res.Stderr)
	if match == nil {
		t.Fatalf("no pin command in %q", res.Stderr)
	}

	pinned := beta.Run(match[0])
	if pinned.Status != 0 {
		t.Fatalf("the pin failed: %s", pinned.Stderr)
	}

	got := r.Must(r.User(`cd "$REPO"; git rev-parse ` + match[1])).Stdout
	if strings.TrimSpace(got) != match[2] {
		t.Errorf("the pin holds %s, want %s", got, match[2])
	}

	if show := r.Must(r.User(`cd "$REPO"; git show --stat --format=%s ` + match[2])).Stdout; !strings.Contains(show, "src/a.txt") {
		t.Errorf("the pinned commit is not the refused one:\n%s", show)
	}
}

func TestARealDeleteOfALooseAndPackedBranchIsRefused(t *testing.T) {
	r, _, beta, _, _ := clitest.NewPairedRig(t)

	r.Must(r.User(`cd "$REPO"
git checkout -q -b unique
echo u >> src/a.txt
git commit -qam u
git checkout -q main
git pack-refs --all`))

	before := r.Refs("unique")

	res := beta.Run(`git branch -D unique`)
	if res.Status == 0 {
		t.Fatalf("beta deleted the branch\nstdout: %s\nstderr: %s", res.Stdout, res.Stderr)
	}

	clitest.WantContains(t, "stderr", res.Stderr, "git refused to update refs/heads/unique", "src/a.txt")

	if after := r.Refs("unique"); after[0] != before[0] {
		t.Errorf("unique moved from %v to %v", before, after)
	}
}

func TestTheHookCreatesNothingInTheStateDirectory(t *testing.T) {
	r := clitest.NewRig(t)
	gamma := r.Agent("gamma")

	res := gamma.Run(`echo x >> README; git commit -qam c`)
	if res.Status != 0 {
		t.Fatalf("status %d\nstdout: %s\nstderr: %s", res.Status, res.Stdout, res.Stderr)
	}

	if _, err := os.Stat(r.State); !os.IsNotExist(err) {
		t.Errorf("the hook created the state directory: %v", err)
	}
}
