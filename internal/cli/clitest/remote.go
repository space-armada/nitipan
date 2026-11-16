package clitest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/space-armada/nitipan/internal/handoff"
	"github.com/space-armada/nitipan/internal/record"
	"github.com/space-armada/nitipan/internal/repoid"
	"github.com/space-armada/nitipan/internal/state"
)

// The rig has no node and no broker, so the broker lease an agent holds is planted as a sidecar, the
// file the node would have written when the broker granted it. That is enough for everything that does
// not ask the broker.

// RemoteSetup gives the rig a bare remote named origin that holds main.
const RemoteSetup = `cd "$REPO"
git init -q --bare -b main "$ROOT/origin.git"
git remote add origin "$ROOT/origin.git"
git push -q origin main
git fetch -q origin
`

// RootSHA is the root commit of the rig's repository.
func (r *Rig) RootSHA() string {
	r.t.Helper()

	return strings.TrimSpace(r.Must(r.User(`cd "$REPO"; git rev-list --max-parents=0 HEAD`)).Stdout)
}

// PlantBrokerLease writes the sidecar of a broker lease that the agent holds over src, with the token the
// broker would have issued. The agent must have claimed a machine lease already.
func (r *Rig) PlantBrokerLease(machineLease string, token uint64) {
	r.t.Helper()

	data, err := os.ReadFile(filepath.Join(r.State, state.LeasesDir, machineLease+".json"))
	if err != nil {
		r.t.Fatal(err)
	}

	rec, err := record.Decode(data)
	if err != nil {
		r.t.Fatal(err)
	}

	dir, err := state.Open(r.State, state.Options{})
	if err != nil {
		r.t.Fatal(err)
	}

	l, err := dir.Lock()
	if err != nil {
		r.t.Fatal(err)
	}

	defer func() { _ = l.Unlock() }()

	sc := handoff.Sidecar{
		ID: state.NewID(), Reach: "user", Anchor: handoff.Anchor{ID: machineLease},
		Entries: []repoid.Name{repoid.New([]string{r.RootSHA()}, "src", false, false)},
		Holder:  rec.Envelope, CreatedAt: time.Now(), Token: token,
	}

	if err := handoff.WriteSidecar(l, sc); err != nil {
		r.t.Fatal(err)
	}
}

func (r *Rig) FenceRefs() string {
	r.t.Helper()

	return strings.TrimSpace(r.Must(r.User(`git ls-remote "$ROOT/origin.git" 'refs/nitipan/fence/*'`)).Stdout)
}

func (r *Rig) FenceName(path string) string {
	return "refs/nitipan/fence/" + r.RootSHA() + "/" + path
}

func (a *AgentShell) Must(t *testing.T, body string) {
	t.Helper()

	a.r.Must(a.Run(body))
}

// PlantFence writes a fence commit straight onto the remote, as another nitipan version would have.
func (r *Rig) PlantFence(path, object string) string {
	r.t.Helper()

	ref := r.FenceName(path)

	r.Must(r.User(`cd "$ROOT/origin.git"
blob=$(printf '%s\n' '` + object + `' | git hash-object -w --stdin)
tree=$(printf '100644 blob %s\tfence.json\n' "$blob" | git mktree)
commit=$(GIT_AUTHOR_NAME=x GIT_AUTHOR_EMAIL=x@invalid GIT_COMMITTER_NAME=x GIT_COMMITTER_EMAIL=x@invalid git commit-tree "$tree" -m planted)
git update-ref ` + ref + ` "$commit"`))

	return strings.TrimSpace(r.Must(r.User(`git --git-dir "$ROOT/origin.git" rev-parse ` + ref)).Stdout)
}

// RemoteHook installs a hook in the bare remote.
func (r *Rig) RemoteHook(name, body string) {
	r.t.Helper()

	path := filepath.Join(r.Root, "origin.git", "hooks", name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		r.t.Fatal(err)
	}
}
