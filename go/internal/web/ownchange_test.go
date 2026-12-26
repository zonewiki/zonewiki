package web

import (
	"os/exec"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// Changes says an undo was done only when the newest change is the
// reader's as Zonewiki wrote it, alice <alice@zone>: not a commit made by
// hand as "alice <other@x>", nor a version another co-wrote.
func TestUndoneOnTopIsOnlyZonewikisCommitForTheReader(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk := wikitest.New(t, nil)
	storetest.GitOn(t, wk.Store)
	sv := web(wk)
	rq := &shared.Req{User: access.AsUser("alice")}
	top := func() ([]wiki.LogEntry, string) {
		t.Helper()
		entries, err := wk.Content.WikiChanges(rq.User, wiki.ChangesOf{}, 1)
		if err != nil || len(entries) == 0 {
			t.Fatal(entries, err)
		}
		return entries, entries[0].Sha.String()
	}
	p := "# P\n"
	wikitest.LandTexts(t, wk, "alice", "Add p", map[string]*string{"main/p.md": &p})
	if e, sha := top(); len(sv.undoneOnTop(rq, e, sha)) == 0 {
		t.Errorf("alice's own commit through Zonewiki isn't hers: %+v", e)
	}
	ownChangeByHand(t, wk, "main/p.md", "# P\n\nby hand\n")
	if e, sha := top(); len(sv.undoneOnTop(rq, e, sha)) > 0 {
		t.Errorf("a commit by hand as alice <other@x> is alice's own: %+v", e)
	}
	q := "# P\n\nwith bob\n"
	wikitest.LandTexts(t, wk, "alice", "Update p\n\n"+storage.CoWriterTrailer("bob"), map[string]*string{"main/p.md": &q})
	if e, sha := top(); len(sv.undoneOnTop(rq, e, sha)) > 0 {
		t.Errorf("a version bob co-wrote is alice's own: %+v", e)
	}
}

// ownChangeSQLiteLand: where the wiki is kept in the SQLite store
// (ownchange_sqlite_test.go), text landed at rel in the wiki's folder data
// as a version by hand as "alice <other@x>"; nil on git.
var ownChangeSQLiteLand func(t *testing.T, data, rel, text string)

// ownChangeByHand: text committed at the wiki rel rel (main/x.md) by hand
// as "alice <other@x>": on git a commit in a terminal, in the repository
// of rel's space; on the SQLite store a version landed with that author
// and address (ownChangeSQLiteLand).
func ownChangeByHand(t *testing.T, wk *wiki.Wiki, rel, text string) {
	t.Helper()
	if ownChangeSQLiteLand != nil {
		ownChangeSQLiteLand(t, wk.Store.Cfg.Data, rel, text)
		return
	}
	wikitest.WritePageNow(t, wk, strings.TrimSuffix(rel, ".md"), text)
	key, inside, _ := strings.Cut(rel, "/")
	if r := storetest.GitIn(t, wk.Store, key, "commit", "-q", "--author", "alice <other@x>", "-m", "by hand", "--", inside); r.Code != 0 {
		t.Fatal(r.Code, r.Stderr)
	}
}
