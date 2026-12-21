package pages

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/history"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// lastChangeTableSplit: pages on the stores main and dev (place.SpaceStores,
// each its own repository whose first commit, Zonewiki's, holds its pages,
// their files' time lastChangeTableOld, as the format's stage keeps it),
// alice and bob its users. Skipped without git, or where the wiki is kept
// in another store.
func lastChangeTableSplit(t *testing.T, pages map[string]string) *Pages {
	t.Helper()
	return lastChangeTableSplitAt(t, pages, nil)
}

// lastChangeTableSplitAt: lastChangeTableSplit, the files of the slugs of
// at given their time there instead.
func lastChangeTableSplitAt(t *testing.T, pages map[string]string, at map[string]time.Time) *Pages {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil || store.OpenerInUse() != nil {
		t.Skip("no git, or the wiki kept in another store")
	}
	pg := testPages(t, pages)
	for slug := range pages {
		when, ok := at[slug]
		if !ok {
			when = lastChangeTableOld
		}
		if err := os.Chtimes(filepath.Join(pg.Cfg.Data, filepath.FromSlash(slug)+".md"), when, when); err != nil {
			t.Fatal(err)
		}
	}
	pg.SplitStores(place.SpaceStores, []storage.StoreKey{"main", "dev"})
	pg.Cfg.Caps.History = true
	if err := pg.GitSetup(); err != nil {
		t.Fatal(err)
	}
	withGroups(t, pg, nil, "alice:dev,main", "bob:main")
	return pg
}

// lastChangeTableOld: the time lastChangeTableSplit gives its pages'
// files, before the rows' (1600000000) of the tests' tables.
var lastChangeTableOld = time.Unix(1500000000, 0)

// lastChangeTableRoot: the commit HEAD of rel's store is at (its first,
// right after GitSetup).
func lastChangeTableRoot(t *testing.T, pg *Pages, rel string) string {
	t.Helper()
	_, h, err := pg.HistoryOfRel(rel)
	if err != nil {
		t.Fatal(err)
	}
	v, err := h.Head(context.Background())
	if err != nil || v == "" {
		t.Fatalf("no head of %s's store: %v", rel, err)
	}
	return string(v)
}

