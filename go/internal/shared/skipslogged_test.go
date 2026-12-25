// The log of the entries a listing of the pages skipped (logSkipped,
// pagereads.go), which a Shared keeps for the process.

package shared

import (
	"fmt"
	"strings"
	"testing"
	"zonewiki/internal/plaintest"
)

// The log names the first maxSkipsLogged skipped entries of a run and no
// more: a wiki full of sockets doesn't grow what is remembered without end
// (review B4.3a2 r1 L4).
func TestPageThereSkipsLoggedAreCapped(t *testing.T) {
	sh := &Shared{}
	var first []string
	for i := range maxSkipsLogged {
		first = append(first, fmt.Sprintf("s%d.md", i))
	}
	said := plaintest.StderrOf(t, func() { sh.logSkipped(first...) })
	over := plaintest.StderrOf(t, func() { sh.logSkipped("over.md") })
	if !strings.Contains(said, "s999.md") || over != "" || len(sh.skipsLogged.seen) != maxSkipsLogged {
		t.Errorf("logged %d bytes, then %q; %d remembered", len(said), over, len(sh.skipsLogged.seen))
	}
}
