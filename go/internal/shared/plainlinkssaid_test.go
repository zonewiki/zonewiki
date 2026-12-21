package shared

import (
	"fmt"
	"strings"
	"testing"

	saidpkg "zonewiki/internal/said"
)

// PlainLinksSaid shows up to eight links, A–Z by page and in each page's
// order, each cut after 60 characters, and counts the rest; with none it
// says nothing more. PlainLinksFacts holds every one.
func TestPlainLinksSaidShowsAFewFactsAll(t *testing.T) {
	var sh *Shared
	ask := saidpkg.Message("Move?").With()
	if got := sh.PlainLinksSaid(ask, "Team", 2, nil).String(); got != "Move?" {
		t.Errorf("none: %q", got)
	}
	long := "[[" + strings.Repeat("a", 70) + "]]"
	plain := map[string][]string{"b": {"[[b1]]", "[[b2]]"}, "a": {long}}
	if got, want := sh.PlainLinksSaid(ask, "Team", 1, plain).String(),
		"Move? Links on it to pages not everyone in Team sees become plain text or lead to no page: [["+strings.Repeat("a", 58)+"…, [[b1]], [[b2]]."; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	many := map[string][]string{}
	for i := range 11 {
		many[fmt.Sprintf("p%02d", i)] = []string{fmt.Sprintf("[[l%d]]", i)}
	}
	got := sh.PlainLinksSaid(ask, "Team", 11, many).String()
	if !strings.HasPrefix(got, "Move? Links on them") || !strings.HasSuffix(got, "[[l7]] and 3 more.") || strings.Contains(got, "[[l8]]") {
		t.Errorf("many: %q", got)
	}
	facts := sh.PlainLinksFacts(many)
	if strings.Count(facts, "\n") != 11 || !strings.HasPrefix(facts, "plain \"p00\" \"[[l0]]\"\n") {
		t.Errorf("facts %q", facts)
	}
}
