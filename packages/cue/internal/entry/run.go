package entry

import (
	"fmt"
	"io"
)

// Temporary Fireweed scaffold. Replace this stub in the implementation phase.
func Run(_ []string, _ io.Reader, _, errOut io.Writer) int {
	fmt.Fprintln(errOut, "Cue has no implemented changes yet.")
	return 2
}
