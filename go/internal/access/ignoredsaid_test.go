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
// So is one refused for a file git was told not to look at.
// A moved task's upload is seen by who sees the task where it is, and the
// space it goes to.
func TestIgnoredSaidNamesOnlyAFileSeen(t *testing.T) {
	const theirs, own, dev = "~/bob/home/_tasks/tasks.json", "~/alice/home/n.md", "dev/_tasks/lists.json"
	const id = "0a1b2c3d-0000-4000-8000-0000000000c1"
	const upload, noTasks = "ops/_tasks/files/" + id + "/_assets/a.png", "ops/_tasks/files/0a1b2c3d-0000-4000-8000-0000000000c2/_assets/a.png"
	ac := testAccess(t, map[string]string{"main/a": "# A\n", "dev/d": "# D\n", "ops/o": "# O\n"})
	withGroups(t, ac, nil, "alice:dev,ops", "bob:ops", "carol", "dana:dev")
	putTestFile(t, ac, "dev/_tasks/tasks.json", `[{"id":"`+id+`","title":"Water","created_at":"2026-01-01T00:00:00Z"}]`)
	for _, c := range []struct {
		user string
		rels []string
		name string // "": none
	}{
		{"alice", []string{theirs, own, dev}, own},
		{"alice", []string{dev}, dev},
		{"alice", []string{theirs}, ""},
		{"carol", []string{theirs, own, dev}, ""},
		{"alice", []string{theirs, upload}, upload},
		{"alice", []string{noTasks}, ""},
		{"bob", []string{upload}, ""},  // not in the space the task is in
		{"dana", []string{upload}, ""}, // not in the one it goes to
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
	for user, named := range map[string]bool{"alice": true, "carol": false} { // of a file git was told not to look at
		untracked := ac.IgnoredSaid(AsUser(user), &store.MarkedError{Rel: dev, Untracked: true})
		if !errors.Is(untracked, ErrIgnored) || strings.Contains(untracked.Error(), dev) != named || !strings.Contains(untracked.Error(), "git keeps nothing of") {
			t.Errorf("%s, a file git holds nothing of: %v; want it named: %v", user, untracked, named)
		}
		err := ac.IgnoredSaid(AsUser(user), fmt.Errorf("a landing: %w", &store.MarkedError{Rel: dev}))
		if re, ok := refusal.RefusalOf(err); !ok || re.Kind != refusal.RefusedConflict || !errors.Is(err, ErrIgnored) ||
			strings.Contains(err.Error(), dev) != named || strings.Contains(err.Error(), "you can't see") == named {
			t.Errorf("%s, a marked file: %v; want it named: %v", user, err, named)
		}
	}
	putTestFile(t, ac, "dev/_tasks/tasks.json", "{")
	ac.TaskFiles.ForgetParsed()
	if err := ac.IgnoredSaid(AsUser("alice"), &store.IgnoredError{Rels: []string{upload}}); !strings.Contains(err.Error(), "you can't see") {
		t.Errorf("dev's tasks can't be read: %q, want no name", err)
	}
	if other := errors.New("other"); ac.IgnoredSaid(AsUser("alice"), other) != other || ac.IgnoredSaid(AsUser("alice"), nil) != nil {
		t.Error("another error isn't answered as it is")
	}
}
