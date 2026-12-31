package content

// The moves, notes, undo and import on a wiki kept in the SQLite store,
// which keeps no page as a file: each gate asks a page's name of the store
// (PagePathKey, PageNamed), never whether a file is there. Run in the
// build with the tag sqlitestore (writersOnSQLite skips them otherwise).

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/history"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// On SQLite a page's change is undone, as on git.
func TestOnSQLiteAPagesChangeIsUndone(t *testing.T) {
	cn, _, _ := pageWritesWiki(t)
	alice := access.AsUser("alice")
	ph := sharedtest.HoldPages(t, cn)
	if _, _, _, err := cn.ChangePageOp(ph, alice, "main/notes", "Replace", "", false, func(string) (string, error) { return "# Notes\n\nTwo.\n", nil }); err != nil {
		t.Fatal(err)
	}
	log, err := cn.GitLog(filepath.Join(cn.Cfg.Data, "main/notes.md"), 1)
	if err != nil || len(log) != 1 {
		t.Fatalf("%d versions (%v)", len(log), err)
	}
	if _, err := cn.UndoChangesOp(ph, alice, undoVersionsAt(t, string(log[0].Sha.ID)), "", nil); err != nil || accesstest.PageIfThere(t, cn.Access, "main/notes") != "# Notes\n\nOne.\n" {
		t.Errorf("undo: %v, %q", err, accesstest.PageIfThere(t, cn.Access, "main/notes"))
	}
}

// On SQLite, which keeps every space in one store, changes of two spaces
// asked together are refused as on git, by Changes' check and by the undo,
// nothing written; Changes offers an assistant's run of one space's changes
// alone. Each space's are undone, and one change of both spaces (a tag's
// rename) whole.
func TestOnSQLiteAnUndoOfChangesInTwoSpacesIsRefused(t *testing.T) {
	cn, _ := pageWritesMovesGarden(t)
	alice, ph := access.AsUser("alice"), sharedtest.HoldPages(t, cn)
	head := func() storage.VersionAt { return storage.VersionAt{ID: storage.Version(accesstest.Head(t, cn.Access))} }
	const tagged = "# X\n\n[[tasks: tag=old]]\n"
	was := map[string]string{"main/notes": tagged, "garden/p": tagged}
	for slug, text := range was {
		accesstest.LandEdit(t, cn.Access, "alice", slug+".md", text, false)
	}
	holds := func(when string, want map[string]string) {
		t.Helper()
		for slug, text := range want {
			if got := accesstest.PageIfThere(t, cn.Access, slug); got != text {
				t.Errorf("%s, %s holds %q; want %q", when, slug, got, text)
			}
		}
	}
	if _, err := cn.RenameTagOp(ph, alice, "old", "new", false, ""); err != nil {
		t.Fatal(err)
	}
	rename := head()
	if _, err := cn.UndoChangesOp(ph, alice, []storage.VersionAt{rename, rename}, "", nil); err != nil {
		t.Errorf("the undo of one change of both spaces, named twice: %v", err)
	}
	holds("the rename undone", was)
	edits, last := map[string][]storage.VersionAt{}, map[string]string{}
	for _, text := range []string{"# X\n\none\n", "# X\n\ntwo\n"} {
		for _, slug := range []string{"main/notes", "garden/p"} {
			if _, err := cn.LandWrites(context.Background(), store.Landing{User: "alice", Message: commitwords.Subject("Edit " + slug + history.CommitTrailers("Claude", "")),
				Writes: []storage.Write{{Rel: slug + ".md", Text: &text}}}); err != nil {
				t.Fatal(err)
			}
			edits[slug], last[slug] = append(edits[slug], head()), text
		}
	}
	for _, vs := range [][]storage.VersionAt{{edits["main/notes"][1], edits["garden/p"][1]}, {edits["garden/p"][1], rename}} {
		_, undoErr := cn.UndoChangesOp(ph, alice, vs, "", nil)
		for door, err := range map[string]error{"UndoChangesOp": undoErr, "CheckUndo": cn.CheckUndo(alice, vs)} {
			if err == nil || !strings.HasPrefix(err.Error(), "These changes are in more than one space: ") {
				t.Errorf("%s of %v: %v; want refused as in two spaces", door, vs, err)
			}
		}
	}
	holds("refused", last)
	listed, err := cn.WikiChanges(alice, history.ChangesOf{}, 4)
	if err != nil {
		t.Fatal(err)
	}
	offers := cn.UndoOffers(alice, listed, history.ChangedTasks{})
	for slug, run := range edits {
		if got := offers[run[1]].Session; !slices.Equal(got, []storage.VersionAt{run[1], run[0]}) {
			t.Errorf("the run offered of %s: %v; want its own two changes %v", slug, got, run)
		}
		if _, err := cn.UndoChangesOp(ph, alice, run, "", nil); err != nil {
			t.Errorf("the undo of both changes of %s: %v", slug, err)
		}
	}
	holds("each space's undone", was)
}

// pageWritesMovesGarden: pageWritesWiki with bob's page spaces/garden/p,
// and alice's private page home.
func pageWritesMovesGarden(t *testing.T) (cn *Content, fail *bool) {
	t.Helper()
	cn, fail, _ = pageWritesWiki(t)
	accesstest.LandEdit(t, cn.Access, "bob", layouttest.Space("garden", "p.md"), "# P\n", false)
	accesstest.LandEdit(t, cn.Access, "alice", layouttest.Own("alice", "home.md"), "# Home\n", false)
	return cn, fail
}

// On SQLite a change is not undone by who can't write its page: vera, a
// viewer, nor bob, who writes in garden but not its guide.
func TestOnSQLiteAnUndoByWhoCantWriteThePageIsRefused(t *testing.T) {
	cn, _ := pageWritesMovesGarden(t)
	accesstest.LandEdit(t, cn.Access, "alice", layouttest.Space("garden", "AGENTS.md"), "# Guide\n\nOne.\n", false)
	accesstest.LandEdit(t, cn.Access, "alice", layouttest.Space("garden", "AGENTS.md"), "# Guide\n\nTwo.\n", false)
	log, err := cn.GitLog(filepath.Join(cn.Cfg.Data, layouttest.Space("garden", "AGENTS.md")), 1)
	if err != nil || len(log) != 1 {
		t.Fatalf("%d versions (%v)", len(log), err)
	}
	ph := sharedtest.HoldPages(t, cn)
	for _, who := range []string{"vera", "bob"} {
		if _, err := cn.UndoChangesOp(ph, access.AsUser(who), undoVersionsAt(t, string(log[0].Sha.ID)), "", nil); err == nil {
			t.Errorf("%s's undo: not refused", who)
		}
	}
	if got := accesstest.PageIfThere(t, cn.Access, layouttest.Space("garden", "AGENTS")); got != "# Guide\n\nTwo.\n" {
		t.Errorf("the page after the refused undos: %q", got)
	}
}
