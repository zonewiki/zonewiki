package access

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"zonewiki/internal/refusal"
	"zonewiki/internal/store"
)

// A change refused as git ignores files names the first of them its user sees;
// one who sees none is told there is one, and no name; any other error stays.
func TestIgnoredSaidNamesOnlyAFileSeen(t *testing.T) {
	const theirs, own, dev = "~/bob/home/_tasks/tasks.json", "~/alice/home/n.md", "dev/_tasks/lists.json"
	ac := testAccess(t, map[string]string{"main/a": "# A\n", "dev/d": "# D\n"})
	withGroups(t, ac, nil, "alice:dev", "bob", "carol")
	for _, c := range []struct {
		user string
		rels []string
		name string // "": none
	}{
		{"alice", []string{theirs, own, dev}, own},
		{"alice", []string{dev}, dev},
		{"alice", []string{theirs}, ""},
		{"carol", []string{theirs, own, dev}, ""},
	} {
		err := ac.IgnoredSaid(AsUser(c.user), fmt.Errorf("a landing: %w", &store.IgnoredError{Rels: c.rels}))
		if re, ok := refusal.RefusalOf(err); !ok || re.Kind != refusal.RefusedConflict {
			t.Errorf("%s, %q: %v, want a refusal", c.user, c.rels, err)
		}
		want := "“" + c.name + "”"
		if c.name == "" {
			want = "you can't see"
		}
		if !strings.Contains(err.Error(), want) {
			t.Errorf("%s, %q: %q, want %q in it", c.user, c.rels, err, want)
		}
		for _, rel := range c.rels {
			if rel != c.name && strings.Contains(err.Error(), rel) {
				t.Errorf("%s, %q: %q names %s", c.user, c.rels, err, rel)
			}
		}
	}
	if other := errors.New("other"); ac.IgnoredSaid(AsUser("alice"), other) != other || ac.IgnoredSaid(AsUser("alice"), nil) != nil {
		t.Error("another error isn't answered as it is")
	}
}
