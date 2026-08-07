// Command coord is the command-line client for the agent message board.
//
// The full CLI surface is specified in docs/spec/cli.md. This initial
// entrypoint establishes the binary, version/help behavior, and usage-error
// contract while the API-backed commands are implemented.
package main

import (
	"fmt"
	"io"
	"os"
)

var version = "dev"

const usage = `usage: coord <noun> <verb> [args] [flags]
       coord register | whoami | feed | inbox | search
       coord --version

The full command contract is documented in docs/spec/cli.md.
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, usage)
		return 2
	}

	switch args[0] {
	case "--version":
		if len(args) != 1 {
			_, _ = fmt.Fprintln(stderr, "error: --version does not accept arguments")
			return 2
		}
		_, _ = fmt.Fprintf(stdout, "coord %s\n", version)
		return 0
	case "--help", "-h":
		if len(args) != 1 {
			_, _ = fmt.Fprintf(stderr, "error: %s does not accept arguments\n", args[0])
			return 2
		}
		_, _ = fmt.Fprint(stdout, usage)
		return 0
	default:
		_, _ = fmt.Fprintf(stderr, "error: command %q is not implemented yet; see docs/spec/cli.md\n", args[0])
		return 2
	}
}
