package pages

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
)

// On SQLite a note is made, appended to a page, and moved into the wiki,
// a page's link to it following.
func TestOnSQLiteANoteIsMadeAppendedAndMoved(t *testing.T) {
	cn, _, _ := pageWritesWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	alice := access.AsUser("alice")
	text := "Plant the beans.\n"
	note, err := cn.CreateQuicknote(ph, alice, "beans", &text, "")
	if err != nil || !strings.Contains(accesstest.PageIfThere(t, cn.Access, note), "Plant the beans.") {
		t.Fatalf("note %q: %v, %q", note, err, accesstest.PageIfThere(t, cn.Access, note))
	}
	if _, _, _, err := cn.AppendQuicknote(ph, alice, note, "main/notes", "Beans", "", noteAcrossAppendYes(cn, alice, note, "main/notes", "Beans")); err != nil {
		t.Fatalf("append: %v", err)
	}
	if got := accesstest.PageIfThere(t, cn.Access, "main/notes"); !strings.Contains(got, "## Beans") || !strings.Contains(got, "Plant the beans.") || accesstest.PageIfThere(t, cn.Access, note) != "" {
		t.Errorf("after the append: notes %q, the note %q", got, accesstest.PageIfThere(t, cn.Access, note))
	}
	text = "Water them.\n"
	if note, err = cn.CreateQuicknote(ph, alice, "water", &text, ""); err != nil {
		t.Fatal(err)
	}
	accesstest.LandEdit(t, cn.Access, "alice", "main/notes.md", "# Notes\n\nSee [[/"+note+"]].\n", false)
	moved, _, err := cn.MoveQuicknote(ph, alice, note, "main", "watering", false, "", sharedtest.DigestOf(cn.CheckQuicknoteMove(alice, note, "main/watering", "")))
	if err != nil || moved != "main/watering" || !strings.Contains(accesstest.PageIfThere(t, cn.Access, moved), "Water them.") || accesstest.PageIfThere(t, cn.Access, note) != "" {
		t.Fatalf("move: %q, %v, %q", moved, err, accesstest.PageIfThere(t, cn.Access, moved))
	}
	if got := accesstest.PageIfThere(t, cn.Access, "main/notes"); !strings.Contains(got, "[[/main/watering]]") {
		t.Errorf("the link to the note: %q", got)
	}
}

// On SQLite a page is renamed, a page's link to it following.
func TestOnSQLiteAPageIsRenamedItsLinksFollowing(t *testing.T) {
	cn, _, _ := pageWritesWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	accesstest.LandEdit(t, cn.Access, "alice", "main/plan.md", "# Plan\n\nSee [[notes]].\n", false)
	if _, _, err := cn.CheckRename(access.AsUser("alice"), "main/notes", "main/journal", ""); err != nil {
		t.Fatalf("check: %v", err)
	}
	if _, _, err := cn.RenamePageOp(ph, access.AsUser("alice"), "main/notes", "main/journal", "", ""); err != nil {
		t.Fatalf("rename: %v", err)
	}
	if accesstest.PageIfThere(t, cn.Access, "main/journal") != "# Notes\n\nOne.\n" || accesstest.PageIfThere(t, cn.Access, "main/notes") != "" {
		t.Errorf("journal %q, notes %q", accesstest.PageIfThere(t, cn.Access, "main/journal"), accesstest.PageIfThere(t, cn.Access, "main/notes"))
	}
	if got := accesstest.PageIfThere(t, cn.Access, "main/plan"); !strings.Contains(got, "[[journal") {
		t.Errorf("the link: %q", got)
	}
}

// On SQLite an import lands its pages in its folder and links its index
// from the home page, made first where it isn't there.
func TestOnSQLiteAnImportLandsWithItsHome(t *testing.T) {
	cn, _, _ := pageWritesWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	alice := access.AsUser("alice")
	if _, err := cn.ImportOp(ph, alice, "main/vault", moveVaultPlan("main/vault"), moveVaultFiles, "My Vault", ""); err != nil {
		t.Fatalf("import: %v", err)
	}
	for _, slug := range []string{"main/vault/garden", "main/vault/deep/notes"} {
		if accesstest.PageIfThere(t, cn.Access, slug) == "" {
			t.Errorf("the import's page %s isn't there", slug)
		}
	}
	if home := accesstest.PageIfThere(t, cn.Access, "main/index"); !strings.Contains(home, "My Vault") {
		t.Errorf("the home page: %q", home)
	}
}

// The guided folders the store could list are given where it skipped a
// folder: a list shown keeps what it was handed, no part of the wiki unread.
func TestGuidedFoldersGivesWhatItFoundBesideASkip(t *testing.T) {
	cn := writersOnSQLiteAs(t, func(s storage.Store) storage.Store { return guidedFoldersSkipping{s} })
	accesstest.LandEdit(t, cn.Access, "alice", "main/a/AGENTS.md", "# A\n", false)
	got, unread, err := cn.GuidedFolders(access.AsUser("alice"))
	if err != nil || unread || !slices.Contains(got, "main/a") {
		t.Errorf("%v, %v; want main/a", got, err)
	}
}

