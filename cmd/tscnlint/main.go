// Command tscnlint checks Godot .tscn and .tres files for structural damage.
package main

import (
	"os"

	"github.com/mobiuscode-com/tscnlint/internal/cli"
)

func main() {
	os.Exit(cli.Main(os.Args[1:], os.Stdout, os.Stderr))
}
