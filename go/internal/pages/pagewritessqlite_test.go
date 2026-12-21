package pages

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// A page a space's guide pulls in ("@notes.md") is a guide's page on
// SQLite as on git: bob, who writes in the space but not its guides, may
// not change it, make one not there yet, restore, delete or bring back a
// deleted one; alice, who owns the space, may change it.
func TestOnSQLiteAGuidesPulledPageIsAGuidePage(t *testing.T) {
	cn, _, _ := pageWritesWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	writersLand(t, cn, "alice", layouttest.Space("garden", "main/notes.md"), "# Notes\n\nOne.\n", false)
	writersLand(t, cn, "alice", layouttest.Space("garden", "main/notes.md"), "# Notes\n\nKept.\n", false)
	writersLand(t, cn, "alice", layouttest.Space("garden", "main/gone.md"), "# Gone\n", false)
	if _, err := cn.LandWrites(context.Background(), store.Landing{User: "alice", Message: "Delete gone", Writes: []storage.Write{{Rel: layouttest.Space("garden", "main/gone.md")}}}); err != nil {
		t.Fatal(err)
	}
	writersLand(t, cn, "alice", layouttest.Space("garden", "AGENTS.md"), "# Guide\n\n@notes.md\n@new.md\n@gone.md\n", false)
	notes, _ := cn.GitLog(filepath.Join(cn.Cfg.Data, layouttest.Space("garden", "main/notes.md")), 10)
	gone, _ := cn.GitLog(filepath.Join(cn.Cfg.Data, layouttest.Space("garden", "main/gone.md")), 1)
	if len(notes) != 2 || len(gone) != 1 {
		t.Fatalf("versions: notes %d, gone %d", len(notes), len(gone))
	}
	cn.ForgetGuideReadings([]string{filepath.Join(cn.WikiRoot(), layouttest.Space("garden", "AGENTS.md"))})
	if !cn.GuidePage(layouttest.Space("garden", "notes")) {
		t.Error("the page the guide pulls in isn't a guide page")
	}
	if cn.CanWrite(access.AsUser("bob"), layouttest.Space("garden", "notes")) || !cn.CanWrite(access.AsUser("alice"), layouttest.Space("garden", "notes")) {
		t.Error("bob may write the guide's page, or alice may not")
	}
	_, _, _, err := cn.ChangePageOp(ph, access.AsUser("bob"), layouttest.Space("garden", "notes"), "Replace", "", func(string) (string, error) { return "# Notes\n\nBob's.\n", nil })
	if err == nil || pageWritesText(t, cn, layouttest.Space("garden", "notes")) != "# Notes\n\nKept.\n" {
		t.Errorf("bob's change of the guide's page: %v, %q", err, pageWritesText(t, cn, layouttest.Space("garden", "notes")))
	}
	bob := access.AsUser("bob")
	for what, err := range map[string]error{
		"create":         cn.CreatePageOp(ph, bob, layouttest.Space("garden", "new"), "# New\n", ""),
		"restore":        pageWritesErr(cn.RestorePageOp(ph, bob, layouttest.Space("garden", "notes"), string(notes[1].Sha.ID), "")),
		"delete":         pageWritesErr(cn.DeletePageOp(ph, bob, layouttest.Space("garden", "notes"), "")),
		"restore delete": pageWritesErr(cn.RestoreDeletedOp(ph, bob, layouttest.Space("garden", "gone"), string(gone[0].Sha.ID), "")),
	} {
		if err == nil {
			t.Errorf("bob's %s of a page the guide pulls in: not refused", what)
		}
	}
	for slug, want := range map[string]string{layouttest.Space("garden", "notes"): "# Notes\n\nKept.\n", layouttest.Space("garden", "new"): "", layouttest.Space("garden", "gone"): ""} {
		if got := pageWritesText(t, cn, slug); got != want {
			t.Errorf("%s after bob's writes: %q, want %q", slug, got, want)
		}
	}
}

