package command

import (
	"io"
	"net/http"
	"time"
)

// RunWithRates delegates to the baseline command until orders handle rate availability.
func RunWithRates(args []string, in io.Reader, out, errOut io.Writer, getenv func(string) string, now func() time.Time, transport http.RoundTripper, _ func(provider, model string) bool) int {
	return Run(args, in, out, errOut, getenv, now, transport)
}
