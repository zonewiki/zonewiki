// Zonewiki's log: a line on stderr for what whoever runs Zonewiki should
// know (a start's warnings, a write or a mail that failed), "Zonewiki: " in
// front.

package wiki

import (
	"fmt"
	"os"
)

func Logf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "Zonewiki: "+format+"\n", args...)
}