// On SQLite a page is deleted, replaced, made and set aside by its name:
// no "No page" for having no file.
func TestOnSQLiteAPageIsChangedByItsName(t *testing.T) {
	cn, _, _ := pageWritesWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	alice := access.AsUser("alice")
	if _, _, _, err := cn.ChangePageOp(ph, alice, "main/notes", "Replace", "", func(string) (string, error) { return "# Notes\n\nTwo.\n", nil }); err != nil || pageWritesText(t, cn, "main/notes") != "# Notes\n\nTwo.\n" {
		t.Errorf("replace: %v, %q", err, pageWritesText(t, cn, "main/notes"))
	}
	if err := cn.CreatePageOp(ph, alice, "main/fresh", "# Fresh\n", ""); err != nil || pageWritesText(t, cn, "main/fresh") != "# Fresh\n" {
		t.Errorf("create: %v, %q", err, pageWritesText(t, cn, "main/fresh"))
	}
	if err := cn.CreatePageOp(ph, alice, "main/fresh", "# Over\n", ""); !pageWritesRefused(err, refusal.RefusedExists) || pageWritesText(t, cn, "main/fresh") != "# Fresh\n" {
		t.Errorf("create over a page: %v, %q; want refused as there, kept", err, pageWritesText(t, cn, "main/fresh"))
	}
	s, err := cn.EditorRead("main/notes")
	if err != nil {
		t.Fatal(err)
	}
	if err := cn.SetAsideOp(ph, alice, s, "# Notes\n\nMine.\n", "# Notes\n\nTwo.\n"); err != nil || pageWritesText(t, cn, "main/notes") != "# Notes\n\nTwo.\n" {
		t.Errorf("set aside: %v, %q", err, pageWritesText(t, cn, "main/notes"))
	}
	if log, err := cn.GitLog(filepath.Join(cn.Cfg.Data, "main/notes.md"), 10); err != nil || len(log) != 4 {
		t.Errorf("notes' versions after the set aside: %d (%v), want 4", len(log), err)
	}
	if _, err := cn.DeletePageOp(ph, alice, "main/fresh", ""); err != nil || pageWritesText(t, cn, "main/fresh") != "" {
		t.Errorf("delete: %v, %q", err, pageWritesText(t, cn, "main/fresh"))
	}
}

// A page made after the new page's look and before its landing is not
// written over: refused as there, its text kept.
func TestOnSQLiteANewPageIsNotWrittenOverAPageMadeMeanwhile(t *testing.T) {
	cn, _, inner := pageWritesWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	hand := "# Fresh\n\nMade meanwhile.\n"
	cn.Steps = func(step store.Step, l store.Landing) error {
		if step == store.StepCommit && strings.HasPrefix(l.Message, "Create fresh") {
			_, err := (*inner).Land(context.Background(), storage.Landing{User: "bob", Message: "Create fresh", Writes: []storage.Write{{Rel: "main/fresh.md", Text: &hand}}})
			return err
		}
		return nil
	}
	err := cn.CreatePageOp(ph, access.AsUser("alice"), "main/fresh", "# Fresh\n\nAlice's.\n", "")
	cn.Steps = nil
	if !pageWritesRefused(err, refusal.RefusedExists) || pageWritesText(t, cn, "main/fresh") != hand {
		t.Errorf("%v, %q; want refused as there, the page made meanwhile kept", err, pageWritesText(t, cn, "main/fresh"))
	}
}

