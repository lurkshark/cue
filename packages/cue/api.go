// Package cue is the retained command boundary for the executable and Fireweed.
package cue

import (
	"io"
	"net/http"
	"os"
	"time"

	"github.com/lurkshark/cue/packages/cue/internal/command"
)

// Run invokes one command with the process environment. Args exclude argv[0].
func Run(args []string, in io.Reader, out, errOut io.Writer) int {
	return RunWith(args, in, out, errOut, os.Getenv, time.Now, http.DefaultTransport)
}

// RunWith uses only the supplied environment, clock and HTTP transport.
// Provider evals supply fake credentials and a recording transport, never real network.
func RunWith(args []string, in io.Reader, out, errOut io.Writer, getenv func(string) string, now func() time.Time, transport http.RoundTripper) int {
	return command.Run(args, in, out, errOut, getenv, now, transport)
}