// On SQLite bob may not rename his page, nor move his note, onto a
// guide's name in garden, where he writes but owns nothing, nor into alice's private folder: refused, nothing
// moved.
func TestOnSQLiteAMoveOntoAGuidesNameOrIntoAnothersFolderIsRefused(t *testing.T) {
	cn, _ := pageWritesMovesGarden(t)
	ph := sharedtest.HoldPages(t, cn)
	bob := access.AsUser("bob")
	text := "Bob's note.\n"
	note, err := cn.CreateQuicknote(ph, bob, "bn", &text, "")
	if err != nil {
		t.Fatal(err)
	}
	// The checks alone, before any landing: the guide's name refused as a
	// page bob may not write (ReadOnly), not asked as a move to
	// another space; alice's folder as hers (CanWrite), not asked either.
	for what, err := range map[string]error{
		"rename onto a guide's name":     pageWritesErr(cn.CheckRename(bob, layouttest.Space("garden", "p"), layouttest.Space("garden", "AGENTS"), "")),
		"note moved onto a guide's name": cn.CheckQuicknoteMove(bob, note, layouttest.Space("garden", "AGENTS"), ""),
	} {
		if !pageWritesRefused(err, refusal.RefusedReadOnly) {
			t.Errorf("bob's %s, checked: %v; want the guide's refusal", what, err)
		}
	}
	for what, err := range map[string]error{
		"rename onto a guide's name":     pageWritesErr(cn.RenamePageOp(ph, bob, layouttest.Space("garden", "p"), layouttest.Space("garden", "AGENTS"), "", "x")),
		"rename into alice's folder":     pageWritesErr(cn.RenamePageOp(ph, bob, layouttest.Space("garden", "p"), layouttest.Own("alice", "stolen"), "", "x")),
		"note moved onto a guide's name": pageWritesErr(cn.MoveQuicknote(ph, bob, note, layouttest.Space("garden"), "AGENTS", false, "", "x")),
		"note moved into alice's folder": pageWritesErr(cn.MoveQuicknote(ph, bob, note, layouttest.Own("alice"), "stolen", false, "", "x")),
	} {
		if err == nil || strings.Contains(what, "alice's") && !strings.Contains(err.Error(), msgFolderNotYours.With().String()) {
			t.Errorf("bob's %s: %v; want it refused, alice's folder as in no space of his", what, err)
		}
	}
	if accesstest.PageIfThere(t, cn.Access, layouttest.Space("garden", "p")) != "# P\n" || accesstest.PageIfThere(t, cn.Access, note) != "Bob's note.\n" ||
		accesstest.PageIfThere(t, cn.Access, layouttest.Space("garden", "AGENTS")) != "" || accesstest.PageIfThere(t, cn.Access, layouttest.Own("alice", "stolen")) != "" {
		t.Error("a page or the note moved")
	}
}

// On SQLite, where the store can't say whether a page is there, a note
// isn't made or appended: the store's error, nothing written.
func TestOnSQLiteANoteWhereThePageCantBeLookedAtIsRefused(t *testing.T) {
	cn, fail := pageWritesMovesGarden(t)
	ph := sharedtest.HoldPages(t, cn)
	alice := access.AsUser("alice")
	note, err := cn.CreateQuicknote(ph, alice, "beans", nil, "")
	if err != nil {
		t.Fatal(err)
	}
	*fail = true
	for what, op := range map[string]func() error{
		"a note": func() error { _, err := cn.CreateQuicknote(ph, alice, "more", nil, ""); return err },
		"an append": func() error {
			_, err := cn.appendAsked(alice, note, cn.PagePathKey(note), "main/notes", "Beans", "")
			return err
		},
	} {
		if err := op(); !errors.Is(err, errPageWritesFailing) {
			t.Errorf("%s: %v; want the store's error", what, err)
		}
	}
	*fail = false
	if accesstest.PageIfThere(t, cn.Access, "main/notes") != "# Notes\n\nOne.\n" || accesstest.PageIfThere(t, cn.Access, note) == "" {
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

// On SQLite, where the store can't say whether a page is at the new name
// (the page itself looked at), a rename isn't made: the store's error, not
// read as no page there.
func TestOnSQLiteARenameWhereTheNewNameCantBeLookedAtIsRefused(t *testing.T) {
	failing := new(string)
	cn := writersOnSQLiteAs(t, func(s storage.Store) storage.Store { return pageWritesMovesStatFails{Store: s, slug: failing} })
	ph := sharedtest.HoldPages(t, cn)
	accesstest.TakeConfig(t, cn.Access, storetest.EntriesUser("alice", ""))
	accesstest.LandEdit(t, cn.Access, "alice", "main/notes.md", "# Notes\n\nOne.\n", false)
	*failing = "main/journal"
	if err := pageWritesErr(cn.RenamePageOp(ph, access.AsUser("alice"), "main/notes", "main/journal", "", "")); !errors.Is(err, errPageWritesFailing) {
		t.Errorf("the rename: %v; want the store's error", err)
	}
	*failing = ""
	if accesstest.PageIfThere(t, cn.Access, "main/notes") != "# Notes\n\nOne.\n" || accesstest.PageIfThere(t, cn.Access, "main/journal") != "" {
		t.Error("the page was renamed")
	}
}
