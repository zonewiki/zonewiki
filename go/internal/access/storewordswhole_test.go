package access

import (
	"testing"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// On a wiki kept whole on a space's paths (SQLite's: its one store ""),
// a commit message's words of a store are shown to who sees them, as on
// a store per space, and hidden from who doesn't: never hidden from
// everyone because no store but "" is the wiki's.
func TestOnSQLiteStoreWordsShownToWhoSeesThem(t *testing.T) {
	if !storetest.KeptWhole() {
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
		{AsUser("bob"), "Move a group's page"},
	} {
		if got := ac.HideCommitNames(c.who, v, msg, nil); got != c.want {
			t.Errorf("%s: %q, want %q", c.who.Name, got, c.want)
		}
	}
}

// There the stores are always told, so a URL is judged by the place it
// names: one of dev's or of alice's private space is hidden from who
// doesn't see it, one from outside the wiki read as written.
func TestOnSQLiteURLsAreJudgedByTheirPlace(t *testing.T) {
	if !storetest.KeptWhole() {
		t.Skip("a wiki kept whole on a space's paths is SQLite's (-tags sqlitestore)")
	}
	ac := spacesWiki(t)
	writeSpace(t, ac, "~alice/journal", "title = Journal\n")
	for src, hidden := range map[string]string{
		"https://h/dev/plan":                "https://a group's page",
		"https://h/~/alice/journal/x":       "https://a private page",
		"https://en.wikipedia.org/wiki/Foo": "https://en.wikipedia.org/wiki/Foo",
	} {
		for who, want := range map[string]string{"alice": src, "bob": hidden, store.Visitor: hidden} {
			if got := ac.HideSourceNames(AsUser(who), storage.VersionAt{}, src); got != want {
				t.Errorf("%s: %q: %q, want %q", who, src, got, want)
			}
		}
	}
}

// There a message is kept as it was typed: an odd name of a page of dev
// is whole to who sees dev, and ends the message to who doesn't.
func TestOddNameOnSQLiteReadPerReader(t *testing.T) {
	if !storetest.KeptWhole() {
		t.Skip("a wiki kept whole on a space's paths is SQLite's (-tags sqlitestore)")
	}
	ac := spacesWiki(t)
	msg := "Append to main/plans: Taken from dev/Plan (wombat) (MCP)"
	for who, want := range map[string]string{"alice": msg, "bob": "Append to main/plans: Taken from a group's page"} {
		if got := ac.HideCommitNames(AsUser(who), storage.VersionAt{}, msg, nil, "main/plans.md"); got != want {
			t.Errorf("%s: %q, want %q", who, got, want)
		}
	}
}
