// Package clitest holds the helpers that the nitipan command's end-to-end tests share. A Rig is a real
// repository with the real hook installed, driven by real shells. The commands the shells run reach
// a nitipan binary that NitBinary builds, so no test package needs a main of its own.
package clitest

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

const (
	shellPrelude = "nit() { \"$NITIPAN\" \"$@\"; }\n"
	shellTimeout = 2 * time.Minute
)

// ShellResult is how a script ended.
type ShellResult struct {
	Status int
	Stdout string
	Stderr string
}

// Rig is a repository with the hook installed and a state directory of its own.
type Rig struct {
	t       *testing.T
	Root    string
	Repo    string
	State   string
	Scratch string
	Home    string
	bin     string

	// snap holds the copy that restore puts back. It is empty until snapshot runs.
	snap string
}

// NewRig builds a repository with the hook installed, and skips the test when git is missing.
func NewRig(t *testing.T) *Rig {
	t.Helper()

	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}

	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	r := &Rig{
		t:       t,
		Root:    root,
		Repo:    filepath.Join(root, "repo"),
		State:   filepath.Join(root, "state"),
		Scratch: filepath.Join(root, "scratch"),
		Home:    filepath.Join(root, "home"),
		bin:     NitBinary(t),
	}

	for _, dir := range []string{r.Scratch, r.Home} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	r.Must(r.User(`
set -e
git init -q -b main "$REPO"
cd "$REPO"
mkdir src docs
echo a > src/a.txt
echo b > docs/b.txt
echo r > README
git add -A
git commit -qm base
nit setup git --install "$REPO" > /dev/null
`))

	return r
}

// Snapshot copies everything the rig holds except the scratch directory, so that restore can return it
// to this moment.
//
// It is for tests whose rows each need the same expensive setup and then change the repository, the
// remote, or the state directory.
//
// The agents are not copied. Their shells keep running, so their processes and the leases they hold in
// the snapshot stay a pair.
func (r *Rig) Snapshot() {
	r.t.Helper()

	r.snap = r.t.TempDir()

	for _, name := range r.restorable() {
		copyInto(r.t, filepath.Join(r.Root, name), r.snap)
	}
}

// Restore starts a row from the snapshot.
//
// Everything under the root is replaced by the snapshot, and the scratch directory is emptied. A row
// therefore sees nothing an earlier row did and leaves nothing for the next. Only the agent shells
// persist. They hold no per-row state, since each script they run is a fresh process, and none is
// running when a row starts.
//
// The rig is pointed at the row's own test, so that a failure is reported by the row.
func (r *Rig) Restore(t *testing.T) {
	t.Helper()

	r.t = t

	entries, err := os.ReadDir(r.Root)
	if err != nil {
		t.Fatal(err)
	}

	for _, e := range entries {
		if e.Name() == filepath.Base(r.Scratch) {
			continue
		}

		if err := os.RemoveAll(filepath.Join(r.Root, e.Name())); err != nil {
			t.Fatal(err)
		}
	}

	scratch, err := os.ReadDir(r.Scratch)
	if err != nil {
		t.Fatal(err)
	}

	for _, e := range scratch {
		if err := os.RemoveAll(filepath.Join(r.Scratch, e.Name())); err != nil {
			t.Fatal(err)
		}
	}

	snapped, err := os.ReadDir(r.snap)
	if err != nil {
		t.Fatal(err)
	}

	for _, e := range snapped {
		copyInto(t, filepath.Join(r.snap, e.Name()), r.Root)
	}
}

// restorable names what a snapshot keeps.
func (r *Rig) restorable() []string {
	r.t.Helper()

	entries, err := os.ReadDir(r.Root)
	if err != nil {
		r.t.Fatal(err)
	}

	var names []string

	for _, e := range entries {
		if e.Name() != filepath.Base(r.Scratch) {
			names = append(names, e.Name())
		}
	}

	return names
}