// On SQLite a page goes back to an older version, and a deleted page
// comes back.
func TestOnSQLiteAPageIsRestored(t *testing.T) {
	cn, _, _ := pageWritesWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	alice := access.AsUser("alice")
	writersLand(t, cn, "alice", "main/notes.md", "# Notes\n\nTwo.\n", false)
	log, err := cn.GitLog(filepath.Join(cn.Cfg.Data, "main/notes.md"), 10)
	if err != nil || len(log) != 2 {
		t.Fatalf("%d versions (%v)", len(log), err)
	}
	if _, _, err := cn.RestorePageOp(ph, alice, "main/notes", string(log[1].Sha.ID), ""); err != nil || pageWritesText(t, cn, "main/notes") != "# Notes\n\nOne.\n" {
		t.Errorf("restore: %v, %q", err, pageWritesText(t, cn, "main/notes"))
	}
	if _, err := cn.DeletePageOp(ph, alice, "main/notes", ""); err != nil {
		t.Fatal(err)
	}
	log, err = cn.GitLog(filepath.Join(cn.Cfg.Data, "main/notes.md"), 1)
	if err != nil || len(log) != 1 {
		t.Fatalf("%d versions (%v)", len(log), err)
	}
	if _, err := cn.RestoreDeletedOp(ph, alice, "main/notes", string(log[0].Sha.ID), ""); err != nil || pageWritesText(t, cn, "main/notes") != "# Notes\n\nOne.\n" {
		t.Errorf("restore deleted: %v, %q", err, pageWritesText(t, cn, "main/notes"))
	}
}

// On SQLite a restore over a page holding another writer's text not yet
// in a version commits that text first, in its writer's name, then lands
// the version: four versions, the text kept in the history, the page at
// the version restored (KeepPending's commit doesn't move the stamp the
// restore rests on).
func TestOnSQLiteARestoreCommitsThePendingTextFirst(t *testing.T) {
	cn, _, _ := pageWritesWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	writersLand(t, cn, "alice", "main/notes.md", "# Notes\n\nTwo.\n", false)
	writersLand(t, cn, "bob", "main/notes.md", "# Notes\n\nBob's, not yet in a version.\n", true)
	path := filepath.Join(cn.Cfg.Data, "main/notes.md")
	log, err := cn.GitLog(path, 10)
	if err != nil || len(log) != 2 {
		t.Fatalf("%d versions (%v)", len(log), err)
	}
	_, kept, err := cn.RestorePageOp(ph, access.AsUser("alice"), "main/notes", string(log[1].Sha.ID), "")
	if err != nil || !kept || pageWritesText(t, cn, "main/notes") != "# Notes\n\nOne.\n" {
		t.Fatalf("restore: %v, kept %v, %q", err, kept, pageWritesText(t, cn, "main/notes"))
	}
	log, err = cn.GitLog(path, 10)
	if err != nil || len(log) != 4 || log[1].Author != "bob" || log[0].Author != "alice" {
		t.Fatalf("versions after the restore: %d (%v)", len(log), err)
	}
	if text, ok := pageWritesVersion(t, cn, path, log, string(log[1].Sha.ID)); !ok || text != "# Notes\n\nBob's, not yet in a version.\n" {
		t.Errorf("bob's text in its version: %q", text)
	}
}

// On SQLite a user's private home is made at their first visit, and a
// viewer is told a shared page is read-only to them, as on git.
func TestOnSQLiteAHomeIsMadeAndAViewerToldReadOnly(t *testing.T) {
	cn, _, _ := pageWritesWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	slug, err := cn.EnsurePrivateHome(ph, access.AsUser("alice"), "")
	if err != nil || slug == "" || pageWritesText(t, cn, slug) == "" {
		t.Errorf("alice's home %q: %v, not made", slug, err)
	}
	_, _, _, err = cn.ChangePageOp(ph, access.AsUser("vera"), "main/notes", "Replace", "", func(string) (string, error) { return "x", nil })
	if !pageWritesRefused(err, refusal.RefusedReadOnly) {
		t.Errorf("vera's change: %v; want refused as read-only", err)
	}
}

