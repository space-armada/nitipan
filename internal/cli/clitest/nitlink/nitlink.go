// Package nitlink holds the nit command as the end-to-end tests run it, and ties a test package's
// cache key to that command's code.
//
// The command differs from the real one in the environment it reads. The state directory and home come
// from the test, and a PID in the environment gives it the fake process table of the wide fixture, so
// it tells an agent from the user.
//
// The end-to-end tests run a nit command that clitest.NitBinary builds with a subprocess go build.
// Go's test cache cannot see that build, so it would serve a cached pass after the command's code
// changed. The cache key is the hash of the linked test binary. A blank import of the command's
// packages does not change that binary, because the linker drops code nothing reaches. Hold gives the
// linker a reference to Run, which is all the command runs. The command's code is then linked into the
// test binary, and an edit to it changes the key. The command is built from Run, so no list of
// dependencies can drift from it.
package nitlink

import (
	"os"
	"os/exec"
	"strconv"

	"github.com/space-armada/nitipan/internal/cli"
	"github.com/space-armada/nitipan/internal/cli/clitest"
	"github.com/space-armada/nitipan/internal/proc"
	"github.com/space-armada/nitipan/internal/proc/proctest"
	"github.com/space-armada/nitipan/internal/record"
)

// Held is what Hold stores. Nothing reads it. It is exported so the store stays a visible effect.
var Held any

// Hold links the nit command into the calling test binary. Call it from an init function in each test
// package that runs the command.
func Hold() {
	Held = Run
}

// Run is the nit command.
func Run() int {
	deps := cli.Deps{
		Stdout:   os.Stdout,
		Stderr:   os.Stderr,
		Stdin:    os.Stdin,
		Getenv:   os.Getenv,
		Procs:    proc.System(),
		StateDir: func() (string, error) { return os.Getenv(clitest.StateEnv), nil },
		LookPath: func(string) (string, error) { return "", exec.ErrNotFound },
	}

	if pid, err := strconv.Atoi(os.Getenv(clitest.AgentPIDEnv)); err == nil {
		id := os.Getenv(clitest.MachineEnv)
		self := os.Getpid()

		table := proctest.New(record.PlatformDarwin, self)
		table.Add(pid, proctest.Process{Start: clitest.StartOf(pid), PPID: 1, Name: "claude"})
		table.Add(pid+1, proctest.Process{Start: clitest.StartOf(pid + 1), PPID: pid, Name: "zsh"})
		table.Add(self, proctest.Process{Start: clitest.StartOf(self), PPID: pid + 1})
		table.Add(clitest.NodePID, proctest.Process{Start: clitest.StartOf(clitest.NodePID)})

		deps.Procs = table
		deps.User = func() (string, error) { return clitest.Tester, nil }
		deps.Machine = func() (record.Machine, error) { return record.Machine{Host: "host-" + id, ID: id}, nil }
	}

	if home := os.Getenv(clitest.HomeEnv); home != "" {
		deps.UserHome = func() (string, error) { return home, nil }
	}

	return cli.Execute(deps, os.Args[1:])
}
