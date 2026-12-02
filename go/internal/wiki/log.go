// Zonewiki's log: a line on stderr for what whoever runs Zonewiki should
// know (a start's warnings, a write or a mail that failed), "Zonewiki: " in
// front.

package wiki

import (
	"fmt"
	"os"
)

// Logf: a line of Zonewiki's log, on standard error, "Zonewiki: " in front.
// The log is the operator's: it may name what a person in the browser isn't
// shown (another user's page, the error behind a refusal).
func Logf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "Zonewiki: "+format+"\n", args...)
}
