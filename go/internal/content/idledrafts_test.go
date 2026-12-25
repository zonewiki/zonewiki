package content

// The idle save of a draft nobody finishes (CommitIdleDraft, IdleDrafts),
// on either store: the test names SQLite so the tagged run (-run SQLite)
// takes it too.

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
)

// idleDraftsWiki: a content with git (on the tag sqlitestore, its SQLite
// store) whose pages p, t and h carol made, each with a list item.
func idleDraftsWiki(t *testing.T) *Content {
	t.Helper()
	cn := importOpContent(t)
	accesstest.Land(t, cn.Access, "carol", "Make", map[string]string{"main/p.md": "# P\n\n- [ ] one\n", "main/t.md": "# T\n\n- [ ] one\n", "main/h.md": "# H\n"})
	return cn
}

// idleDraftsDraft: rel's draft by user (text), and when it was written.
func idleDraftsDraft(t *testing.T, cn *Content, user, rel, text string) time.Time {
	t.Helper()
	accesstest.LandEdit(t, cn.Access, user, rel, text, true)
	d, err := cn.Draft(rel)
	if err != nil || d.Writer() != user || d.Since.IsZero() {
		t.Fatalf("%s's draft of %s: %+v, %v", user, rel, d, err)
	}
	return d.Since
}

// idleDraftsSave: CommitIdleDraft of rel at now under ph, failing the test on its
// error.
func idleDraftsSave(t *testing.T, ph shared.PagesHeld, cn *Content, rel string, now time.Time) {
	t.Helper()
	if err := cn.CommitIdleDraft(ph, rel, now); err != nil {
		t.Fatalf("the idle save of %s: %v", rel, err)
	}
}

// A draft is saved as "Save <slug>" in its writer's name once it sat 10
// minutes since its last write, not a second before; one that is only
// ticks after 2 minutes. A save just before the step moved its time, so
// the step leaves it. A text without a writer (a hand edit, Zonewiki's
// own) is never saved; neither is what isn't a page. After the save the
// file is as the editor left it, so its next save goes on as a draft.
func TestIdleDraftsAreSavedOnGitAndSQLite(t *testing.T) {
	t.Parallel()
	cn := idleDraftsWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	since := idleDraftsDraft(t, cn, "alice", "main/p.md", "# P\n\n- [ ] one\n\nalice's line\n")
	if due, err := cn.IdleDrafts(since.Add(idleTicksAfter)); err != nil || len(due) != 1 || due[0].Rel != "main/p.md" || due[0].Writer() != "alice" || !due[0].Since.Equal(since) {
		t.Errorf("due at 2 minutes: %v, %v; want p", due, err)
	}
	idleDraftsSave(t, ph, cn, "main/p.md", since.Add(idleDraftAfter-time.Second))
	if got := x1Last(t, cn, "main/p.md"); got != "carol: Make" {
		t.Errorf("a typed draft saved before 10 minutes: %q", got)
	}
	idleDraftsSave(t, ph, cn, "main/p.md", since.Add(idleDraftAfter))
	if got := x1Last(t, cn, "main/p.md"); got != "alice: Save main/p" {
		t.Errorf("the idle draft's version: %q; want alice's Save p", got)
	}
	if d, err := cn.Draft("main/p.md"); err != nil || d.Writer() != "" {
		t.Errorf("p's draft after its save: %+v, %v", d, err)
	}

	ticked := idleDraftsDraft(t, cn, "bob", "main/t.md", "# T\n\n- [x] one <!--d:2026-12-17T09:00:00-->\n")
	idleDraftsSave(t, ph, cn, "main/t.md", ticked.Add(idleTicksAfter))
	if got := x1Last(t, cn, "main/t.md"); got != "bob: Save main/t" {
		t.Errorf("the tick's version after 2 minutes: %q; want bob's Save t", got)
	}

	first := idleDraftsDraft(t, cn, "alice", "main/h.md", "# H\n\nfirst\n")
	time.Sleep(5 * time.Millisecond)
	idleDraftsDraft(t, cn, "alice", "main/h.md", "# H\n\nsecond\n")
	idleDraftsSave(t, ph, cn, "main/h.md", first.Add(idleDraftAfter))
	if got := x1Last(t, cn, "main/h.md"); got != "carol: Make" {
		t.Errorf("a draft saved again just before the step was saved by it: %q", got)
	}

	head := accesstest.Head(t, cn.Access)
	accesstest.LandEdit(t, cn.Access, "", "main/p.md", "# P\n\nZonewiki's own\n", true)
	idleDraftsSave(t, ph, cn, "main/p.md", time.Now().Add(time.Hour))
	if !storetest.KeptWhole() {
		accesstest.WritePage(t, cn.Access, "main/x.md") // by hand: no writer noted
		cn.NoteDraft(cn.Cfg.Data+"/"+layouttest.Uploads(layouttest.Main, "x.png"), "alice")
		idleDraftsSave(t, ph, cn, "main/x.md", time.Now().Add(time.Hour))
		idleDraftsSave(t, ph, cn, layouttest.Uploads(layouttest.Main, "x.png"), time.Now().Add(time.Hour))
	}
	if accesstest.Head(t, cn.Access) != head {
		t.Error("a text without a writer, or what isn't a page, was saved")
	}
	if due, err := cn.IdleDrafts(time.Now().Add(time.Hour)); err != nil || len(due) != 1 || due[0].Rel != "main/h.md" {
		t.Errorf("due later: %v, %v; want h alone", due, err)
	}
}

