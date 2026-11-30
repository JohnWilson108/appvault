// Command appvault backs up and restores the configuration of Windows
// applications from a declarative, version-controllable vault.
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"

	"github.com/JohnWilson108/appvault/internal/cli"
)

func main() {
	if err := cli.Run(os.Args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return // `appvault pack -h` already printed usage
		}
		fmt.Fprintf(os.Stderr, "\n  error: %v\n", err)
		os.Exit(1)
	}
}
