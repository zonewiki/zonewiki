package spaces

// Who may take a name on a wiki kept in the SQLite store (B6.8b1b): its
// history, not git's, says who had it.

import (
	"context"
	"testing"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// spacesSQLiteOpen: the SQLite store's opener for a test, set in the
// build with the tag sqlitestore alone (spacessqlite_sqlite_test.go);
// nil: the tests on it are skipped.
var spacesSQLiteOpen func(t testing.TB) func(db string, rules storage.NameRules, sync bool) (storage.Store, error)

// spacesOnSQLite: testSpaces on the SQLite store (storetest.OpenerInUse(), put
// back when the test ends), with what it can do (a history); skipped in
// a build without the tag. Not parallel: storetest.OpenerInUse() is the process's.
func spacesOnSQLite(t *testing.T) *spacesTestWiki {
	t.Helper()
	if spacesSQLiteOpen == nil {
		t.Skip("the SQLite store is in the build with the tag sqlitestore alone")
	}
	before := storetest.OpenerInUse()
	o := &store.Opener{Caps: storage.Caps{History: true}, Open: spacesSQLiteOpen(t)}
	storetest.UseStore(o)
	t.Cleanup(func() { storetest.UseStore(before) })
	wk := testSpaces(t, nil)
	wk.Cfg.Caps = o.Caps
	return wk
}

// spacesSQLiteLand: a version by user of rel with text (nil: rel removed).
func spacesSQLiteLand(t *testing.T, wk *spacesTestWiki, user, rel string, text *string) {
	t.Helper()
	l := store.Landing{User: user, Message: commitwords.Subject("Change " + rel), Writes: []storage.Write{{Rel: rel, Text: text}}}
	if text != nil {
		l.Expect = []storage.Expect{{Rel: rel}}
	}
	if _, err := wk.LandWrites(context.Background(), l); err != nil {
		t.Fatal(err)
	}
}

// On a SQLite wiki, a removed user's name and an ended space's are taken
// by what its history holds, as on git: carol's version (her page kept
// elsewhere), gina's she co-wrote, dave's private page, finn's private space's page and garden's page, all removed since.
// A stranger who signed up as carol or dave would read their past, and a
// new garden its old members'. erin, whom a message only tells of, is free.
func TestASQLiteWikiKeepsANameWithAPastTaken(t *testing.T) {
	wk := spacesOnSQLite(t)
	if wk.userNameHasHistory("carol") || wk.userNameHasHistory("dave") || wk.userNameHasHistory("finn") || wk.SpaceNameTaken("garden") {
		t.Fatal("taken before anything names them")
	}
	text := "# Notes\n"
	spacesSQLiteLand(t, wk, "carol", "main/ideas.md", &text)
	spacesSQLiteLand(t, wk, "", layouttest.Own("dave", "plan.md"), &text)
	spacesSQLiteLand(t, wk, "", layouttest.Own("dave", "plan.md"), nil)
	spacesSQLiteLand(t, wk, "", layouttest.Private("finn", "journal", "plan.md"), &text)
	spacesSQLiteLand(t, wk, "", layouttest.Private("finn", "journal", "plan.md"), nil)
	spacesSQLiteLand(t, wk, "", layouttest.Space("garden", "plan.md"), &text)
	spacesSQLiteLand(t, wk, "", layouttest.Space("garden", "plan.md"), nil)
	for _, message := range []string{"Save a\n\nCo-authored-by:   gina <gina@zone>", "Import erin <erin@zone>.zip\n\nSigned-off-by: erin <erin@zone>"} {
		l := store.Landing{User: "carol", Message: commitwords.Subject(message), Writes: []storage.Write{{Rel: "main/ideas.md", Text: &message}}}
		if _, err := wk.LandWrites(context.Background(), l); err != nil {
			t.Fatal(err)
		}
	}
	if !wk.userNameHasHistory("gina") {
		t.Error("gina co-wrote a version: her name is free to sign up with")
	}
	if !wk.userNameHasHistory("carol") {
		t.Error("carol's version: her name is free to sign up with")
	}
	if !wk.userNameHasHistory("dave") {
		t.Error("dave's private page's past: his name is free to sign up with")
	}
	if !wk.userNameHasHistory("finn") {
		t.Error("finn's private space's past: his name is free to sign up with")
	}
	if !wk.SpaceNameTaken("garden") {
		t.Error("garden's page's past: a new space may take its name")
	}
	if wk.userNameHasHistory("erin") || wk.SpaceNameTaken("loft") {
		t.Error("a name no version holds is taken")
	}
}
