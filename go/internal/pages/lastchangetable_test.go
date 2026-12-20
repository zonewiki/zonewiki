package pages

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/history"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// lastChangeTableSplit: pages on the stores main and dev (place.SpaceStores,
// each its own repository whose first commit, Zonewiki's, holds its pages),
// alice and bob its users. Skipped without git, or where the wiki is kept
// in another store.
func lastChangeTableSplit(t *testing.T, pages map[string]string) *Pages {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil || store.OpenerInUse() != nil {
		t.Skip("no git, or the wiki kept in another store")
	}
	pg := testPages(t, pages)
	pg.SplitStores(place.SpaceStores, []storage.StoreKey{"main", "dev"})
	pg.Cfg.Caps.History = true
	if err := pg.GitSetup(); err != nil {
		t.Fatal(err)
	}
	withGroups(t, pg, nil, "alice:dev,main", "bob:main")
	return pg
}

// lastChangeTableWrite writes the last-change table of the store key (the
// format's .zone/last-change/<key>.json), its rows by the rel inside it;
// text, where not "", written as it is instead.
func lastChangeTableWrite(t *testing.T, pg *Pages, key string, rows map[string]history.LastChange, text string) {
	t.Helper()
	if text == "" {
		b, err := json.Marshal(rows)
		if err != nil {
			t.Fatal(err)
		}
		text = string(b)
	}
	p := filepath.Join(pg.StatePath(history.LastChangeDir), filepath.FromSlash(key)+".json")
	if err := os.MkdirAll(filepath.Dir(p), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o666); err != nil {
		t.Fatal(err)
	}
}

// A page whose last commit is its repository's first (the format's) says
// who changed it as the last-change table has it, by its rel inside its
// store; a page the table doesn't name, Zonewiki's commit (no one); once
// the page is changed again, that change. A table that can't be read
// names no one (logged), never the wrong one.
func TestLastChangeFromTableAtFirstCommit(t *testing.T) {
	pg := lastChangeTableSplit(t, map[string]string{"main/a": "# A\n", "main/c": "# C\n", "dev/b": "# B\n"})
	lastChangeTableWrite(t, pg, "main", map[string]history.LastChange{
		"a.md": {Author: "alice", Email: history.AuthorEmail("alice"), Assistant: history.CommitMarkOfMessage("x" + history.CommitTrailers("Claude", "")).Assistant, At: 1600000000, Sha: "old1"},
	}, "")
	lastChangeTableWrite(t, pg, "dev", map[string]history.LastChange{"b.md": {Author: "bob", Email: history.AuthorEmail("bob"), At: 1600000000, Sha: "old2"}}, "")
	alice := access.AsUser("alice")
	wantWho(t, "after the format", whoFor(t, pg, alice, "main/a", "main/c", "dev/b"),
		map[string]string{"main/a": "by alice through Claude", "main/c": "", "dev/b": "by bob"})
	r5SplitLand(t, pg, "alice", "dev/b.md", r5SplitText("# B\n\nalice's\n"))
	wantWho(t, "changed since", whoFor(t, pg, alice, "dev/b", "main/a"), map[string]string{"dev/b": "by alice", "main/a": "by alice through Claude"})
	lastChangeTableWrite(t, pg, "main", nil, "{not json")
	pg.LastCommits.Lock()
	pg.LastCommits.Wiki = "" // scanned anew
	pg.LastCommits.Unlock()
	wantWho(t, "a broken table", whoFor(t, pg, alice, "main/a", "dev/b"), map[string]string{"main/a": "", "dev/b": "by alice"})
}

// What the table says after the format tells each reader what the same
// commits told them before: a visitor learns no user's name (the
// author's nor a co-writer's), but an assistant's, and that a visitor
// made a change; a user is told every name.
func TestLastChangeVisitorToldNoMore(t *testing.T) {
	t.Parallel()
	before := lastCommitsWiki(t)
	if store.OpenerInUse() != nil {
		t.Skip("the wiki kept in another store: the format is the git store's")
	}
	commitPage(t, before, "p.md", "alice", "Update p")
	commitPage(t, before, "q.md", "bob", "Update q (MCP)"+history.CommitTrailers("Claude", ""))
	commitPage(t, before, "r.md", "alice", "Update r (MCP)"+history.CommitTrailers("", ""))
	commitPage(t, before, "v.md", store.Visitor, "Update v")
	commitPage(t, before, "c.md", "bob", "Update c (MCP)\n\n"+history.CommitTrailers("Claude", "")[2:]+"\n"+storage.CoWriterTrailer("carol"))
	byHand(t, before, "h.md", "carol")
	slugs := []string{"p", "q", "r", "v", "c", "h"}
	readers := []access.Asker{access.AsUser("alice"), access.AsUser(store.Visitor)}
	was := map[string]map[string]string{}
	for _, who := range readers {
		was[who.Name] = whoFor(t, before, who, slugs...)
	}
	rows, pages := map[string]history.LastChange{}, map[string]string{}
	before.LastCommits.RLock()
	for _, s := range slugs {
		rows[s+".md"] = history.LastChangeOf(before.LastCommits.Pages[s+".md"])
		pages["main/"+s] = "# P\n"
	}
	before.LastCommits.RUnlock()
	pages["dev/x"] = "# X\n"
	after := lastChangeTableSplit(t, pages)
	lastChangeTableWrite(t, after, "main", rows, "")
	for _, who := range readers {
		now := whoFor(t, after, who, func() []string {
			var out []string
			for _, s := range slugs {
				out = append(out, "main/"+s)
			}
			return out
		}()...)
		for _, s := range slugs {
			if now["main/"+s] != was[who.Name][s] {
				t.Errorf("%s is told %q of %s after the format, %q before", who.Name, now["main/"+s], s, was[who.Name][s])
			}
		}
	}
	if was[store.Visitor]["p"] != "" || was["alice"]["c"] != "by bob through Claude and carol" {
		t.Errorf("before the format: %v", was)
	}
}

// A wiki kept whole (OneStore) reads no table, whatever .zone holds: a
// page whose last commit is its repository's first names no one, as
// before the format existed.
func TestLastChangeOneStoreUnchanged(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil || store.OpenerInUse() != nil {
		t.Skip("no git, or the wiki kept in another store")
	}
	pg := testPages(t, map[string]string{"first": "# F\n"})
	pg.Cfg.Caps.History = true
	if err := pg.GitSetup(); err != nil {
		t.Fatal(err)
	}
	withGroups(t, pg, nil, "alice:main")
	row := map[string]history.LastChange{"first.md": {Author: "alice", Email: history.AuthorEmail("alice"), At: 1600000000, Sha: "old"}}
	lastChangeTableWrite(t, pg, "", row, "")
	lastChangeTableWrite(t, pg, "main", row, "")
	wantWho(t, "kept whole", whoFor(t, pg, access.AsUser("alice"), "first"), map[string]string{"first": ""})
}
