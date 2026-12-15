package content

// The page writes on a wiki kept in the SQLite store, which keeps no page
// as a file: each gate asks a page's name of the store (PagePathKey,
// PageNamed), never whether a file is there; whether the page is there is
// the store's answer, its error returned, never "not there".

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/history"
	"zonewiki/internal/pages"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// pageWritesWiki: writersOnSQLite with alice, who owns the space garden,
// bob, an editor who writes in it, and vera, a viewer; the page notes
// (main space) committed by alice. fail: the store's Stat fails while set
// (pageWritesFailing); inner: the store under the double, to land on
// beside the wiki's own landings.
func pageWritesWiki(t *testing.T) (cn *Content, fail *bool, inner *storage.Store) {
	t.Helper()
	fail, inner = new(bool), new(storage.Store)
	cn = writersOnSQLiteAs(t, func(s storage.Store) storage.Store {
		*inner = s
		return pageWritesFailing{Store: s, fail: fail}
	})
	configTake(t, cn, entriesUser("alice", "")+entriesUser("bob", "")+entriesUser("vera", "role = viewer\n"))
	writeSpace(t, cn, "garden", "members = alice:owns, bob:writes, vera:reads\n")
	writersLand(t, cn, "alice", "notes.md", "# Notes\n\nOne.\n", false)
	return cn, fail, inner
}

// pageWritesFailing: a store whose Stat fails while *fail is set.
type pageWritesFailing struct {
	storage.Store
	fail *bool
}

// errPageWritesFailing: what pageWritesFailing's Stat fails with.
var errPageWritesFailing = errors.New("the page can't be looked at")

// Stat: errPageWritesFailing while *fail is set, else the store's.
func (f pageWritesFailing) Stat(ctx context.Context, slug string) (storage.PageInfo, error) {
	if *f.fail {
		return storage.PageInfo{}, errPageWritesFailing
	}
	return f.Store.Stat(ctx, slug)
}

// Close: the store's.
func (f pageWritesFailing) Close() error { return f.Store.(interface{ Close() error }).Close() }

// pageWritesText: the page slug's text in the store, "" where it isn't
// there.
func pageWritesText(t *testing.T, cn *Content, slug string) string {
	t.Helper()
	text, _, err := cn.PageStore().Read(context.Background(), slug)
	if err != nil && !errors.Is(err, storage.ErrNotExist) {
		t.Fatal(err)
	}
	return text
}

// pageWritesErr: the error of an operation's answer, its other values
// dropped.
func pageWritesErr(v ...any) error {
	err, _ := v[len(v)-1].(error)
	return err
}

// pageWritesRefused: err is a refusal of kind.
func pageWritesRefused(err error, kind refusal.Refusal) bool {
	r, ok := refusal.RefusalOf(err)
	return ok && r.Kind == kind
}

// A page a space's guide pulls in ("@notes.md") is a guide's page on
// SQLite as on git: bob, who writes in the space but not its guides, may
// not change it, make one not there yet, restore, delete or bring back a
// deleted one; alice, who owns the space, may change it.
func TestOnSQLiteAGuidesPulledPageIsAGuidePage(t *testing.T) {
	cn, _, _ := pageWritesWiki(t)
	writersLand(t, cn, "alice", "spaces/garden/notes.md", "# Notes\n\nOne.\n", false)
	writersLand(t, cn, "alice", "spaces/garden/notes.md", "# Notes\n\nKept.\n", false)
	writersLand(t, cn, "alice", "spaces/garden/gone.md", "# Gone\n", false)
	if _, err := cn.LandWrites(context.Background(), store.Landing{User: "alice", Message: "Delete gone", Writes: []storage.Write{{Rel: "spaces/garden/gone.md"}}}); err != nil {
		t.Fatal(err)
	}
	writersLand(t, cn, "alice", "spaces/garden/AGENTS.md", "# Guide\n\n@notes.md\n@new.md\n@gone.md\n", false)
	notes, _ := cn.GitLog(filepath.Join(cn.Cfg.Data, "spaces/garden/notes.md"), 10)
	gone, _ := cn.GitLog(filepath.Join(cn.Cfg.Data, "spaces/garden/gone.md"), 1)
	if len(notes) != 2 || len(gone) != 1 {
		t.Fatalf("versions: notes %d, gone %d", len(notes), len(gone))
	}
	cn.ForgetGuideReadings([]string{filepath.Join(cn.WikiRoot(), "spaces/garden/AGENTS.md")})
	if !cn.GuidePage("spaces/garden/notes") {
		t.Error("the page the guide pulls in isn't a guide page")
	}
	if cn.CanWrite(access.AsUser("bob"), "spaces/garden/notes") || !cn.CanWrite(access.AsUser("alice"), "spaces/garden/notes") {
		t.Error("bob may write the guide's page, or alice may not")
	}
	_, _, _, err := cn.ChangePageOp(access.AsUser("bob"), "spaces/garden/notes", "Replace", "", func(string) (string, error) { return "# Notes\n\nBob's.\n", nil })
	if err == nil || pageWritesText(t, cn, "spaces/garden/notes") != "# Notes\n\nKept.\n" {
		t.Errorf("bob's change of the guide's page: %v, %q", err, pageWritesText(t, cn, "spaces/garden/notes"))
	}
	bob := access.AsUser("bob")
	for what, err := range map[string]error{
		"create":         cn.CreatePageOp(bob, "spaces/garden/new", "# New\n", ""),
		"restore":        pageWritesErr(cn.RestorePageOp(bob, "spaces/garden/notes", notes[1].Sha, "")),
		"delete":         pageWritesErr(cn.DeletePageOp(bob, "spaces/garden/notes", "")),
		"restore delete": pageWritesErr(cn.RestoreDeletedOp(bob, "spaces/garden/gone", gone[0].Sha, "")),
	} {
		if err == nil {
			t.Errorf("bob's %s of a page the guide pulls in: not refused", what)
		}
	}
	for slug, want := range map[string]string{"spaces/garden/notes": "# Notes\n\nKept.\n", "spaces/garden/new": "", "spaces/garden/gone": ""} {
		if got := pageWritesText(t, cn, slug); got != want {
			t.Errorf("%s after bob's writes: %q, want %q", slug, got, want)
		}
	}
}

