package wiki

import (
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
)

// What reads a page's history on the side, and finds git failing, says
// so in Zonewiki's log and tells nothing it doesn't know: no changes since
// a watcher looked (the row keeps the last change), no other author.
func TestAHistoryGitCantGiveIsLogged(t *testing.T) {
	wk := testWiki(t, nil)
	wk.Cfg.GitEnabled = true
	if err := wk.GitSetup(); err != nil {
		t.Fatal(err)
	}
	withUsers(t, wk, "alice", "bob")
	path := filepath.Join(wk.Cfg.Data, "p.md")
	writeTestPage(t, wk, "p.md")
	wk.GitCommit("bob", "Add p", path)
	failingGit(t, "log")
	var n int
	var by, base, author string
	said := stderrOf(t, func() {
		n, by, base = changesSince(Watched{}, wk, access.AsUser("alice"), "p")
		author = wk.OtherAuthor(path, "alice")
	})
	if n != 0 || by != "" || base != "" || author != "" {
		t.Errorf("told: %d %q %q, author %q", n, by, base, author)
	}
	if strings.Count(said, "couldn't give") != 2 || strings.Contains(said, "bob") {
		t.Errorf("logged: %q", said)
	}
}

// A write to many pages that can't learn which of them hold text not in
// git yet is refused: its commit would take their text as its author's.
func TestPendingPagesGitCantNameRefuseTheWrite(t *testing.T) {
	wk := testWiki(t, nil)
	wk.Cfg.GitEnabled = true
	if err := wk.GitSetup(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(wk.Cfg.Data, "p.md")
	writeTestPage(t, wk, "p.md")
	failingGit(t, "status")
	var err error
	said := stderrOf(t, func() { _, err = wk.KeepPendingPages([]string{path}, "p") })
	if err == nil {
		t.Fatal("kept nothing, said nothing")
	}
	// git status reads the whole wiki: what it says may name a file of a
	// space the writer isn't in (an assistant reads the error whole).
	if strings.Contains(err.Error(), "purpose") || !strings.Contains(said, "purpose") {
		t.Errorf("told %q, logged %q", err, said)
	}
}

// So is a write to one page: its commit would take what the page holds
// not in git yet as its author's.
func TestPendingPageGitCantNameRefusesTheWrite(t *testing.T) {
	wk := testWiki(t, nil)
	wk.Cfg.GitEnabled = true
	if err := wk.GitSetup(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(wk.Cfg.Data, "p.md")
	writeTestPage(t, wk, "p.md")
	failingGit(t, "status")
	var err error
	said := stderrOf(t, func() { _, err = wk.KeepPending(path, "p") })
	if err == nil || strings.Contains(err.Error(), "purpose") || !strings.Contains(said, "purpose") {
		t.Errorf("told %v, logged %q", err, said)
	}
}

// And a write that continues a page another user left a draft of, or
// that commits the drafts of the pages it writes first: their text would
// go into its commit as its author's.
func TestOthersDraftGitCantNameRefusesTheWrite(t *testing.T) {
	wk := testWiki(t, nil)
	wk.Cfg.GitEnabled = true
	if err := wk.GitSetup(); err != nil {
		t.Fatal(err)
	}
	withUsers(t, wk, "alice", "bob")
	path := filepath.Join(wk.Cfg.Data, "p.md")
	writeTestPage(t, wk, "p.md")
	wk.NoteDraft(path, "bob")
	failingGit(t, "status")
	if err := wk.CommitOthersDraft(access.AsUser("alice"), "p", path); err == nil {
		t.Error("a draft git couldn't say is pending: written on")
	}
	wk.NoteDraft(path, "alice")
	if err := wk.CommitOthersDrafts(access.AsUser("bob"), nil); err == nil {
		t.Error("drafts git couldn't say are pending: written on")
	}
}
