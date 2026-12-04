// Command wr is the command line of Roomve Workspace.
package main

import (
	"os"

	"github.com/riftbane/roomve-cli/internal/cmd"
)

func main() {
	os.Exit(cmd.Execute())
}
