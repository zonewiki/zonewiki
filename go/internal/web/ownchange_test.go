package web

import (
	"os/exec"
	"testing"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// Changes says an undo was done only when the newest change is the
// reader's as Zonewiki wrote it, alice <alice@zone>: not a commit made by
// hand as "alice <other@x>".
func TestUndoneOnTopIsOnlyZonewikisCommitForTheReader(t *testing.T) {
	wikitest.NotYetOnSQLite(t, "the SQLite store keeps no author's address (land.go writes email ''), so no version is a user's own (history.WrittenFor); owed b6-8b3h")
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk := wikitest.New(t, nil)
	wk.Cfg.Caps.History = true
	if err := wk.GitSetup(); err != nil {
		t.Fatal(err)
	}
	sv := web(wk)
	rq := &wiki.Req{User: wiki.AsUser("alice")}
	top := func() (wiki.LogEntry, string) {
		t.Helper()
		entries, err := wk.WikiChanges(rq.User, wiki.ChangesOf{}, 1)
		if err != nil || len(entries) == 0 {
			t.Fatal(entries, err)
		}
		return entries[0], entries[0].Sha
	}
	p := "# P\n"
	wikitest.LandTexts(t, wk, "alice", "Add p", map[string]*string{"p.md": &p})
	if e, sha := top(); !sv.undoneOnTop(rq, e, sha) {
		t.Errorf("alice's own commit through Zonewiki isn't hers: %+v", e)
	}
	wikitest.OnDiskOnly(t, "a commit made by hand with git")
	wikitest.WritePageNow(t, wk, "p", "# P\n\nby hand\n")
	byHand := exec.Command("git", "commit", "-q", "--author", "alice <other@x>", "-m", "by hand", "--", "p.md")
	byHand.Dir = wk.Cfg.Data
	if out, err := byHand.CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	if e, sha := top(); sv.undoneOnTop(rq, e, sha) {
		t.Errorf("a commit by hand as alice <other@x> is alice's own: %+v", e)
	}
}
