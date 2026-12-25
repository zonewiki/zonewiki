package pages

import (
	"context"
	"testing"

	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/people"
	"zonewiki/internal/refusal"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// A change to a guide is undone by who writes that guide: a made space's
// by its owner, not by a member who writes there, an admin among them, and
// to an admin outside the space it is no change at all.
func TestAGuidesChangeIsUndoneByWhoWritesIt(t *testing.T) {
	pg, _, _ := historyByRelPages(t)
	accesstest.Users(t, pg.Access, "alice", "bob", "carol", "dave")
	pg.Settings().Users["carol"].Role = people.RoleAdmin
	pg.Settings().Users["dave"].Role = people.RoleAdmin
	accesstest.WriteSpace(t, pg.Access, "dev", "members = alice:owns, bob:writes, carol:writes\n")
	text := "Short pages.\n"
	if _, err := pg.LandWrites(context.Background(), store.Landing{User: "alice", Message: "Write the guide",
		Writes: []storage.Write{{Rel: "dev/AGENTS.md", Text: &text}}}); err != nil {
		t.Fatal(err)
	}
	change := []storage.VersionAt{{Store: "dev", ID: storage.Version(historyByRelHead(t, pg, "dev"))}}
	if _, err := pg.UndoAsked(access.AsUser("alice"), change); err != nil {
		t.Errorf("alice, who owns dev: %v", err)
	}
	for user, sees := range map[string]bool{"bob": true, "carol": true, "dave": false} {
		want := refusal.RefusedNotFound
		if sees {
			want = refusal.RefusedReadOnly
		}
		_, err := pg.UndoAsked(access.AsUser(user), change)
		if r, ok := refusal.RefusalOf(err); !ok || r.Kind != want {
			t.Errorf("%s, who doesn't own dev: %v", user, err)
		}
	}
}
