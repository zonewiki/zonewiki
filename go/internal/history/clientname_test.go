package history

import (
	"strings"
	"testing"
)

// A client's name is shown on one line, at most ClientNameMost characters;
// none, or the name an MCP token's changes carry, is NoClientName.
func TestAClientsNameIsShownShortAndNeverAsAToken(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("é", ClientNameMost+5)
	if got := ClientName(long); got != strings.Repeat("é", ClientNameMost) {
		t.Errorf("a long name: %q", got)
	}
	for _, name := range []string{"", " \n\t", strings.ToLower(TokenVia)} {
		if got := ClientName(name); got != NoClientName {
			t.Errorf("%q: %q", name, got)
		}
	}
	if got := ClientName("My\nClient"); got != "My Client" {
		t.Errorf("two lines: %q", got)
	}
}
