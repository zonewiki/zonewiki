package access

import (
	"testing"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// On a wiki kept whole on a space's paths (SQLite's: its one store ""),
// a commit message's words of a store are shown to who sees them, as on
// a store per space, and hidden from who doesn't: never hidden from
// everyone because no store but "" is the wiki's.
func TestOnSQLiteStoreWordsShownToWhoSeesThem(t *testing.T) {
	if store.OpenerInUse() == nil {
		t.Skip("a wiki kept whole on a space's paths is SQLite's (-tags sqlitestore)")
	}
	ac := spacesWiki(t)
	v := storage.VersionAt{}
	msg := "Move dev/plan and ~/alice/home/plan to main/notes"
	for _, c := range []struct {
		who  Asker
		want string
	}{
		{AsUser("alice"), msg},
		{AsUser("bob"), "Move a group's page and a private page to main/notes"},
	} {
		if got := ac.HideCommitNames(c.who, v, msg, nil); got != c.want {
			t.Errorf("%s: %q, want %q", c.who.Name, got, c.want)
		}
	}
}
