package pages

import (
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/people"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// A commit by hand as "alice <other@x>" is not alice's own: in a conflict
// it is named as another's change, alice's own through Zonewiki is not.
func TestOtherAuthorNamesAHandCommitInTheUsersName(t *testing.T) {
	t.Parallel()
	cn := lastCommitsWiki(t)
	at := filepath.Join(cn.Cfg.Data, "main", "p.md")
	accesstest.CommitPage(t, cn.Access, "main/p.md", "alice", "Update p")
	if got := cn.OtherAuthor(at, "alice"); got != "" {
		t.Errorf("alice's own commit through Zonewiki: %q", got)
	}
	ownChangeCommit(t, cn, "main/p.md", "alice", "other@x", "by hand")
	if got := cn.OtherAuthor(at, "alice"); got != "alice" {
		t.Errorf("a commit by alice <other@x>, to alice: %q", got)
	}
	ownChangeCommit(t, cn, "main/p.md", "alice", "alice@zone", "by hand as Zonewiki writes it")
	if got := cn.OtherAuthor(at, "alice"); got != "" {
		t.Errorf("a commit by alice <alice@zone>, to alice: %q", got)
	}
}

// Without a draft, a merge against alice's version that bob co-wrote
// names bob to alice ("theirs"), the last co-writer who isn't her; a
// version with no co-writer but alice names no one, and to bob the author.
func TestOtherAuthorNamesTheLastCoWriterOfTheReadersVersion(t *testing.T) {
	t.Parallel()
	cn := lastCommitsWiki(t)
	at := filepath.Join(cn.Cfg.Data, "main", "p.md")
	accesstest.CommitPage(t, cn.Access, "main/p.md", "alice", "Update p\n\n"+storage.CoWriterTrailer("bob")+"\n"+storage.CoWriterTrailer("carol")+"\n"+storage.CoWriterTrailer("alice"))
	if got := cn.OtherAuthor(at, "alice"); got != "carol" {
		t.Errorf("alice's version with bob and carol, to alice: %q, want carol", got)
	}
	if got := cn.OtherAuthor(at, "bob"); got != "alice" {
		t.Errorf("to bob: %q, want alice", got)
	}
	accesstest.CommitPage(t, cn.Access, "main/p.md", "alice", "Update p again\n\n"+storage.CoWriterTrailer("alice"))
	if got := cn.OtherAuthor(at, "alice"); got != "" {
		t.Errorf("alice's version with only herself: %q", got)
	}
}

// A public wiki's visitor is told a commit's author only for one Zonewiki
// wrote for a visitor (anonymous <anonymous@zone>): not for one by hand as
// "anonymous <other@x>", nor as "alice <other@x>": not as who changed a
// page last, not in its history.
func TestAVisitorIsToldOnlyTheVisitorsAuthor(t *testing.T) {
	t.Parallel()
	cn := lastCommitsWiki(t)
	accesstest.CommitPage(t, cn.Access, "main/v.md", store.Visitor, "Update v")
	ownChangeCommit(t, cn, "main/a.md", "anonymous", "other@x", "by hand")
	ownChangeCommit(t, cn, "main/h.md", "alice", "other@x", "by hand")
	wantWho(t, "a visitor", whoFor(t, cn, access.AsUser(store.Visitor), "main/v", "main/a", "main/h"), map[string]string{
		"main/v": "by anonymous", "main/a": "", "main/h": "",
	})
	for rel, want := range map[string]string{"main/v.md": "anonymous", "main/a.md": "", "main/h.md": ""} {
		log, err := cn.PageLog(access.AsUser(store.Visitor), false, filepath.Join(cn.Cfg.Data, rel))
		if err != nil || len(log) != 1 || log[0].Author != want {
			t.Errorf("%s's history, to a visitor: %+v %v, want the author %q", rel, log, err, want)
		}
	}
	wantWho(t, "alice", whoFor(t, cn, access.AsUser("alice"), "main/v", "main/a", "main/h"), map[string]string{
		"main/v": "by anonymous", "main/a": "by anonymous", "main/h": "by alice",
	})
}

// A public wiki's visitor learns no co-writer's name, in a page's
// history nor as who changed it last, whoever its author is: of a
// version a visitor wrote last with bob, "anonymous" alone; a visitor
// who co-wrote is named "anonymous" to them too. A user sees them all.
func TestAVisitorIsToldNoCoWriter(t *testing.T) {
	t.Parallel()
	cn := lastCommitsWiki(t)
	accesstest.CommitPage(t, cn.Access, "main/w.md", "alice", "Update w\n\n"+storage.CoWriterTrailer("bob"))
	accesstest.CommitPage(t, cn.Access, "main/v.md", store.Visitor, "Update v\n\n"+storage.CoWriterTrailer("bob"))
	accesstest.CommitPage(t, cn.Access, "main/a.md", "alice", "Update a\n\n"+storage.CoWriterTrailer("bob")+"\n"+storage.CoWriterTrailer(people.VisitorAuthor))
	for _, c := range []struct {
		who, rel, author string
		with             []string
	}{
		{store.Visitor, "main/w.md", "", nil},
		{store.Visitor, "main/v.md", "anonymous", nil},
		{store.Visitor, "main/a.md", "", []string{"anonymous"}},
		{"alice", "main/w.md", "alice", []string{"bob"}},
		{"alice", "main/v.md", "anonymous", []string{"bob"}},
		{"alice", "main/a.md", "alice", []string{"bob", "anonymous"}},
	} {
		log, err := cn.PageLog(access.AsUser(c.who), false, filepath.Join(cn.Cfg.Data, c.rel))
		if err != nil || len(log) != 1 || log[0].Author != c.author || !slices.Equal(log[0].With, c.with) {
			t.Errorf("%s's history, to %q: %+v %v, want %q with %q", c.rel, c.who, log, err, c.author, c.with)
		}
	}
	wantWho(t, "a visitor", whoFor(t, cn, access.AsUser(store.Visitor), "main/w", "main/v", "main/a"), map[string]string{
		"main/w": "", "main/v": "by anonymous", "main/a": "by anonymous",
	})
	wantWho(t, "alice", whoFor(t, cn, access.AsUser("alice"), "main/w", "main/v", "main/a"), map[string]string{
		"main/w": "by alice and bob", "main/v": "by anonymous and bob", "main/a": "by alice, bob and anonymous",
	})
}
