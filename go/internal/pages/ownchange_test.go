package pages

import (
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/store"
)

// A commit by hand as "alice <other@x>" is not alice's own: in a conflict
// it is named as another's change, alice's own through Zonewiki is not.
func TestOtherAuthorNamesAHandCommitInTheUsersName(t *testing.T) {
	t.Parallel()
	cn := lastCommitsWiki(t)
	at := filepath.Join(cn.Cfg.Data, "p.md")
	commitPage(t, cn, "p.md", "alice", "Update p")
	if got := cn.OtherAuthor(at, "alice"); got != "" {
		t.Errorf("alice's own commit through Zonewiki: %q", got)
	}
	ownChangeCommit(t, cn, "p.md", "alice", "other@x", "by hand")
	if got := cn.OtherAuthor(at, "alice"); got != "alice" {
		t.Errorf("a commit by alice <other@x>, to alice: %q", got)
	}
	ownChangeCommit(t, cn, "p.md", "alice", "alice@zone", "by hand as Zonewiki writes it")
	if got := cn.OtherAuthor(at, "alice"); got != "" {
		t.Errorf("a commit by alice <alice@zone>, to alice: %q", got)
	}
}

// A public wiki's visitor is told a commit's author only for one Zonewiki
// wrote for a visitor (anonymous <anonymous@zone>): not for one by hand as
// "anonymous <other@x>", nor as "alice <other@x>": not as who changed a
// page last, not in its history.
func TestAVisitorIsToldOnlyTheVisitorsAuthor(t *testing.T) {
	t.Parallel()
	cn := lastCommitsWiki(t)
	commitPage(t, cn, "v.md", store.Visitor, "Update v")
	ownChangeCommit(t, cn, "a.md", "anonymous", "other@x", "by hand")
	ownChangeCommit(t, cn, "h.md", "alice", "other@x", "by hand")
	wantWho(t, "a visitor", whoFor(t, cn, access.AsUser(store.Visitor), "v", "a", "h"), map[string]string{
		"v": "by anonymous", "a": "", "h": "",
	})
	for rel, want := range map[string]string{"v.md": "anonymous", "a.md": "", "h.md": ""} {
		log, err := cn.PageLog(access.AsUser(store.Visitor), filepath.Join(cn.Cfg.Data, rel))
		if err != nil || len(log) != 1 || log[0].Author != want {
			t.Errorf("%s's history, to a visitor: %+v %v, want the author %q", rel, log, err, want)
		}
	}
	wantWho(t, "alice", whoFor(t, cn, access.AsUser("alice"), "v", "a", "h"), map[string]string{
		"v": "by anonymous", "a": "by anonymous", "h": "by alice",
	})
}

// A public wiki's visitor learns no co-writer's name in a page's history
// either; a user sees them.
func TestAVisitorIsToldNoCoWriter(t *testing.T) {
	t.Parallel()
	cn := lastCommitsWiki(t)
	commitPage(t, cn, "w.md", "alice", "Update w\n\nCo-authored-by: bob <bob@zone>")
	at := filepath.Join(cn.Cfg.Data, "w.md")
	for who, want := range map[string][]string{store.Visitor: nil, "alice": {"bob"}} {
		log, err := cn.PageLog(access.AsUser(who), at)
		if err != nil || len(log) != 1 || !slices.Equal(log[0].With, want) {
			t.Errorf("w's history, to %q: %+v %v, want the co-writers %q", who, log, err, want)
		}
	}
}
