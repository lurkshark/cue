package command

import (
	"io"
	"net/http"
	"time"

	"github.com/lurkshark/cue/packages/cue/internal/entry"
)

func Run(args []string, in io.Reader, out, errOut io.Writer, getenv func(string) string, now func() time.Time, transport http.RoundTripper) int {
	return entry.Run(args, in, out, errOut, getenv, now, transport)
}
