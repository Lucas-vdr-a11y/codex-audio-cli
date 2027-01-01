package main

import (
	"os"

	"github.com/Lucas-vdr-a11y/codex-audio-cli/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:], os.Stdout, os.Stderr))
}
