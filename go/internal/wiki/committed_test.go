package wiki

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"

	"zonewiki/internal/history"
	"zonewiki/internal/people"
)

// A wiki NewWiki makes has its hook Committed: the call isn't nil-guarded
// (the store's landed), so a wiki without it would panic at its first commit
// rather than tell nobody of a mention or leave the task files' mark behind.
func TestCommittedIsSetByNewWiki(t *testing.T) {
	if NewWiki().Store.Committed == nil {
		t.Fatal("NewWiki left Committed nil")
	}
}

// committedWiki: a wiki with users alice, bob and carol, and a git
// repository without a commit yet (no HEAD).
func committedWiki(t *testing.T) *Wiki {
	t.Helper()
	user := func(name string) string {
		return "[user " + name + "]\npassword = " + people.HashPassword(name+"-pw") + "\n"
	}
	wk, _ := configWiki(t, user("alice")+user("bob")+user("carol"))
	wk.Store.Cfg.Caps.History = true
	if r := wk.Store.RunGit("init"); r.Code != 0 {
		t.Fatalf("git init: %s", r.Stderr)
	}
	wk.Store.SetCommitter()
	history.ExcludeState(wk.Store.Cfg.Data)
	return wk
}

// committedMentions: the pages that mention name (their watch file), and
// the mentions forgotten, for the next commit's.
func committedMentions(wk *Wiki, name string) map[string]shared.PageMention {
	got := wk.Shared.WatchesOf(name).Mentions
	wk.Shared.ChangeWatches(name, func(w *shared.Watched) bool { w.Mentions = nil; return true })
	return got
}

// A mention is told once, when a page gains it, through the hook Committed
// and the commit's exact parent: in the repository's first commit (no
// parent: nothing before), not again for an edit that keeps it or for a
// rename, and anew for a page that gains it later. Each commit is followed
// at once by another, from outside (as a post-commit hook can make), before
// the hook hears of it: HEAD then is no longer the commit, nor HEAD^ its
// parent.
func TestAMentionIsToldOnceWhenAPageGainsIt(t *testing.T) {
	t.Parallel()
	wk := committedWiki(t)
	committed := wk.Store.Committed
	wk.Store.Committed = func(c store.Commit) {
		if r := wk.Store.RunGit("commit", "--allow-empty", "-q", "-m", "From outside"); r.Code != 0 {
			t.Errorf("the commit from outside: %s", r.Stderr)
		}
		committed(c)
	}
	commit := func(message string, paths ...string) {
		t.Helper()
		if err := wk.Store.GitCommit("bob", message, paths...); err != nil {
			t.Fatal(err)
		}
	}
	commit("Save roadmap", writePageSaying(t, wk, "roadmap.md", "Ask @alice."))
	if m := committedMentions(wk, "alice"); len(m) != 1 || m["roadmap"].By != "bob" || m["roadmap"].Sha == "" {
		t.Fatalf("the first commit didn't tell alice once: %+v", m)
	}
	commit("Edit roadmap", writePageSaying(t, wk, "roadmap.md", "Ask @alice, soon."))
	if m := committedMentions(wk, "alice"); len(m) != 0 {
		t.Errorf("an edit that keeps the name told alice again: %+v", m)
	}
	old := filepath.Join(wk.Store.Cfg.Data, "roadmap.md")
	moved := writePageSaying(t, wk, "plan.md", "Ask @alice, soon.")
	if err := os.Remove(old); err != nil {
		t.Fatal(err)
	}
	commit("Rename roadmap", old, moved)
	if m := committedMentions(wk, "alice"); len(m) != 0 {
		t.Errorf("a rename told alice again: %+v", m)
	}
	commit("Save notes", writePageSaying(t, wk, "notes.md", "And @alice."))
	commit("Edit plan", writePageSaying(t, wk, "plan.md", "Ask @alice and @carol."))
	if m := committedMentions(wk, "alice"); len(m) != 1 || m["notes"].By != "bob" {
		t.Errorf("alice, named on a page anew: %+v", m)
	}
	if m := committedMentions(wk, "carol"); len(m) != 1 || m["plan"].By != "bob" {
		t.Errorf("carol, named on plan anew: %+v", m)
	}
}
