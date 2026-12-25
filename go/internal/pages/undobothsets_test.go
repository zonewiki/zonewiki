package pages

import (
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/history"
	"zonewiki/internal/refusal"
	"zonewiki/internal/storage"
)

// An undo judges every file it writes under the settings its request was
// let in under and those in effect, also where a change comes between what
// it shows and what it writes: bob, lowered to reading dev or raised from
// it meanwhile, undoes nothing in that request; raised, he does in his next.
func TestAnUndoIsJudgedUnderBothSettings(t *testing.T) {
	const reads, writes = "members = alice:owns, bob:reads\n", "members = alice:owns, bob:writes\n"
	for name, c := range map[string]struct {
		before, after string
		next          bool
	}{"lowered": {writes, reads, false}, "raised": {reads, writes, true}} {
		t.Run(name, func(t *testing.T) {
			pg, _, devHead := historyByRelPages(t)
			accesstest.Users(t, pg.Access, "alice", "bob")
			accesstest.WriteSpace(t, pg.Access, "dev", c.before)
			versions := []storage.VersionAt{{Store: "dev", ID: storage.Version(devHead)}}
			window := func(key storage.StoreKey) history.RecentCommits {
				return pg.RecentCommits([]storage.StoreKey{key})
			}
			bob := access.AsUser("bob")
			bob.Since = pg.Settings()
			swapped := false
			_, err := pg.undoAskedOf(bob, versions, func(key storage.StoreKey) history.RecentCommits {
				accesstest.WriteSpace(t, pg.Access, "dev", c.after) // seen already, its files' writes not yet asked
				swapped = true
				return window(key)
			})
			if r, ok := refusal.RefusalOf(err); !swapped || !ok || r.Kind != refusal.RefusedReadOnly {
				t.Errorf("across the change (%v): %v; want refused as only read", swapped, err)
			}
			bob.Since = pg.Settings()
			if _, err := pg.undoAskedOf(bob, versions, window); (err == nil) != c.next {
				t.Errorf("his next request: %v", err)
			}
		})
	}
}
