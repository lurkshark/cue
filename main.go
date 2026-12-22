package main

import (
	"os"

	"github.com/lurkshark/cue/packages/cue"
)

func main() { os.Exit(cue.Run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr)) }
