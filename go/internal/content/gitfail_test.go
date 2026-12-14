package content

import (
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
)

// A write to many pages that can't learn which of them hold text not in
// git yet is refused: its commit would take their text as its author's.
func TestPendingPagesGitCantNameRefuseTheWrite(t *testing.T) {
	storeOnDiskOnlyA(t, "git status failing: only git has it")
	cn := testContent(t, nil)
	cn.Cfg.Caps.History = true
	if err := cn.GitSetup(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(cn.Cfg.Data, "p.md")
	writeTestPage(t, cn, "p.md")
	failingGit(t, "status")
	var err error
	said := stderrOf(t, func() { _, err = cn.KeepPendingPages([]string{path}, "p") })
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
	storeOnDiskOnlyA(t, "git status failing: only git has it")
	cn := testContent(t, nil)
	cn.Cfg.Caps.History = true
	if err := cn.GitSetup(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(cn.Cfg.Data, "p.md")
	writeTestPage(t, cn, "p.md")
	failingGit(t, "status")
	var err error
	said := stderrOf(t, func() { _, err = cn.KeepPending(path, "p") })
	if err == nil || strings.Contains(err.Error(), "purpose") || !strings.Contains(said, "purpose") {
		t.Errorf("told %v, logged %q", err, said)
	}
}

// And a write that continues a page another user left a draft of, or
// that commits the drafts of the pages it writes first: their text would
// go into its commit as its author's.
func TestOthersDraftGitCantNameRefusesTheWrite(t *testing.T) {
	cn := testContent(t, nil)
	cn.Cfg.Caps.History = true
	if err := cn.GitSetup(); err != nil {
		t.Fatal(err)
	}
	withUsers(t, cn, "alice", "bob")
	path := filepath.Join(cn.Cfg.Data, "p.md")
	writeTestPage(t, cn, "p.md")
	cn.NoteDraft(path, "bob")
	failingGit(t, "status")
	if err := cn.CommitOthersDraft(access.AsUser("alice"), "p", path); err == nil {
		t.Error("a draft git couldn't say is pending: written on")
	}
	cn.NoteDraft(path, "alice")
	if err := cn.CommitOthersDrafts(access.AsUser("bob"), nil); err == nil {
		t.Error("drafts git couldn't say are pending: written on")
	}
}

// What reads a page's history on the side, and finds git failing, says
// so in Zonewiki's log and tells nothing it doesn't know: no other author.
// News's half, no changes since a watcher looked, is news's test of the
// same name.
func TestAHistoryGitCantGiveIsLogged(t *testing.T) {
	storeOnDiskOnlyA(t, "git log failing: only git has it")
	cn := testContent(t, nil)
	cn.Cfg.Caps.History = true
	if err := cn.GitSetup(); err != nil {
		t.Fatal(err)
	}
	withUsers(t, cn, "alice", "bob")
	path := filepath.Join(cn.Cfg.Data, "p.md")
	writeTestPage(t, cn, "p.md")
	storeCommitA(t, cn, "bob", "Add p", path)
	failingGit(t, "log")
	var author string
	said := stderrOf(t, func() { author = cn.OtherAuthor(path, "alice") })
	if author != "" {
		t.Errorf("told: author %q", author)
	}
	if strings.Count(said, "failing on purpose") != 1 || strings.Contains(said, "bob") {
		t.Errorf("logged: %q", said)
	}
}
