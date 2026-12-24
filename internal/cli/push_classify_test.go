package cli

import (
	"errors"
	"strings"
	"testing"

	"github.com/space-armada/nitipan/internal/cli/clitest"
	"github.com/space-armada/nitipan/internal/fenceref"
)

// The fence ref names below use this root so the unit tests read like real porcelain output.
const classifyFence = "refs/nitipan/fence/" + rootKey + "/src"

func porcelain(lines ...string) string {
	return "To origin\n" + strings.Join(lines, "\n") + "\nDone\n"
}

type classifyTest struct {
	Name   string
	Stdout string
	Stderr string

	// Moved is nil when the push carried no fence ref.
	Moved func() (bool, error)

	// Want is the sentinel the failure must be. WantRefused takes the place of a sentinel for a fence
	// refusal, and WantReason is the host's reason it must carry.
	Want        error
	WantRefused bool
	WantReason  string

	// WantMessage is text the failure's message must hold. It is empty when the message is not checked.
	WantMessage []string
}

func movedTo(moved bool, err error) func() (bool, error) {
	return func() (bool, error) { return moved, err }
}

var classifyTests = []classifyTest{
	{
		Name: "a fence ref refused with a reason of its own",
		Stdout: porcelain(
			"!\trefs/heads/main:refs/heads/main\t[remote rejected] (atomic push failure)",
			"!\t"+"refs/f:"+classifyFence+"\t[remote rejected] (hook declined)"),
		Moved:       movedTo(false, nil),
		WantRefused: true,
		WantReason:  "hook declined",
	},
	{
		Name: "every ref refused with the same reason of its own",
		Stdout: porcelain(
			"!\trefs/heads/main:refs/heads/main\t[remote rejected] (pre-receive hook declined)",
			"!\trefs/f:"+classifyFence+"\t[remote rejected] (pre-receive hook declined)"),
		Moved:       movedTo(false, nil),
		WantRefused: true,
		WantReason:  "pre-receive hook declined",
	},
	{
		Name: "an atomic push failure on the fence ref blames another ref",
		Stdout: porcelain(
			"!\trefs/heads/main:refs/heads/main\t[remote rejected] (hook declined)",
			"!\trefs/f:"+classifyFence+"\t[remote rejected] (atomic push failure)"),
		Moved: movedTo(false, nil),
	},
	{
		Name: "an atomic transaction failure lands on every ref",
		Stdout: porcelain(
			"!\trefs/heads/main:refs/heads/main\t[remote rejected] (atomic transaction failed)",
			"!\trefs/f:"+classifyFence+"\t[remote rejected] (atomic transaction failed)"),
		Moved: movedTo(false, nil),
	},
	{
		Name: "git's own client rejects the fence ref because the branch is behind",
		Stdout: porcelain(
			"!\trefs/heads/main:refs/heads/main\t[rejected] (non-fast-forward)",
			"!\trefs/f:"+classifyFence+"\t[rejected] (atomic push failed)"),
		Moved: movedTo(false, nil),
	},
	{
		Name: "the branch is the only ref refused with a reason of its own",
		Stdout: porcelain(
			"!\trefs/heads/main:refs/heads/main\t[remote rejected] (hook declined)",
			"*\trefs/f:"+classifyFence+"\t[new reference]"),
		Moved: movedTo(false, nil),
	},
	{
		Name:   "a remote without atomic push",
		Stderr: "fatal: the receiving end does not support --atomic push\nfatal: the remote end hung up unexpectedly\n",
		Moved:  movedTo(false, nil),
		Want:   errNoAtomic,
	},
	{
		Name:   "a network failure has no ref lines",
		Stderr: "fatal: Could not read from remote repository.\n",
		Moved:  movedTo(false, nil),
	},
	{
		Name: "a moved fence ref is a lost compare-and-swap whatever the host said",
		Stdout: porcelain(
			"!\trefs/f:" + classifyFence + "\t[remote rejected] (hook declined)"),
		Moved: movedTo(true, nil),
		Want:  errLostCAS,
	},
	{
		Name: "a remote that cannot be re-read is not a fence refusal",
		Stdout: porcelain(
			"!\trefs/f:" + classifyFence + "\t[remote rejected] (hook declined)"),
		Moved:       movedTo(false, errors.New("listing the refs of origin: unreachable")),
		WantMessage: []string{"could not be asked", "unreachable"},
	},
	{
		Name: "a push with no fence ref does not ask the remote",
		Stdout: porcelain(
			"!\trefs/heads/main:refs/heads/main\t[rejected] (non-fast-forward)"),
	},
	{
		Name:   "a ref line with too few fields",
		Stdout: "To origin\n!\trefs/f:" + classifyFence + "\nDone\n",
		Moved:  movedTo(false, nil),
	},
	{
		Name:   "a rejected line with no reason",
		Stdout: porcelain("!\trefs/f:" + classifyFence + "\t[remote rejected]"),
		Moved:  movedTo(false, nil),
	},
	{
		Name:   "an unknown flag",
		Stdout: porcelain("?\trefs/f:" + classifyFence + "\t[remote rejected] (hook declined)"),
		Moved:  movedTo(false, nil),
	},
	{
		Name: "a garbled line spoils a refusal that parses",
		Stdout: porcelain(
			"!\trefs/f:"+classifyFence+"\t[remote rejected] (hook declined)",
			"garbled\ttext"),
		Moved: movedTo(false, nil),
	},
	{
		Name:   "prose in place of porcelain",
		Stdout: "everything went wrong, and the fence is to blame\n",
		Moved:  movedTo(false, nil),
	},
}

