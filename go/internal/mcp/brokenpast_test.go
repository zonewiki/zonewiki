package mcp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/modetest"
	"zonewiki/internal/people"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// history without a page, dev's history broken, says to who doesn't see
// dev what it said before, its line of the files not committed too; bob,
// who sees dev, is refused, and of zeta alone is told its changes and that
// what isn't committed can't be told.
func TestHistoryPastABrokenSpace(t *testing.T) {
	wikitest.OnDiskOnly(t, "git's objects gone, and a file edited on disk")
	wk, tl := guidesApartWiki(t)
	if err := os.WriteFile(filepath.Join(wk.Store.Cfg.Data, "zeta", "AGENTS.md"), []byte("# By hand\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	before := map[string]string{}
	for who, user := range guidesApartAskers() {
		got, err := tl.recentChanges(wiki.ChangesOf{}, 20, user)
		if err != nil {
			t.Fatal(who, err)
		}
		before[who] = got
	}
	if !strings.Contains(before["alice"], "Not committed yet") || strings.Contains(before["alice"], "dev") {
		t.Fatalf("alice's before: %s", before["alice"])
	}
	guidesApartBroken["its git objects"].do(t, wk)
	for who, user := range guidesApartAskers() {
		if got, err := tl.recentChanges(wiki.ChangesOf{}, 20, user); err != nil || got != before[who] {
			t.Errorf("%s: %s, %v; want as before: %s", who, got, err, before[who])
		}
	}
	bob := access.AsUser("bob")
	if got, err := tl.recentChanges(wiki.ChangesOf{}, 20, bob); err == nil || strings.Contains(err.Error(), "dev") {
		t.Errorf("bob: %q, %v; want refused, by no name", got, err)
	}
	if got, err := tl.recentChanges(wiki.ChangesOf{Under: "zeta"}, 20, bob); err != nil || !strings.Contains(got, "Add zeta/AGENTS.md") || !strings.Contains(got, "Couldn't tell which files aren't committed yet") {
		t.Errorf("bob, of zeta: %s, %v", got, err)
	}
}

// Files put by hand into hidden folders, of the main space and of a shared
// one, are named to nobody in history's line of the files not committed;
// one beside them is, and that a folder couldn't be opened is said by no name.
func TestHistoryNamesNothingUncommittedInAHiddenFolder(t *testing.T) {
	wikitest.OnDiskOnly(t, "files put by hand on the disk")
	wk, tl := guidesApartWiki(t)
	for _, rel := range []string{"main/seen.md", "main/.x/secret.md", "main/.x/secret.txt", "zeta/.y/hidden.md", "main/hiddenshut/p.md"} {
		path := filepath.Join(wk.Store.Cfg.Data, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("# Hush\n"), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	modetest.Unreadable(t, filepath.Join(wk.Store.Cfg.Data, "main", "hiddenshut"))
	askers := guidesApartAskers()
	askers["bob"] = access.AsUser("bob")
	for who, user := range askers {
		got, err := tl.recentChanges(wiki.ChangesOf{}, 20, user)
		if err != nil || !strings.Contains(got, "main/seen") || !strings.Contains(got, "There may be more: a folder or file couldn't be opened") {
			t.Errorf("%s: %s, %v; want main/seen, and a folder not opened", who, got, err)
		}
		for _, hidden := range []string{".x", "secret", ".y", "hidden", "hush"} {
			if strings.Contains(strings.ToLower(got), hidden) {
				t.Errorf("%s is told %q: %s", who, hidden, got)
			}
		}
	}
}

// history's line of the files not committed says "(deleted)" of one that
// is gone (a file now where its folder was, a folder at its name), and when
// it changed of a link in its place, wherever it leads, and of a file git
// was told to forget.
func TestHistorySaysDeletedOnlyOfAFileGone(t *testing.T) {
	wikitest.OnDiskOnly(t, "files changed by hand on the disk")
	wk, tl := guidesApartWiki(t)
	text, texts := "# X\n", map[string]*string{}
	for _, name := range []string{"gone", "way/lost", "folder", "loop", "dangling", "forgotten"} {
		texts["main/"+name+".md"] = &text
	}
	wikitest.LandTexts(t, wk, "alice", "Add six", texts)
	main := filepath.Join(wk.Store.Cfg.Data, "main")
	for _, rel := range []string{"gone.md", "way", "folder.md", "loop.md", "dangling.md"} {
		if err := os.RemoveAll(filepath.Join(main, rel)); err != nil {
			t.Fatal(err)
		}
	}
	for _, err := range []error{
		os.WriteFile(filepath.Join(main, "way"), []byte("a file\n"), 0o666),
		os.Mkdir(filepath.Join(main, "folder.md"), 0o777),
		os.Symlink("loop.md", filepath.Join(main, "loop.md")),
		os.Symlink("nowhere.md", filepath.Join(main, "dangling.md")),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	storetest.GitIn(t, wk.Store, "main", "rm", "-q", "--cached", "forgotten.md")
	said, _, _ := strings.Cut(strings.Join(tl.pendingSaid(access.AsUser("alice"), ""), "\n")+", ", "\n")
	for name, want := range map[string]string{"gone": " (deleted), ", "way/lost": " (deleted), ", "folder": " (deleted), ", "loop": " (just now), ", "dangling": " (just now), ", "forgotten": " (just now), "} {
		if !strings.Contains(said, "main/"+name+want) {
			t.Errorf("%s; want main/%s%s", said, name, want)
		}
	}
	if n := strings.Count(said, "(deleted)"); n != 3 {
		t.Errorf("%s: %d said deleted, want 3", said, n)
	}
}

// A private space without its file: history gives nobody its changes or
// its pages' versions, its user's assistant neither, on SQLite too.
func TestHistoryOfAPrivateSpaceWithoutItsFileIsNobodysOnSQLiteToo(t *testing.T) {
	wk, tl := guidesApartWiki(t)
	taken := func() { // writing the groups takes up the spaces' files
		t.Helper()
		wikitest.WithGroups(t, wk, nil, "alice:zeta", "bob:dev,zeta", "carol")
		wk.Store.Settings().Users["carol"].Role = people.RoleAdmin
		storetest.GitOn(t, wk.Store)
	}
	guidesWalkJournal(t, wk)
	storetest.GitOn(t, wk.Store, "~/alice/journal")
	taken()
	text := "# Quillwort\n"
	wikitest.LandTexts(t, wk, "alice", "Add quillwort", map[string]*string{"~/alice/journal/day.md": &text})
	askers := guidesApartAskers()
	askers["bob"] = access.AsUser("bob")
	reads := func(user access.Asker) (string, bool) {
		all, err := tl.history(storeReadsArgs(), "", user)
		if err != nil {
			t.Fatalf("%s: %v", user.Name, err)
		}
		page, _ := tl.history(storeReadsArgs("slug", "~/alice/journal/day"), "", user)
		said := strings.ToLower(all + page)
		return said, strings.Contains(said, "quillwort") || strings.Contains(said, "journal/day")
	}
	for who, user := range askers {
		if said, got := reads(user); got != (who == "alice") {
			t.Errorf("with its file, %s reads it: %v: %s", who, got, said)
		}
	}
	if err := os.Remove(filepath.Join(store.StateDirIn(wk.Store.Cfg.Data), people.SpaceFilesDir, "~alice", "journal")); err != nil {
		t.Fatal(err)
	}
	taken()
	for who, user := range askers {
		if said, got := reads(user); got {
			t.Errorf("%s reads its past: %s", who, said)
		}
	}
}