// lastChangeTableWrite writes the last-change table of the store key (the
// format's .zone/last-change/<key>.json), bound to the first commit root,
// its rows by the rel inside it; text, where not "", written as it is
// instead.
func lastChangeTableWrite(t *testing.T, pg *Pages, key, root string, rows map[string]history.LastChange, text string) {
	t.Helper()
	if text == "" {
		b, err := json.Marshal(history.LastChangeTable{Root: root, Pages: rows})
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
	mainRoot, devRoot := lastChangeTableRoot(t, pg, "main/a.md"), lastChangeTableRoot(t, pg, "dev/b.md")
	lastChangeTableWrite(t, pg, "main", mainRoot, map[string]history.LastChange{
		"a.md": {Author: "alice", Email: history.AuthorEmail("alice"), Assistant: history.CommitMarkOfMessage("x" + history.CommitTrailers("Claude", "")).Assistant, At: 1600000000, Sha: "old1"},
	}, "")
	lastChangeTableWrite(t, pg, "dev", devRoot, map[string]history.LastChange{"b.md": {Author: "bob", Email: history.AuthorEmail("bob"), At: 1600000000, Sha: "old2"}}, "")
	alice := access.AsUser("alice")
	wantWho(t, "after the format", whoFor(t, pg, alice, "main/a", "main/c", "dev/b"),
		map[string]string{"main/a": "by alice through Claude", "main/c": "", "dev/b": "by bob"})
	r5SplitLand(t, pg, "alice", "dev/b.md", r5SplitText("# B\n\nalice's\n"))
	wantWho(t, "changed since", whoFor(t, pg, alice, "dev/b", "main/a"), map[string]string{"dev/b": "by alice", "main/a": "by alice through Claude"})
	lastChangeTableWrite(t, pg, "main", "", nil, "{not json")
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
	commitPage(t, before, "main/p.md", "alice", "Update p")
	commitPage(t, before, "main/q.md", "bob", "Update q (MCP)"+history.CommitTrailers("Claude", ""))
	commitPage(t, before, "main/r.md", "alice", "Update r (MCP)"+history.CommitTrailers("", ""))
	commitPage(t, before, "main/v.md", store.Visitor, "Update v")
	commitPage(t, before, "main/c.md", "bob", "Update c (MCP)\n\n"+history.CommitTrailers("Claude", "")[2:]+"\n"+storage.CoWriterTrailer("carol"))
	byHand(t, before, "main/h.md", "carol")
	slugs := []string{"p", "q", "r", "v", "c", "h"}
	mainSlugs := func() []string {
		var out []string
		for _, s := range slugs {
			out = append(out, "main/"+s)
		}
		return out
	}
	readers := []access.Asker{access.AsUser("alice"), access.AsUser(store.Visitor)}
	was := map[string]map[string]string{}
	for _, who := range readers {
		was[who.Name] = whoFor(t, before, who, mainSlugs()...)
	}
	rows, pages := map[string]history.LastChange{}, map[string]string{}
	before.LastCommits.RLock()
	for _, s := range slugs {
		rows[s+".md"] = history.LastChangeOf(before.LastCommits.Pages["main/"+s+".md"])
		pages["main/"+s] = "# P\n"
	}
	before.LastCommits.RUnlock()
	pages["dev/x"] = "# X\n"
	after := lastChangeTableSplit(t, pages)
	lastChangeTableWrite(t, after, "main", lastChangeTableRoot(t, after, "main/p.md"), rows, "")
	for _, who := range readers {
		now := whoFor(t, after, who, mainSlugs()...)
		for _, s := range slugs {
			if now["main/"+s] != was[who.Name]["main/"+s] {
				t.Errorf("%s is told %q of %s after the format, %q before", who.Name, now["main/"+s], s, was[who.Name]["main/"+s])
			}
		}
	}
	if was[store.Visitor]["main/p"] != "" || was["alice"]["main/c"] != "by bob through Claude and carol" {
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
	pg := testPages(t, map[string]string{"main/first": "# F\n"})
	pg.Cfg.Caps.History = true
	if err := pg.GitSetup(); err != nil {
		t.Fatal(err)
	}
	withGroups(t, pg, nil, "alice:main")
	row := map[string]history.LastChange{"first.md": {Author: "alice", Email: history.AuthorEmail("alice"), At: 1600000000, Sha: "old"}}
	root := lastChangeTableRoot(t, pg, "first.md")
	lastChangeTableWrite(t, pg, "", root, row, "")
	lastChangeTableWrite(t, pg, "main", root, row, "")
	wantWho(t, "kept whole", whoFor(t, pg, access.AsUser("alice"), "first"), map[string]string{"first": ""})
}

// A table bound to another first commit than its store's repository has
// (the repository made again since the format: its .git lost, a space
// deleted and made again under the same key) names no one, as
// Zonewiki's commit does; nor does a table of no first commit.
func TestLastChangeTableOtherRootNamesNoOne(t *testing.T) {
	pg := lastChangeTableSplit(t, map[string]string{"main/a": "# A\n", "dev/b": "# B\n"})
	row := history.LastChange{Author: "alice", Email: history.AuthorEmail("alice"), At: 1600000000, Sha: "old1"}
	lastChangeTableWrite(t, pg, "main", "0123456789abcdef0123456789abcdef01234567", map[string]history.LastChange{"a.md": row}, "")
	lastChangeTableWrite(t, pg, "dev", "", map[string]history.LastChange{"b.md": row}, "")
	wantWho(t, "another first commit", whoFor(t, pg, access.AsUser("alice"), "main/a", "dev/b"), map[string]string{"main/a": "", "dev/b": ""})
}

// A page whose file is newer than its old last commit (written since,
// by whom isn't known) names no one after the format, as it did before,
// though its file is older than the format's first commit.
func TestLastChangeTableFileNewerThanOldCommit(t *testing.T) {
	pg := lastChangeTableSplitAt(t, map[string]string{"main/a": "# A\n", "main/n": "# N\n", "dev/x": "# X\n"}, map[string]time.Time{"main/n": time.Unix(1650000000, 0)})
	row := history.LastChange{Author: "alice", Email: history.AuthorEmail("alice"), At: 1600000000, Sha: "old1"}
	lastChangeTableWrite(t, pg, "main", lastChangeTableRoot(t, pg, "main/a.md"), map[string]history.LastChange{"a.md": row, "n.md": row}, "")
	wantWho(t, "written since", whoFor(t, pg, access.AsUser("alice"), "main/a", "main/n"), map[string]string{"main/a": "by alice", "main/n": ""})
}