// On SQLite a page is deleted, replaced, made and set aside by its name:
// no "No page" for having no file.
func TestOnSQLiteAPageIsChangedByItsName(t *testing.T) {
	cn, _, _ := pageWritesWiki(t)
	alice := access.AsUser("alice")
	if _, _, _, err := cn.ChangePageOp(alice, "notes", "Replace", "", func(string) (string, error) { return "# Notes\n\nTwo.\n", nil }); err != nil || pageWritesText(t, cn, "notes") != "# Notes\n\nTwo.\n" {
		t.Errorf("replace: %v, %q", err, pageWritesText(t, cn, "notes"))
	}
	if err := cn.CreatePageOp(alice, "fresh", "# Fresh\n", ""); err != nil || pageWritesText(t, cn, "fresh") != "# Fresh\n" {
		t.Errorf("create: %v, %q", err, pageWritesText(t, cn, "fresh"))
	}
	if err := cn.CreatePageOp(alice, "fresh", "# Over\n", ""); !pageWritesRefused(err, refusal.RefusedExists) || pageWritesText(t, cn, "fresh") != "# Fresh\n" {
		t.Errorf("create over a page: %v, %q; want refused as there, kept", err, pageWritesText(t, cn, "fresh"))
	}
	s, err := cn.EditorRead("notes")
	if err != nil {
		t.Fatal(err)
	}
	if err := cn.SetAsideOp(alice, s, "# Notes\n\nMine.\n", "# Notes\n\nTwo.\n"); err != nil || pageWritesText(t, cn, "notes") != "# Notes\n\nTwo.\n" {
		t.Errorf("set aside: %v, %q", err, pageWritesText(t, cn, "notes"))
	}
	if log, err := cn.GitLog(filepath.Join(cn.Cfg.Data, "notes.md"), 10); err != nil || len(log) != 4 {
		t.Errorf("notes' versions after the set aside: %d (%v), want 4", len(log), err)
	}
	if _, err := cn.DeletePageOp(alice, "fresh", ""); err != nil || pageWritesText(t, cn, "fresh") != "" {
		t.Errorf("delete: %v, %q", err, pageWritesText(t, cn, "fresh"))
	}
}

// A page made after the new page's look and before its landing is not
// written over: refused as there, its text kept.
func TestOnSQLiteANewPageIsNotWrittenOverAPageMadeMeanwhile(t *testing.T) {
	cn, _, inner := pageWritesWiki(t)
	hand := "# Fresh\n\nMade meanwhile.\n"
	cn.Steps = func(step store.Step, l store.Landing) error {
		if step == store.StepCommit && strings.HasPrefix(l.Message, "Create fresh") {
			_, err := (*inner).Land(context.Background(), storage.Landing{User: "bob", Message: "Create fresh", Writes: []storage.Write{{Rel: "fresh.md", Text: &hand}}})
			return err
		}
		return nil
	}
	err := cn.CreatePageOp(access.AsUser("alice"), "fresh", "# Fresh\n\nAlice's.\n", "")
	cn.Steps = nil
	if !pageWritesRefused(err, refusal.RefusedExists) || pageWritesText(t, cn, "fresh") != hand {
		t.Errorf("%v, %q; want refused as there, the page made meanwhile kept", err, pageWritesText(t, cn, "fresh"))
	}
}

