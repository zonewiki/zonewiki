package content

// The moves, notes, undo and import on a wiki kept in the SQLite store,
// which keeps no page as a file: each gate asks a page's name of the store
// (PagePathKey, PageNamed), never whether a file is there. Run in the
// build with the tag sqlitestore (writersOnSQLite skips them otherwise).

import (
	"context"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/refusal"
	"zonewiki/internal/storage"
)

// On SQLite a note is made, appended to a page, and moved into the wiki,
// a page's link to it following.
func TestOnSQLiteANoteIsMadeAppendedAndMoved(t *testing.T) {
	cn, _, _ := pageWritesWiki(t)
	alice := access.AsUser("alice")
	text := "Plant the beans.\n"
	note, err := cn.CreateQuicknote(alice, "beans", &text, "")
	if err != nil || !strings.Contains(pageWritesText(t, cn, note), "Plant the beans.") {
		t.Fatalf("note %q: %v, %q", note, err, pageWritesText(t, cn, note))
	}
	if _, _, _, err := cn.AppendQuicknote(alice, note, "notes", "Beans", ""); err != nil {
		t.Fatalf("append: %v", err)
	}
	if got := pageWritesText(t, cn, "notes"); !strings.Contains(got, "## Beans") || !strings.Contains(got, "Plant the beans.") || pageWritesText(t, cn, note) != "" {
		t.Errorf("after the append: notes %q, the note %q", got, pageWritesText(t, cn, note))
	}
	text = "Water them.\n"
	if note, err = cn.CreateQuicknote(alice, "water", &text, ""); err != nil {
		t.Fatal(err)
	}
	writersLand(t, cn, "alice", "notes.md", "# Notes\n\nSee [["+note+"]].\n", false)
	moved, _, err := cn.MoveQuicknote(alice, note, "", "watering", false, "", digestOf(cn.CheckQuicknoteMove(alice, note, "watering", "")))
	if err != nil || moved != "watering" || !strings.Contains(pageWritesText(t, cn, moved), "Water them.") || pageWritesText(t, cn, note) != "" {
		t.Fatalf("move: %q, %v, %q", moved, err, pageWritesText(t, cn, moved))
	}
	if got := pageWritesText(t, cn, "notes"); !strings.Contains(got, "[[watering") {
		t.Errorf("the link to the note: %q", got)
	}
}

// On SQLite a page is renamed, a page's link to it following.
func TestOnSQLiteAPageIsRenamedItsLinksFollowing(t *testing.T) {
	cn, _, _ := pageWritesWiki(t)
	writersLand(t, cn, "alice", "plan.md", "# Plan\n\nSee [[notes]].\n", false)
	if _, _, err := cn.CheckRename(access.AsUser("alice"), "notes", "journal", ""); err != nil {
		t.Fatalf("check: %v", err)
	}
	if _, _, err := cn.RenamePageOp(access.AsUser("alice"), "notes", "journal", "", ""); err != nil {
		t.Fatalf("rename: %v", err)
	}
	if pageWritesText(t, cn, "journal") != "# Notes\n\nOne.\n" || pageWritesText(t, cn, "notes") != "" {
		t.Errorf("journal %q, notes %q", pageWritesText(t, cn, "journal"), pageWritesText(t, cn, "notes"))
	}
	if got := pageWritesText(t, cn, "plan"); !strings.Contains(got, "[[journal") {
		t.Errorf("the link: %q", got)
	}
}

// On SQLite a page's change is undone, as on git.
func TestOnSQLiteAPagesChangeIsUndone(t *testing.T) {
	cn, _, _ := pageWritesWiki(t)
	alice := access.AsUser("alice")
	if _, _, _, err := cn.ChangePageOp(alice, "notes", "Replace", "", func(string) (string, error) { return "# Notes\n\nTwo.\n", nil }); err != nil {
		t.Fatal(err)
	}
	log, err := cn.GitLog(filepath.Join(cn.Cfg.Data, "notes.md"), 1)
	if err != nil || len(log) != 1 {
		t.Fatalf("%d versions (%v)", len(log), err)
	}
	if _, err := cn.UndoChangesOp(alice, []string{log[0].Sha}, "", nil); err != nil || pageWritesText(t, cn, "notes") != "# Notes\n\nOne.\n" {
		t.Errorf("undo: %v, %q", err, pageWritesText(t, cn, "notes"))
	}
}

