package content

// The shared draft's version names its writers, on either store: the
// tests name SQLite so the tagged run (-run SQLite) takes them too.
// Pages' joins_test.go has the joins themselves, on git.

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
)

// joinsSave: user's auto-save (commit false) or Done (true) of text to
// slug from an editor that loaded the page as it is now (its hash
// checked: the save rests on the text).
func joinsSave(t *testing.T, cn *Content, ph shared.PagesHeld, user, slug, text string, commit bool) {
	t.Helper()
	s := draftSaveRead(cn, slug)
	s.Text = text
	if s.Current != nil {
		s.FileHash = mdtext.ContentHash(*s.Current)
	}
	if s.ChangedSince() {
		t.Fatal("the page changed between the read and the save")
	}
	if err := cn.WriteDraft(ph, access.AsUser(user), s, text, commit); err != nil {
		t.Fatalf("%s's save of %s: %v", user, slug, err)
	}
}

// joinsLast: rel's newest version, "author: message", and " with a, b"
// where it names co-writers.
func joinsLast(t *testing.T, cn *Content, rel string) string {
	t.Helper()
	log, err := cn.GitLog(filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)), 1)
	if err != nil || len(log) == 0 {
		t.Fatalf("%s's versions: %v, %v", rel, log, err)
	}
	line := log[0].Author + ": " + log[0].Msg
	if len(log[0].With) > 0 {
		line += " with " + strings.Join(log[0].With, ", ")
	}
	return line
}

// joinsInTurns: bob, then alice, then bob again save rel's page from
// their editors, and alice last: a draft of both, alice its last writer.
func joinsInTurns(t *testing.T, cn *Content, ph shared.PagesHeld, slug string) {
	t.Helper()
	for i, user := range []string{"bob", "alice", "bob", "alice"} {
		joinsSave(t, cn, ph, user, slug, "# "+slug+"\n\n"+strings.Repeat(user+"'s line\n", i+1), false)
	}
}

// Every way the shared draft is taken names both writers, its last the
// author: alice's Done after alice and bob saved in turns (one version,
// nothing before it), the idle save, and the exit's CommitDrafts.
func TestJoinsTheVersionNamesBothWritersOnGitAndSQLite(t *testing.T) {
	cn := idleDraftsWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	joinsInTurns(t, cn, ph, "main/p")
	if got := joinsLast(t, cn, "main/p.md"); got != "carol: Make" {
		t.Errorf("saves in turns made a version: %q", got)
	}
	joinsSave(t, cn, ph, "alice", "main/p", "# p\n\ndone\n", true)
	log, _ := cn.GitLog(filepath.Join(cn.Cfg.Data, "main/p.md"), 3)
	if got := joinsLast(t, cn, "main/p.md"); got != "alice: Update main/p with bob" || len(log) != 2 {
		t.Errorf("Done's version: %q, of %d; want alice's naming bob, the second", got, len(log))
	}
	joinsInTurns(t, cn, ph, "main/t")
	joinsInTurns(t, cn, ph, "main/h")
	if err := cn.CommitIdleDraft(ph, "main/t.md", time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	if got := joinsLast(t, cn, "main/t.md"); got != "alice: Save main/t with bob" {
		t.Errorf("the idle save's version: %q, want alice's naming bob", got)
	}
	if err := cn.CommitDrafts(ph); err != nil {
		t.Fatal(err)
	}
	if got := joinsLast(t, cn, "main/h.md"); got != "alice: Save main/h with bob" {
		t.Errorf("the exit's version: %q, want alice's naming bob", got)
	}
}