// copyInto copies src into the directory dst with cp -a, which keeps modes and times so that git sees
// no change in the working tree it copies.
func copyInto(t *testing.T, src, dst string) {
	t.Helper()

	out, err := exec.Command("cp", "-a", src, dst).CombinedOutput()
	if err != nil {
		t.Fatalf("cp -a %s %s: %v\n%s", src, dst, err, out)
	}
}

// env builds a shell's environment from nothing, so no agent variable of the machine running the
// tests leaks in.
func (r *Rig) env(extra ...string) []string {
	env := []string{
		"PATH=" + os.Getenv("PATH"),

		// A race-enabled program sleeps for a second when it exits with status 0, to catch races in
		// goroutines that are still running. These tests start the nitipan command many times, so the
		// sleeps add up. Zero skips them. Races before the exit are still reported. Races after it are not.
		//
		// Measured on Cloud Build on 2027-01-02, this saves about 1 minute of a 5.5-minute test phase,
		// from 336s to between 263s and 295s. e2e/githook went from about 110s to 11s, and e2e/push from
		// about 95s to 16s.
		//
		// If these tests become flakier, removing this line is on the table. Weigh how often a flake
		// forces another build against the minute that each build saves.
		"GORACE=atexit_sleep_ms=0",

		"HOME=" + r.Home,
		"ROOT=" + r.Root,
		"REPO=" + r.Repo,
		"SCRATCH=" + r.Scratch,
		"NITIPAN=" + r.bin,
		StateEnv + "=" + r.State,
		HomeEnv + "=" + r.Home,
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_NAME=t",
		"GIT_AUTHOR_EMAIL=t@example.com",
		"GIT_COMMITTER_NAME=t",
		"GIT_COMMITTER_EMAIL=t@example.com",
		"GIT_TERMINAL_PROMPT=0",
		"GIT_EDITOR=true",
		"GIT_CONFIG_COUNT=1",
		"GIT_CONFIG_KEY_0=protocol.file.allow",
		"GIT_CONFIG_VALUE_0=always",
	}

	return append(env, extra...)
}

func (r *Rig) script(name, body, cd string) string {
	r.t.Helper()

	file := filepath.Join(r.Scratch, name+".sh")
	if err := os.WriteFile(file, []byte(shellPrelude+"cd "+cd+"\n"+body), 0o755); err != nil {
		r.t.Fatal(err)
	}

	return file
}

var scriptSeq int

func nextSeq() int {
	scriptSeq++

	return scriptSeq
}

// User runs a script the way the user's own terminal would: no agent above it.
func (r *Rig) User(body string) ShellResult {
	r.t.Helper()

	file := r.script(fmt.Sprintf("user-%d", nextSeq()), body, `"$ROOT"`)

	cmd := exec.Command("sh", file)
	cmd.Env = r.env()

	var stdout, stderr strings.Builder

	cmd.Stdout, cmd.Stderr = &stdout, &stderr

	err := cmd.Run()
	res := ShellResult{Stdout: stdout.String(), Stderr: stderr.String()}

	if err != nil {
		exit, ok := err.(*exec.ExitError)
		if !ok {
			r.t.Fatalf("running a script: %v", err)
		}

		res.Status = exit.ExitCode()
	}

	return res
}

func (r *Rig) Must(res ShellResult) ShellResult {
	r.t.Helper()

	if res.Status != 0 {
		r.t.Fatalf("status %d\nstdout: %s\nstderr: %s", res.Status, res.Stdout, res.Stderr)
	}

	return res
}

// AgentShell is one agent session: a shell that exports its own PID as CLAUDE_PID and runs the
// scripts it is given, one at a time.
type AgentShell struct {
	r    *Rig
	name string
	cmd  *exec.Cmd
	in   io.WriteCloser
	out  *bufio.Reader
	pid  int
	mu   sync.Mutex
}

