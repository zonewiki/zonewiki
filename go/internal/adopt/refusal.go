// The reasons an adopt refuses, as its checks return them.

package adopt

import "strings"

// Refusal: one reason an adopt refuses before it writes: Word, stable for
// a caller (name, head, git, ...), and the text that names what refuses.
type Refusal struct {
	Word, Text string
}

// Error: the refusal as the command prints it after "refused: ", its
// word first.
func (r Refusal) Error() string { return r.Word + ": " + r.Text }

// Refused: every reason a run refuses, in the order found; its error is
// one reason a line.
type Refused []Refusal

// Error: every refusal, one a line, as Refusal.Error says it.
func (rs Refused) Error() string {
	lines := make([]string, len(rs))
	for i, r := range rs {
		lines[i] = r.Error()
	}
	return strings.Join(lines, "\n")
}
