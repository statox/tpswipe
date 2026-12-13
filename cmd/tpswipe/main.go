// Command tpswipe runs shell commands on 3-finger touchpad swipes.
package main

import (
	"os"

	"tpswipe/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:], os.Stdout, os.Stderr))
}
