// Command nit is the nitipan command as the end-to-end tests run it. Its code is in nitlink.
package main

import (
	"os"

	"github.com/space-armada/nitipan/internal/cli/clitest/nitlink"
)

func main() {
	os.Exit(nitlink.Run())
}
