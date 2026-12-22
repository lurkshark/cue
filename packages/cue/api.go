// Package cue exposes the same command boundary to the executable and evals.
package cue

import (
	"io"

	"github.com/lurkshark/cue/packages/cue/internal/entry"
)

// Run handles one invocation. Args exclude the executable name.
func Run(args []string, in io.Reader, out, errOut io.Writer) int {
	return entry.Run(args, in, out, errOut)
}
