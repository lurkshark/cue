package main

import (
	"os"

	"github.com/lurkshark/cue/packages/cue"
)

func main() {
	status := cue.Run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr)
	os.Exit(status)
}
