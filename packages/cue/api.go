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

// RunWithRates supplies a host's historical rate availability for orders.
// A nil callback uses Cue's built-in rates. A false result makes the rate for
// that provider and model unavailable. Cue still applies range checks and
// spending controls.
func RunWithRates(args []string, in io.Reader, out, errOut io.Writer, getenv func(string) string, now func() time.Time, transport http.RoundTripper, historicalRateAvailable func(provider, model string) bool) int {
	return command.RunWithRates(args, in, out, errOut, getenv, now, transport, historicalRateAvailable)
}

// RunWithMCPAudioLimit lets an embedding host lower the MCP attachment budget
// in decoded WAV bytes. A nonpositive limit uses the normal 10 MB cap.
func RunWithMCPAudioLimit(args []string, in io.Reader, out, errOut io.Writer, getenv func(string) string, now func() time.Time, transport http.RoundTripper, audioByteLimit int64) int {
	return command.RunWithMCPAudioLimit(args, in, out, errOut, getenv, now, transport, audioByteLimit)
}
