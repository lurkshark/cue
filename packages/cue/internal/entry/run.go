package entry

import (
	"fmt"
	"io"
	"net/http"
	"time"
)

// Disposable stub for the first fail-first evals.
func Run(_ []string, _ io.Reader, _, errOut io.Writer, _ func(string) string, _ func() time.Time, _ http.RoundTripper) int {
	fmt.Fprintln(errOut, "Cue has no implemented changes yet.")
	return 2
}
