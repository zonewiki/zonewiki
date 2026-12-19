package pages

import (
	"os"
	"path/filepath"
	"testing"
	"time"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store"
)

// takenNoteSave: a whole page's save of text to p from hash from.
func takenNoteSave(text, from string) *EditorSave {
	return &EditorSave{Slug: "p", Text: text, FileHash: from}
}

// A note answers only the save it was written for, all of it: the same
// text sent from another hash, or as a section, or as another section's
// range, is no taken one (a later save that went back to that text);
// the next note writes over it; another user's note is not theirs.
func TestATakenNoteMatchesTheWholeSave(t *testing.T) {
	t.Parallel()
	pg := testPages(t, nil)
	ph := sharedtest.HoldPages(t, pg)
	x := takenNoteSave("x", "h0")
	if err := pg.NoteTaken(ph, "alice", x); err != nil {
		t.Fatal(err)
	}
	if !pg.Taken("alice", x) {
		t.Error("the save noted is not taken")
	}
	section := &EditorSave{Slug: "p", Text: "x", FileHash: "h0", Section: true, Start: 3, End: 9}
	for what, s := range map[string]*EditorSave{
		"from another hash": takenNoteSave("x", "h1"),
		"as a section":      section,
		"another text":      takenNoteSave("y", "h0"),
		"of another page":   {Slug: "q", Text: "x", FileHash: "h0"},
	} {
		if pg.Taken("alice", s) {
			t.Errorf("%s: taken", what)
		}
	}
	if pg.Taken("bob", x) {
		t.Error("alice's note answers bob")
	}
	if err := pg.NoteTaken(ph, "alice", section); err != nil {
		t.Fatal(err)
	}
	moved := *section
	moved.Start = 4
	if !pg.Taken("alice", section) || pg.Taken("alice", &moved) || pg.Taken("alice", x) {
		t.Error("the section's note: not the one taken alone")
	}
}

// takenNotePathOf: the note's file of alice's page p in pg.
func takenNotePathOf(t *testing.T, pg *Pages) string {
	t.Helper()
	p, ok := pg.takenNotePath("alice", "p")
	if !ok {
		t.Fatal("no note path")
	}
	return p
}

// A note older than a left draft is kept, one that doesn't parse, an empty
// one (null, {}) and one
// that can't be read (a folder in its place) are no note: the copy is
// then saved as any save on leaving.
func TestAnOldOrBrokenNoteIsNoNote(t *testing.T) {
	t.Parallel()
	pg := testPages(t, nil)
	ph := sharedtest.HoldPages(t, pg)
	x := takenNoteSave("x", "h0")
	if err := pg.NoteTaken(ph, "alice", x); err != nil {
		t.Fatal(err)
	}
	p := takenNotePathOf(t, pg)
	old := time.Now().Add(-(leftDraftDays + 1) * 24 * time.Hour)
	if err := os.WriteFile(p, []byte(`{"hash":"`+mdtext.ContentHash("x")+`","from":"h0","at":"`+old.Format(time.RFC3339)+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if pg.Taken("alice", x) {
		t.Error("a note of 31 days ago is taken")
	}
	if err := os.WriteFile(p, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if pg.Taken("alice", x) {
		t.Error("a note that doesn't parse is taken")
	}
	for _, empty := range []string{"null", "{}"} {
		if err := os.WriteFile(p, []byte(empty), 0o600); err != nil {
			t.Fatal(err)
		}
		if pg.Taken("alice", x) || pg.Taken("alice", takenNoteSave("", "")) {
			t.Errorf("a note of %s is taken", empty)
		}
	}
	if err := os.Remove(p); err != nil || os.Mkdir(p, 0o700) != nil {
		t.Fatal(err)
	}
	if pg.Taken("alice", x) {
		t.Error("a note that can't be read is taken")
	}
}

// No note for a visitor (every visitor is the same one), none under a
// name no page has, none without this wiki's page lock (another's held); one that can't be
// written is an error.
func TestNoNoteForAVisitorOrWithoutTheLock(t *testing.T) {
	t.Parallel()
	pg := testPages(t, nil)
	ph := sharedtest.HoldPages(t, pg)
	x := takenNoteSave("x", "h0")
	if err := pg.NoteTaken(ph, store.Visitor, x); err != nil || pg.Taken(store.Visitor, x) {
		t.Errorf("a visitor's note: %v", err)
	}
	if _, err := os.Stat(filepath.Join(pg.LeftDraftsDir(), store.Visitor)); !os.IsNotExist(err) {
		t.Errorf("a visitor's folder: %v", err)
	}
	noPage := &EditorSave{Text: "x", FileHash: "h0"}
	if err := pg.NoteTaken(ph, "alice", noPage); err != nil || pg.Taken("alice", noPage) {
		t.Errorf("a note of no page: %v", err)
	}
	if err := pg.NoteTaken(sharedtest.HoldPages(t, testPages(t, nil)), "alice", x); err == nil || pg.Taken("alice", x) {
		t.Error("noted without the page lock")
	}
	if err := os.MkdirAll(pg.LeftDraftsDir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pg.LeftDraftsDir(), "alice"), []byte("not a folder"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := pg.NoteTaken(ph, "alice", x); err == nil {
		t.Error("a note not written said written")
	}
}

// A save holds its from-text where the page's hash is its file_hash, or,
// for a new page's (none), where no page is; not where the page moved
// off it or was deleted since.
func TestASaveHoldsItsFromTextOnlyThere(t *testing.T) {
	t.Parallel()
	h0, h1 := "h0 text", "h1 text"
	for what, c := range map[string]struct {
		current *string
		from    string
		want    bool
	}{
		"the page at it":         {&h0, mdtext.ContentHash(h0), true},
		"the page moved off":     {&h1, mdtext.ContentHash(h0), false},
		"the page deleted":       {nil, mdtext.ContentHash(h0), false},
		"a new page's, none yet": {nil, "", true},
		"a new page's, one made": {&h0, "", false},
	} {
		s := &EditorSave{Slug: "p", Text: "x", FileHash: c.from, Current: c.current}
		if s.HoldsFrom() != c.want {
			t.Errorf("%s: HoldsFrom %v", what, !c.want)
		}
	}
}