// On SQLite a page goes back to an older version, and a deleted page
// comes back.
func TestOnSQLiteAPageIsRestored(t *testing.T) {
	cn, _, _ := pageWritesWiki(t)
	alice := access.AsUser("alice")
	writersLand(t, cn, "alice", "notes.md", "# Notes\n\nTwo.\n", false)
	log, err := cn.GitLog(filepath.Join(cn.Cfg.Data, "notes.md"), 10)
	if err != nil || len(log) != 2 {
		t.Fatalf("%d versions (%v)", len(log), err)
	}
	if _, _, err := cn.RestorePageOp(alice, "notes", log[1].Sha, ""); err != nil || pageWritesText(t, cn, "notes") != "# Notes\n\nOne.\n" {
		t.Errorf("restore: %v, %q", err, pageWritesText(t, cn, "notes"))
	}
	if _, err := cn.DeletePageOp(alice, "notes", ""); err != nil {
		t.Fatal(err)
	}
	log, err = cn.GitLog(filepath.Join(cn.Cfg.Data, "notes.md"), 1)
	if err != nil || len(log) != 1 {
		t.Fatalf("%d versions (%v)", len(log), err)
	}
	if _, err := cn.RestoreDeletedOp(alice, "notes", log[0].Sha, ""); err != nil || pageWritesText(t, cn, "notes") != "# Notes\n\nOne.\n" {
		t.Errorf("restore deleted: %v, %q", err, pageWritesText(t, cn, "notes"))
	}
}

// On SQLite a restore over a page holding another writer's text not yet
// in a version commits that text first, in its writer's name, then lands
// the version: four versions, the text kept in the history, the page at
// the version restored (KeepPending's commit doesn't move the stamp the
// restore rests on).
func TestOnSQLiteARestoreCommitsThePendingTextFirst(t *testing.T) {
	cn, _, _ := pageWritesWiki(t)
	writersLand(t, cn, "alice", "notes.md", "# Notes\n\nTwo.\n", false)
	writersLand(t, cn, "bob", "notes.md", "# Notes\n\nBob's, not yet in a version.\n", true)
	path := filepath.Join(cn.Cfg.Data, "notes.md")
	log, err := cn.GitLog(path, 10)
	if err != nil || len(log) != 2 {
		t.Fatalf("%d versions (%v)", len(log), err)
	}
	_, kept, err := cn.RestorePageOp(access.AsUser("alice"), "notes", log[1].Sha, "")
	if err != nil || !kept || pageWritesText(t, cn, "notes") != "# Notes\n\nOne.\n" {
		t.Fatalf("restore: %v, kept %v, %q", err, kept, pageWritesText(t, cn, "notes"))
	}
	log, err = cn.GitLog(path, 10)
	if err != nil || len(log) != 4 || log[1].Author != "bob" || log[0].Author != "alice" {
		t.Fatalf("versions after the restore: %d (%v)", len(log), err)
	}
	if text, ok := pageWritesVersion(t, cn, path, log, log[1].Sha); !ok || text != "# Notes\n\nBob's, not yet in a version.\n" {
		t.Errorf("bob's text in its version: %q", text)
	}
}

// pageWritesVersion: the text of the page at path in the version sha of
// its log.
func pageWritesVersion(t *testing.T, cn *Content, path string, log []history.GitEntry, sha string) (string, bool) {
	t.Helper()
	text, deleted, ok, err := cn.VersionText(context.Background(), path, log, sha)
	if err != nil {
		t.Fatal(err)
	}
	return text, ok && !deleted
}

// On SQLite a user's private home is made at their first visit, and a
// viewer is told a shared page is read-only to them, as on git.
func TestOnSQLiteAHomeIsMadeAndAViewerToldReadOnly(t *testing.T) {
	cn, _, _ := pageWritesWiki(t)
	slug, err := cn.EnsurePrivateHome(access.AsUser("alice"), "")
	if err != nil || slug == "" || pageWritesText(t, cn, slug) == "" {
		t.Errorf("alice's home %q: %v, not made", slug, err)
	}
	_, _, _, err = cn.ChangePageOp(access.AsUser("vera"), "notes", "Replace", "", func(string) (string, error) { return "x", nil })
	if !pageWritesRefused(err, refusal.RefusedReadOnly) {
		t.Errorf("vera's change: %v; want refused as read-only", err)
	}
}