// This proves the order and the evidence of the four rules without a remote. The shell tests below prove
// that the strings it reads are the ones git and receive-pack print.
func TestAFailedFencedPushIsClassifiedByTheFirstRuleThatMatches(t *testing.T) {
	for _, test := range classifyTests {
		t.Run(test.Name, func(t *testing.T) {
			got := classifyPushFailure(pushFailure{Remote: "origin", Stdout: test.Stdout, Stderr: test.Stderr, Moved: test.Moved})

			var refused *fenceRefusedError

			switch {
			case test.WantRefused:
				if !errors.As(got, &refused) || refused.Reason != test.WantReason || refused.Ref != classifyFence {
					t.Fatalf("classify = %v, want a fence refusal for %s with reason %q", got, classifyFence, test.WantReason)
				}
			case test.Want != nil:
				if !errors.Is(got, test.Want) {
					t.Fatalf("classify = %v, want %v", got, test.Want)
				}
			default:
				if errors.Is(got, errLostCAS) || errors.Is(got, errNoAtomic) || errors.As(got, &refused) {
					t.Fatalf("classify = %v, want rule 4 and no fallback", got)
				}

				for _, want := range test.WantMessage {
					if got == nil || !strings.Contains(got.Error(), want) {
						t.Fatalf("classify = %v, want a message holding %q", got, want)
					}
				}
			}
		})
	}
}

// Git words a ref it rejects before sending anything differently from receive-pack. The client says
// "[rejected]" and "atomic push failed" on the fence ref. Receive-pack says "[remote rejected]". The
// classifier needs the second form, so the first can never read as a host refusal.
func TestGitsOwnClientWordsACollateralRejectionAsLocalNotRemote(t *testing.T) {
	r := clitest.NewRig(t)
	r.Must(r.User(clitest.RemoteSetup))

	res := r.Must(r.User(`git clone -q "$ROOT/origin.git" "$SCRATCH/a"
git clone -q "$ROOT/origin.git" "$SCRATCH/b"
cd "$SCRATCH/b"
git commit -q --allow-empty -m b
git push -q origin main
cd "$SCRATCH/a"
git commit -q --allow-empty -m a
git update-ref refs/f HEAD
git push --porcelain --atomic origin main refs/f:` + fenceref.Namespace + `x/src || true
`))

	for _, want := range []string{
		"!\trefs/heads/main:refs/heads/main\t[rejected] (fetch first)",
		"!\trefs/f:" + fenceref.Namespace + "x/src\t[rejected] (atomic push failed)",
	} {
		if !strings.Contains(res.Stdout, want) {
			t.Errorf("git's porcelain lacks %q:\n%s", want, res.Stdout)
		}
	}

	if got := classifyPushFailure(pushFailure{Remote: "origin", Stdout: res.Stdout, Moved: movedTo(false, nil)}); got != nil {
		t.Errorf("classify = %v, want rule 4", got)
	}
}
