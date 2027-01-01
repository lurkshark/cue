package command

import (
	"io"
	"net/http"
	"time"
)

func RunWithMCPAudioLimit(args []string, in io.Reader, out, errOut io.Writer, getenv func(string) string, now func() time.Time, transport http.RoundTripper, _ int64) int {
	return Run(args, in, out, errOut, getenv, now, transport)
}
