// Command nit is the nitipan command as the end-to-end tests run it. It differs from the real command
// in the environment it reads. The state directory and home come from the test, and a PID in the
// environment gives it the fake process table of the wide fixture, so it tells an agent from the user.
package main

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

func main() {
	os.Exit(run())
}

func run() int {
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