// On SQLite a missing page's link is pointed at the page of its name in
// a space, and a space's page's bare link to a page not there points
// into the space.
func TestOnSQLiteLinksArePointed(t *testing.T) {
	cn, _, _ := pageWritesWiki(t)
	writersLand(t, cn, "alice", "spaces/garden/plan.md", "# Plan\n", false)
	writersLand(t, cn, "alice", "notes.md", "# Notes\n\nSee [[plan]].\n", false)
	if err := cn.RelinkOp(&shared.Req{User: access.AsUser("alice")}, "notes", "plan", "spaces/garden/plan"); err != nil || !strings.Contains(pageWritesText(t, cn, "notes"), "spaces/garden/plan") {
		t.Errorf("relink: %v, %q", err, pageWritesText(t, cn, "notes"))
	}
	if text, _ := cn.PointIntoSpace("spaces/garden/notes", "# Notes\n\nSee [[idea]].\n"); !strings.Contains(text, "[[spaces/garden/idea|idea]]") {
		t.Errorf("a space page's link to a page not there: %q", text)
	}
}

// On SQLite bob, who writes in garden but not its guides, may not commit
// the text its guide holds uncommitted (CommitFile, which the web asks
// its own mayCommit before: a second guard); alice may.
func TestOnSQLiteAGuidesPendingTextIsCommittedByItsWriterAlone(t *testing.T) {
	cn, _, _ := pageWritesWiki(t)
	writersLand(t, cn, "alice", "spaces/garden/AGENTS.md", "# Guide\n", false)
	writersLand(t, cn, "alice", "spaces/garden/AGENTS.md", "# Guide\n\nMore.\n", true)
	path := filepath.Join(cn.Cfg.Data, "spaces/garden/AGENTS.md")
	if err := cn.CommitFile(access.AsUser("bob"), "spaces/garden/AGENTS.md"); err == nil {
		t.Error("bob committed the guide's pending text")
	}
	if log, _ := cn.GitLog(path, 10); len(log) != 1 {
		t.Errorf("%d versions after bob's commit, want 1", len(log))
	}
	if err := cn.CommitFile(access.AsUser("alice"), "spaces/garden/AGENTS.md"); err != nil {
		t.Errorf("alice's commit: %v", err)
	}
}

// On SQLite a change's page has its diff's link.
func TestOnSQLiteAChangesPageLinksItsDiff(t *testing.T) {
	cn, _, _ := pageWritesWiki(t)
	items := cn.ChangeItems(history.LogEntry{Sha: "abc1234", Files: []string{"notes.md"}}, history.ChangedTasks{})
	if len(items) != 1 || items[0].Href == "" {
		t.Errorf("the change's items: %+v; want notes with its diff's link", items)
	}
}

// Where the store can't say whether the page is there, each write
// returns its error, nothing landed: never "not there".
func TestOnSQLiteAPageThatCantBeLookedAtIsNoWrite(t *testing.T) {
	cn, fail, _ := pageWritesWiki(t)
	alice := access.AsUser("alice")
	writersLand(t, cn, "alice", "gone.md", "# Gone\n", false)
	if _, err := cn.LandWrites(context.Background(), store.Landing{User: "alice", Message: "Delete gone", Writes: []storage.Write{{Rel: "gone.md"}}}); err != nil {
		t.Fatal(err)
	}
	log, err := cn.GitLog(filepath.Join(cn.Cfg.Data, "gone.md"), 1)
	if err != nil || len(log) != 1 {
		t.Fatalf("%d versions (%v)", len(log), err)
	}
	*fail = true
	for what, op := range map[string]func() error{
		"a change": func() error { _, err := cn.WritablePage(alice, "notes"); return err },
		"a new page": func() error {
			_, err := cn.PageToWrite(alice, pages.PageWrite{Slug: "fresh", Text: "# Fresh\n", IsNew: true})
			return err
		},
		"a home":         func() error { _, err := cn.MakeHomeIn(alice, "fresh", "# Fresh\n", cn.PageStore(), false); return err },
		"a deleted page": func() error { _, err := cn.RestoreDeletedOp(alice, "gone", log[0].Sha, ""); return err },
	} {
		if err := op(); !errors.Is(err, errPageWritesFailing) {
			t.Errorf("%s: %v; want the store's error", what, err)
		}
	}
	*fail = false
	if pageWritesText(t, cn, "fresh") != "" || pageWritesText(t, cn, "gone") != "" {
		t.Error("a page landed")
	}
}