func (r *Rig) Agent(name string) *AgentShell {
	r.t.Helper()

	cmd := exec.Command("sh", "-c", `export CLAUDE_PID=$$; echo "pid $$"; while IFS= read -r line; do eval "$line"; done`)
	cmd.Env = r.env("CLAUDE_CODE_SESSION_ID=" + name)
	cmd.Dir = r.Root

	in, err := cmd.StdinPipe()
	if err != nil {
		r.t.Fatal(err)
	}

	out, err := cmd.StdoutPipe()
	if err != nil {
		r.t.Fatal(err)
	}

	if err := cmd.Start(); err != nil {
		r.t.Fatal(err)
	}

	a := &AgentShell{r: r, name: name, cmd: cmd, in: in, out: bufio.NewReader(out)}

	r.t.Cleanup(a.stop)

	line, err := a.out.ReadString('\n')
	if err != nil {
		r.t.Fatalf("starting agent %s: %v", name, err)
	}

	if a.pid, err = strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(line, "pid "))); err != nil {
		r.t.Fatalf("agent %s said %q", name, line)
	}

	return a
}

func (a *AgentShell) stop() {
	_ = a.in.Close()
	_ = a.cmd.Process.Kill()
	_ = a.cmd.Wait()
}

// Run runs a script under the agent, in the repository.
func (a *AgentShell) Run(body string) ShellResult {
	a.r.t.Helper()

	a.mu.Lock()
	defer a.mu.Unlock()

	file := a.r.script(fmt.Sprintf("%s-%d", a.name, nextSeq()), body, `"$REPO"`)
	outFile, errFile := file+".out", file+".err"

	fmt.Fprintf(a.in, "sh '%s' >'%s' 2>'%s'; echo \"done $?\"\n", file, outFile, errFile)

	done := make(chan string, 1)

	go func() {
		for {
			line, err := a.out.ReadString('\n')
			if err != nil {
				done <- "failed " + err.Error()

				return
			}

			if strings.HasPrefix(line, "done ") {
				done <- strings.TrimSpace(line)

				return
			}
		}
	}()

	var line string

	select {
	case line = <-done:
	case <-time.After(shellTimeout):
		a.r.t.Fatalf("agent %s did not finish %s", a.name, file)
	}

	status, err := strconv.Atoi(strings.TrimPrefix(line, "done "))
	if err != nil {
		a.r.t.Fatalf("agent %s: %s", a.name, line)
	}

	stdout, _ := os.ReadFile(outFile)
	stderr, _ := os.ReadFile(errFile)

	return ShellResult{Status: status, Stdout: string(stdout), Stderr: string(stderr)}
}

var leaseIDPattern = regexp.MustCompile(`[0-9A-HJKMNP-TV-Z]{26}`)

// Claim acquires a scope of the repository, or the whole checkout, and returns the lease ID.
func (a *AgentShell) Claim(scope string) string {
	a.r.t.Helper()

	cmd := `nit acquire --checkout "$REPO" --name ` + a.name
	if scope != "" {
		cmd += " --scope " + scope
	}

	res := a.r.Must(a.Run(cmd))

	id := leaseIDPattern.FindString(res.Stdout)
	if id == "" {
		a.r.t.Fatalf("acquire printed no lease ID:\n%s", res.Stdout)
	}

	return id
}

// Refs returns the commit each named ref holds, or "none".
func (r *Rig) Refs(names ...string) []string {
	r.t.Helper()

	var out []string

	for _, n := range names {
		res := r.User(`cd "$REPO"; git rev-parse --verify -q ` + n + ` || echo none`)
		out = append(out, strings.TrimSpace(res.Stdout))
	}

	return out
}

// NewPairedRig builds a rig with two agents, alpha holding src and beta holding docs.
func NewPairedRig(t *testing.T) (r *Rig, alpha, beta *AgentShell, alphaID, betaID string) {
	t.Helper()

	r = NewRig(t)
	alpha, beta = r.Agent("alpha"), r.Agent("beta")
	alphaID, betaID = alpha.Claim("src"), beta.Claim("docs")

	return r, alpha, beta, alphaID, betaID
}

// WaitForFile waits for a file to appear.
func WaitForFile(t *testing.T, path string) {
	t.Helper()

	deadline := time.Now().Add(shellTimeout)

	for time.Now().Before(deadline) {
		if _, err := os.Stat(path); err == nil {
			return
		}

		time.Sleep(20 * time.Millisecond)
	}

	t.Fatalf("%s never appeared", path)
}