// The editor's save after an idle save is a draft again, never refused as
// a change made meanwhile: the save left the file as the editor wrote it.
func TestAnEditorGoesOnAfterAnIdleSaveOnGitAndSQLite(t *testing.T) {
	t.Parallel()
	cn := idleDraftsWiki(t)
	alice := access.AsUser("alice")
	ph := sharedtest.HoldPages(t, cn)
	write := func(text string) {
		t.Helper()
		s, err := cn.EditorRead("main/p")
		if err != nil {
			t.Fatal(err)
		}
		if err := cn.WriteDraft(ph, alice, s, text, false); err != nil {
			t.Fatalf("alice's save of %q: %v", text, err)
		}
	}
	write("# P\n\nalice's\n")
	d, err := cn.Draft("main/p.md")
	if err != nil {
		t.Fatal(err)
	}
	if err := cn.CommitIdleDraft(ph, "main/p.md", d.Since.Add(idleDraftAfter)); err != nil || x1Last(t, cn, "main/p.md") != "alice: Save main/p" {
		t.Fatalf("the idle save: %v, %q", err, x1Last(t, cn, "main/p.md"))
	}
	if text, err := accesstest.PageText(cn.Access, "main/p"); err != nil || text != "# P\n\nalice's\n" {
		t.Errorf("the page after the idle save: %q, %v", text, err)
	}
	write("# P\n\nalice's, more\n")
	if d, err := cn.Draft("main/p.md"); err != nil || d.Writer() != "alice" {
		t.Errorf("the next save: %+v, %v; want alice's draft", d, err)
	}
}

// On git a draft typed back to its version's text stays noted: the idle
// save forgets the note and makes no version.
func TestAnIdleDraftTypedBackIsForgotten(t *testing.T) {
	t.Parallel()
	storeOnDiskOnly(t, "only the git store notes a draft whose text is its version's again")
	cn := idleDraftsWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	head := accesstest.Head(t, cn.Access)
	idleDraftsDraft(t, cn, "alice", "main/h.md", "# H\n\ntyped\n")
	since := idleDraftsDraft(t, cn, "alice", "main/h.md", "# H\n")
	idleDraftsSave(t, ph, cn, "main/h.md", since.Add(idleDraftAfter))
	if accesstest.Head(t, cn.Access) != head {
		t.Error("a version made of a draft typed back")
	}
	if d, err := cn.Draft("main/h.md"); err != nil || !reflect.DeepEqual(d, storage.Unversioned{}) {
		t.Errorf("the note of the draft typed back: %+v, %v; want none", d, err)
	}
}

// On git a writer's note counts only while the file holds what their
// write left: a draft committed by hand with git and edited on disk
// after, or a page file removed by hand under a standing note, is no
// one's draft, never saved in the old writer's name; the note is
// forgotten.
func TestAnIdleSaveTakesNoHandEditUnderAStaleNote(t *testing.T) {
	t.Parallel()
	storeOnDiskOnly(t, "git's notes in memory, a commit and an edit made by hand")
	cn := idleDraftsWiki(t)
	ph := sharedtest.HoldPages(t, cn)
	idleDraftsDraft(t, cn, "alice", "main/p.md", "# P\n\nalice's\n")
	if r := storetest.GitIn(t, cn.Store, "main", "commit", "-q", "-m", "by hand", "--author", "Owner <o@x>", "--", "p.md"); r.Code != 0 {
		t.Fatalf("git commit: %+v", r)
	}
	if err := os.WriteFile(filepath.Join(cn.Cfg.Data, "main", "p.md"), []byte("# P\n\nthe owner's hand edit\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	idleDraftsDraft(t, cn, "bob", "main/h.md", "# H\n\nbob's\n")
	if err := os.Remove(filepath.Join(cn.Cfg.Data, "main", "h.md")); err != nil {
		t.Fatal(err)
	}
	head := accesstest.Head(t, cn.Access)
	for _, rel := range []string{"main/p.md", "main/h.md"} {
		idleDraftsSave(t, ph, cn, rel, time.Now().Add(time.Hour))
		if d, err := cn.Draft(rel); err != nil || !reflect.DeepEqual(d, storage.Unversioned{}) {
			t.Errorf("%s's stale note: %+v, %v; want none", rel, d, err)
		}
	}
	if accesstest.Head(t, cn.Access) != head {
		t.Errorf("a hand edit or removal saved under a stale note: %q, %q", x1Last(t, cn, "main/p.md"), x1Last(t, cn, "main/h.md"))
	}
	if ds, err := cn.Drafts(); err != nil || len(ds) != 0 {
		t.Errorf("drafts left: %v, %v", ds, err)
	}
}
