package clitest

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"testing"

	"github.com/space-armada/nitipan/internal/record"
)

const (
	// StateEnv, HomeEnv, AgentPIDEnv, and MachineEnv configure the nitipan binary that NitBinary builds.
	// StateEnv is the state directory and HomeEnv the user's home. AgentPIDEnv makes the binary see the
	// process table of the wide fixture: an agent at this PID, its shell above the binary, and the
	// fixture's node. MachineEnv names the machine the fixture gave that agent. The wide fixture's agents
	// are not real processes, so a hook that runs as a real process needs this table to be told apart
	// from the user.
	StateEnv    = "NITIPAN_TEST_AS_STATE"
	HomeEnv     = "NITIPAN_TEST_AS_HOME"
	AgentPIDEnv = "NITIPAN_TEST_AS_AGENT_PID"
	MachineEnv  = "NITIPAN_TEST_AS_MACHINE"

	// NodePID is the PID of the wide fixture's node, and Tester is the user it runs as.
	NodePID = 9000
	Tester  = "tester"

	nitPackage = "github.com/space-armada/nitipan/internal/cli/clitest/nit"
)

// StartOf is the start time that the fake process tables give a process.
func StartOf(pid int) record.ProcessStart {
	return record.ProcessStart{Platform: record.PlatformDarwin, Sec: int64(pid)}
}

// WantContains reports each of subs that got lacks.
func WantContains(t *testing.T, what, got string, subs ...string) {
	t.Helper()

	for _, sub := range subs {
		if !strings.Contains(got, sub) {
			t.Errorf("%s %q does not contain %q", what, got, sub)
		}
	}
}

// WantAbsent reports each of subs that got holds.
func WantAbsent(t *testing.T, what, got string, subs ...string) {
	t.Helper()

	for _, sub := range subs {
		if strings.Contains(got, sub) {
			t.Errorf("%s %q contains %q", what, got, sub)
		}
	}
}

var nit struct {
	once sync.Once
	path string
	err  error
}

// NitBinary builds the nitipan command for the tests, once per test binary, and returns its path. The
// command runs the real entry point with the fake process table that the environment describes. It is
// built with the race detector when the test binary was, so a rig test keeps the checking it had when
// the test binary acted as nitipan.
//
// The build goes to a fixed path in the user's cache directory, one file for each of the two race
// settings, so that no run leaves a stray copy behind however it ends. Each build writes to a file of
// its own and renames it over the fixed path. Packages that build at the same time never see a partial
// binary, and a process that already runs the old file keeps it.
func NitBinary(t *testing.T) string {
	t.Helper()

	nit.once.Do(func() { nit.path, nit.err = buildNit() })

	if nit.err != nil {
		t.Fatal(nit.err)
	}

	return nit.path
}

func buildNit() (string, error) {
	cache, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("finding the cache directory: %w", err)
	}

	dir := filepath.Join(cache, "nitipan-clitest")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", fmt.Errorf("creating %s: %w", dir, err)
	}

	name, args := "nit", []string{"build"}
	if raceEnabled() {
		name, args = "nit-race", append(args, "-race")
	}

	tmp, err := os.CreateTemp(dir, name+"-build-")
	if err != nil {
		return "", fmt.Errorf("creating a build file: %w", err)
	}

	_ = tmp.Close()

	defer func() { _ = os.Remove(tmp.Name()) }()

	out, err := exec.Command("go", append(args, "-o", tmp.Name(), nitPackage)...).CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("building the nitipan test command: %w\n%s", err, out)
	}

	path := filepath.Join(dir, name)
	if err := os.Rename(tmp.Name(), path); err != nil {
		return "", fmt.Errorf("installing the nitipan test command: %w", err)
	}

	return path, nil
}

func raceEnabled() bool {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return false
	}

	for _, s := range info.Settings {
		if s.Key == "-race" {
			return s.Value == "true"
		}
	}

	return false
}
