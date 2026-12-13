package web

import (
	"os/exec"
	"path/filepath"
	"testing"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// Changes says an undo was done only when the newest change is the
// reader's as Zonewiki wrote it, alice <alice@zone>: not a commit made by
// hand as "alice <other@x>".
func TestUndoneOnTopIsOnlyZonewikisCommitForTheReader(t *testing.T) {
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
	path := filepath.Join(wk.Cfg.Data, "p.md")
	top := func() (wiki.LogEntry, string) {
		t.Helper()
		entries, err := wk.WikiChanges(rq.User, wiki.ChangesOf{}, 1)
		if err != nil || len(entries) == 0 {
			t.Fatal(entries, err)
		}
		return entries[0], entries[0].Sha
	}
	wikitest.WritePage(t, wk, "p.md")
	if err := wikitest.LandFiles(wk, "alice", "Add p", path); err != nil {
		t.Fatal(err)
	}
	if e, sha := top(); !sv.undoneOnTop(rq, e, sha) {
		t.Errorf("alice's own commit through Zonewiki isn't hers: %+v", e)
	}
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
