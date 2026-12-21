package content

// The moves, notes, undo and import on a wiki kept in the SQLite store,
// which keeps no page as a file: each gate asks a page's name of the store
// (PagePathKey, PageNamed), never whether a file is there. Run in the
// build with the tag sqlitestore (writersOnSQLite skips them otherwise).

import (
	"context"
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
)

// On SQLite a page's change is undone, as on git.
func TestOnSQLiteAPagesChangeIsUndone(t *testing.T) {
	cn, _, _ := pageWritesWiki(t)
	alice := access.AsUser("alice")
	ph := sharedtest.HoldPages(t, cn)
	if _, _, _, err := cn.ChangePageOp(ph, alice, "main/notes", "Replace", "", func(string) (string, error) { return "# Notes\n\nTwo.\n", nil }); err != nil {
		t.Fatal(err)
	}
	log, err := cn.GitLog(filepath.Join(cn.Cfg.Data, "main/notes.md"), 1)
	if err != nil || len(log) != 1 {
		t.Fatalf("%d versions (%v)", len(log), err)
	}
	if _, err := cn.UndoChangesOp(ph, alice, undoVersionsAt(t, string(log[0].Sha.ID)), "", nil); err != nil || pageWritesText(t, cn, "main/notes") != "# Notes\n\nOne.\n" {
		t.Errorf("undo: %v, %q", err, pageWritesText(t, cn, "main/notes"))
	}
}

// guidedFoldersSkipping: a store whose listing of the pages hands out
// every page and then says it skipped one (storage.Skipped), as a folder
// it couldn't go into does.
type guidedFoldersSkipping struct{ storage.Store }

// Names: the store's names, then a Skipped.
func (s guidedFoldersSkipping) Names(ctx context.Context, in storage.Scope, see func(slug string) bool) error {
	if err := s.Store.Names(ctx, in, see); err != nil {
		return err
	}
	return &storage.Skipped{Entries: []string{"locked: can't be read"}, Folders: []string{"locked"}}
}

// Close: the store's.
func (s guidedFoldersSkipping) Close() error { return s.Store.(interface{ Close() error }).Close() }

// pageWritesMovesGarden: pageWritesWiki with bob's page spaces/garden/p,
// alice's private page home, and garden's guide pulling in its page new
// (not there yet), which bob, who writes the space but not its guides,
// may not make.
func pageWritesMovesGarden(t *testing.T) (cn *Content, fail *bool) {
	t.Helper()
	cn, fail, _ = pageWritesWiki(t)
	writersLand(t, cn, "bob", layouttest.Space("garden", "p.md"), "# P\n", false)
	writersLand(t, cn, "alice", layouttest.Space("garden", "AGENTS.md"), "# Guide\n\n@new.md\n", false)
	writersLand(t, cn, "alice", layouttest.Own("alice", "home.md"), "# Home\n", false)
	cn.ForgetGuideReadings([]string{filepath.Join(cn.WikiRoot(), layouttest.Space("garden", "AGENTS.md"))})
	return cn, fail
}

// On SQLite a change is not undone by who can't write its page: vera, a
// viewer, nor bob on a page garden's guide pulls in.
func TestOnSQLiteAnUndoByWhoCantWriteThePageIsRefused(t *testing.T) {
	cn, _ := pageWritesMovesGarden(t)
	writersLand(t, cn, "alice", layouttest.Space("garden", "new.md"), "# New\n\nOne.\n", false)
	writersLand(t, cn, "alice", layouttest.Space("garden", "new.md"), "# New\n\nTwo.\n", false)
	log, err := cn.GitLog(filepath.Join(cn.Cfg.Data, layouttest.Space("garden", "new.md")), 1)
	if err != nil || len(log) != 1 {
		t.Fatalf("%d versions (%v)", len(log), err)
	}
	ph := sharedtest.HoldPages(t, cn)
	for _, who := range []string{"vera", "bob"} {
		if _, err := cn.UndoChangesOp(ph, access.AsUser(who), undoVersionsAt(t, string(log[0].Sha.ID)), "", nil); err == nil {
			t.Errorf("%s's undo: not refused", who)
		}
	}
	if got := pageWritesText(t, cn, layouttest.Space("garden", "new")); got != "# New\n\nTwo.\n" {
		t.Errorf("the page after the refused undos: %q", got)
	}
}

// pageWritesMovesStatFails: a store whose Stat fails for the page *slug
// alone.
type pageWritesMovesStatFails struct {
	storage.Store
	slug *string
}

// Stat: errPageWritesFailing for *slug, else the store's.
func (f pageWritesMovesStatFails) Stat(ctx context.Context, slug string) (storage.PageInfo, error) {
	if slug == *f.slug {
		return storage.PageInfo{}, errPageWritesFailing
	}
	return f.Store.Stat(ctx, slug)
}

// Close: the store's.
func (f pageWritesMovesStatFails) Close() error { return f.Store.(interface{ Close() error }).Close() }