// On SQLite an import lands its pages in its folder and links its index
// from the home page, made first where it isn't there.
func TestOnSQLiteAnImportLandsWithItsHome(t *testing.T) {
	cn, _, _ := pageWritesWiki(t)
	alice := access.AsUser("alice")
	if _, err := cn.ImportOp(alice, "vault", moveVaultPlan("vault"), moveVaultFiles, "My Vault", ""); err != nil {
		t.Fatalf("import: %v", err)
	}
	if pageWritesText(t, cn, "vault/garden") == "" || pageWritesText(t, cn, "vault/deep/notes") == "" {
		t.Error("the import's pages aren't there")
	}
	if home := pageWritesText(t, cn, "index"); !strings.Contains(home, "My Vault") {
		t.Errorf("the home page: %q", home)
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

// The guided folders the store could list are given with its Skipped: a
// list shown keeps what it was handed.
func TestGuidedFoldersGivesWhatItFoundBesideASkip(t *testing.T) {
	cn := writersOnSQLiteAs(t, func(s storage.Store) storage.Store { return guidedFoldersSkipping{s} })
	writersLand(t, cn, "alice", "a/AGENTS.md", "# A\n", false)
	got, err := cn.GuidedFolders()
	var skipped *storage.Skipped
	if !errors.As(err, &skipped) || !slices.Contains(got, "a") {
		t.Errorf("%v, %v; want a with the Skipped", got, err)
	}
}

// pageWritesMovesGarden: pageWritesWiki with bob's page spaces/garden/p,
// alice's private page home, and garden's guide pulling in its page new
// (not there yet), which bob, who writes the space but not its guides,
// may not make.
func pageWritesMovesGarden(t *testing.T) (cn *Content, fail *bool) {
	t.Helper()
	cn, fail, _ = pageWritesWiki(t)
	writersLand(t, cn, "bob", "spaces/garden/p.md", "# P\n", false)
	writersLand(t, cn, "alice", "spaces/garden/AGENTS.md", "# Guide\n\n@new.md\n", false)
	writersLand(t, cn, "alice", "spaces/~/alice/home.md", "# Home\n", false)
	cn.ForgetGuideReadings([]string{filepath.Join(cn.WikiRoot(), "spaces/garden/AGENTS.md")})
	return cn, fail
}

// On SQLite bob may not rename his page, nor move his note, onto the name
// the guide pulls in, nor into alice's private folder: refused, nothing
// moved.
func TestOnSQLiteAMoveOntoAGuidesPullOrIntoAnothersFolderIsRefused(t *testing.T) {
	cn, _ := pageWritesMovesGarden(t)
	bob := access.AsUser("bob")
	text := "Bob's note.\n"
	note, err := cn.CreateQuicknote(bob, "bn", &text, "")
	if err != nil {
		t.Fatal(err)
	}
	// The checks alone, before any landing: the guide's pull refused as a
	// guide's page bob may not write (ReadOnly), not asked as a move to
	// another space; alice's folder as hers (CanWrite), not asked either.
	for what, err := range map[string]error{
		"rename onto the guide's pull":     pageWritesErr(cn.CheckRename(bob, "spaces/garden/p", "spaces/garden/new", "")),
		"note moved onto the guide's pull": cn.CheckQuicknoteMove(bob, note, "spaces/garden/new", ""),
	} {
		if !pageWritesRefused(err, refusal.RefusedReadOnly) {
			t.Errorf("bob's %s, checked: %v; want the guide's refusal", what, err)
		}
	}
	for what, err := range map[string]error{
		"rename onto the guide's pull":     pageWritesErr(cn.RenamePageOp(bob, "spaces/garden/p", "spaces/garden/new", "", "x")),
		"rename into alice's folder":       pageWritesErr(cn.RenamePageOp(bob, "spaces/garden/p", "spaces/~/alice/stolen", "", "x")),
		"note moved onto the guide's pull": pageWritesErr(cn.MoveQuicknote(bob, note, "spaces/garden", "new", false, "", "x")),
		"note moved into alice's folder":   pageWritesErr(cn.MoveQuicknote(bob, note, "spaces/~/alice", "stolen", false, "", "x")),
	} {
		if err == nil || strings.Contains(what, "alice's") && !strings.Contains(err.Error(), "another user's") {
			t.Errorf("bob's %s: %v; want it refused, alice's folder as another user's", what, err)
		}
	}
	if pageWritesText(t, cn, "spaces/garden/p") != "# P\n" || pageWritesText(t, cn, note) != "Bob's note.\n" ||
		pageWritesText(t, cn, "spaces/garden/new") != "" || pageWritesText(t, cn, "spaces/~/alice/stolen") != "" {
		t.Error("a page or the note moved")
	}
}

// On SQLite a change is not undone by who can't write its page: vera, a
// viewer, nor bob on a page garden's guide pulls in.
func TestOnSQLiteAnUndoByWhoCantWriteThePageIsRefused(t *testing.T) {
	cn, _ := pageWritesMovesGarden(t)
	writersLand(t, cn, "alice", "spaces/garden/new.md", "# New\n\nOne.\n", false)
	writersLand(t, cn, "alice", "spaces/garden/new.md", "# New\n\nTwo.\n", false)
	log, err := cn.GitLog(filepath.Join(cn.Cfg.Data, "spaces/garden/new.md"), 1)
	if err != nil || len(log) != 1 {
		t.Fatalf("%d versions (%v)", len(log), err)
	}
	for _, who := range []string{"vera", "bob"} {
		if _, err := cn.UndoChangesOp(access.AsUser(who), []string{log[0].Sha}, "", nil); err == nil {
			t.Errorf("%s's undo: not refused", who)
		}
	}
	if got := pageWritesText(t, cn, "spaces/garden/new"); got != "# New\n\nTwo.\n" {
		t.Errorf("the page after the refused undos: %q", got)
	}
}

// On SQLite, where the store can't say whether a page is there, a note
// isn't made or appended: the store's error, nothing written.
func TestOnSQLiteANoteWhereThePageCantBeLookedAtIsRefused(t *testing.T) {
	cn, fail := pageWritesMovesGarden(t)
	alice := access.AsUser("alice")
	note, err := cn.CreateQuicknote(alice, "beans", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	*fail = true
	for what, op := range map[string]func() error{
		"a note": func() error { _, err := cn.CreateQuicknote(alice, "more", nil, ""); return err },
		"an append": func() error {
			_, err := cn.AppendAsked(alice, note, cn.PagePathKey(note), "notes", "Beans")
			return err
		},
	} {
		if err := op(); !errors.Is(err, errPageWritesFailing) {
			t.Errorf("%s: %v; want the store's error", what, err)
		}
	}
	*fail = false
	if pageWritesText(t, cn, "notes") != "# Notes\n\nOne.\n" || pageWritesText(t, cn, note) == "" {
		t.Error("a page was written")
	}
	err = cn.PageStore().Names(context.Background(), storage.Whole(), func(slug string) bool {
		if strings.Contains(slug, "more") {
			t.Errorf("the note %s was made", slug)
		}
		return true
	})
	if err != nil {
		t.Fatal(err)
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

// On SQLite, where the store can't say whether a page is at the new name
// (the page itself looked at), a rename isn't made: the store's error, not
// read as no page there.
func TestOnSQLiteARenameWhereTheNewNameCantBeLookedAtIsRefused(t *testing.T) {
	failing := new(string)
	cn := writersOnSQLiteAs(t, func(s storage.Store) storage.Store { return pageWritesMovesStatFails{Store: s, slug: failing} })
	configTake(t, cn, entriesUser("alice", ""))
	writersLand(t, cn, "alice", "notes.md", "# Notes\n\nOne.\n", false)
	*failing = "journal"
	if err := pageWritesErr(cn.RenamePageOp(access.AsUser("alice"), "notes", "journal", "", "")); !errors.Is(err, errPageWritesFailing) {
		t.Errorf("the rename: %v; want the store's error", err)
	}
	*failing = ""
	if pageWritesText(t, cn, "notes") != "# Notes\n\nOne.\n" || pageWritesText(t, cn, "journal") != "" {
		t.Error("the page was renamed")
	}
}