// On SQLite a missing page's link is pointed at the page of its name in
// a space, and a space's page's bare link to a page not there stays as
// it is: on a repository per space it is in the page's space already.
func TestOnSQLiteLinksArePointed(t *testing.T) {
	cn, _, _ := pageWritesWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	writersLand(t, cn, "alice", layouttest.Space("garden", "plan.md"), "# Plan\n", false)
	writersLand(t, cn, "alice", "main/notes.md", "# Notes\n\nSee [[plan]].\n", false)
	if err := cn.RelinkOp(ph, &shared.Req{User: access.AsUser("alice")}, "main/notes", "plan", layouttest.Space("garden", "plan")); err != nil || !strings.Contains(pageWritesText(t, cn, "main/notes"), layouttest.Space("garden", "plan")) {
		t.Errorf("relink: %v, %q", err, pageWritesText(t, cn, "main/notes"))
	}
	if text, _ := cn.pointIntoSpace(layouttest.Space("garden", "notes"), "# Notes\n\nSee [[idea]].\n"); text != "# Notes\n\nSee [[idea]].\n" {
		t.Errorf("a space page's link to a page not there: %q", text)
	}
}

// On SQLite bob, who writes in garden but not its guides, may not commit
// the text its guide holds uncommitted (CommitFile, which the web asks
// its own mayCommit before: a second guard); alice may.
func TestOnSQLiteAGuidesPendingTextIsCommittedByItsWriterAlone(t *testing.T) {
	cn, _, _ := pageWritesWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	writersLand(t, cn, "alice", layouttest.Space("garden", "AGENTS.md"), "# Guide\n", false)
	writersLand(t, cn, "alice", layouttest.Space("garden", "AGENTS.md"), "# Guide\n\nMore.\n", true)
	path := filepath.Join(cn.Cfg.Data, layouttest.Space("garden", "AGENTS.md"))
	if err := cn.CommitFile(ph, access.AsUser("bob"), layouttest.Space("garden", "AGENTS.md")); err == nil {
		t.Error("bob committed the guide's pending text")
	}
	if log, _ := cn.GitLog(path, 10); len(log) != 1 {
		t.Errorf("%d versions after bob's commit, want 1", len(log))
	}
	if err := cn.CommitFile(ph, access.AsUser("alice"), layouttest.Space("garden", "AGENTS.md")); err != nil {
		t.Errorf("alice's commit: %v", err)
	}
}

// Where the store can't say whether the page is there, each write
// returns its error, nothing landed: never "not there".
func TestOnSQLiteAPageThatCantBeLookedAtIsNoWrite(t *testing.T) {
	cn, fail, _ := pageWritesWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	alice := access.AsUser("alice")
	writersLand(t, cn, "alice", "main/gone.md", "# Gone\n", false)
	if _, err := cn.LandWrites(context.Background(), store.Landing{User: "alice", Message: "Delete gone", Writes: []storage.Write{{Rel: "main/gone.md"}}}); err != nil {
		t.Fatal(err)
	}
	log, err := cn.GitLog(filepath.Join(cn.Cfg.Data, "main/gone.md"), 1)
	if err != nil || len(log) != 1 {
		t.Fatalf("%d versions (%v)", len(log), err)
	}
	*fail = true
	for what, op := range map[string]func() error{
		"a change": func() error { _, err := cn.WritablePage(alice, "main/notes"); return err },
		"a new page": func() error {
			_, err := cn.pageToWrite(alice, PageWrite{Slug: "main/fresh", Text: "# Fresh\n", IsNew: true})
			return err
		},
		"a home": func() error {
			_, err := cn.makeHomeIn(ph, alice, "main/fresh", "# Fresh\n", cn.PageStore(), false)
			return err
		},
		"a deleted page": func() error {
			_, err := cn.RestoreDeletedOp(ph, alice, "main/gone", string(log[0].Sha.ID), "")
			return err
		},
	} {
		if err := op(); !errors.Is(err, errPageWritesFailing) {
			t.Errorf("%s: %v; want the store's error", what, err)
		}
	}
	*fail = false
	if pageWritesText(t, cn, "main/fresh") != "" || pageWritesText(t, cn, "gone") != "" {
		t.Error("a page landed")
	}
}
