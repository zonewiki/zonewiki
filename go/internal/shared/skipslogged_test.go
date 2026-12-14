// The log of the entries a listing of the pages skipped (logSkipped,
// pagereads.go), which a Shared keeps for the process.

package shared

import (
	"fmt"
	"io"
	"os"
	"strings"
	"testing"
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
	said := sharedStderrOf(t, func() { sh.logSkipped(first...) })
	over := sharedStderrOf(t, func() { sh.logSkipped("over.md") })
	if !strings.Contains(said, "s999.md") || over != "" || len(sh.skipsLogged.seen) != maxSkipsLogged {
		t.Errorf("logged %d bytes, then %q; %d remembered", len(said), over, len(sh.skipsLogged.seen))
	}
}

// sharedStderrOf: what f writes to the standard error, where the log goes.
func sharedStderrOf(t *testing.T, f func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	was := os.Stderr
	os.Stderr = w
	done := make(chan string)
	go func() {
		b, _ := io.ReadAll(r)
		done <- string(b)
	}()
	f()
	os.Stderr = was
	w.Close()
	return <-done
}
