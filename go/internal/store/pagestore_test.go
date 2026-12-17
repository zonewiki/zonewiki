package store

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/storage"
)

// pagestoreRules: the name rules the tests open the pages on (any name).
var pagestoreRules = storage.NameRules{Page: pagestoreAny, File: pagestoreAny}

// pagestoreAny: every name passes.
func pagestoreAny(string) bool { return true }

// A store of the pages that couldn't be opened (the wiki's folder not
// there yet: a mount not ready) fails every call, never "no page", and is
// tried again on the next: the folder there, its pages are read, held to
// the rules it was opened on.
func TestPagestoreOpensAgainAfterAFailedOpen(t *testing.T) {
	st := testStore(t, map[string]string{"a": "# A\n"})
	ctx := context.Background()
	data := st.Cfg.Data
	st.Cfg.Data = filepath.Join(t.TempDir(), "later")
	if _, _, err := st.OpenPages(pagestoreRules).Read(ctx, "a"); err == nil || errors.Is(err, storage.ErrNotExist) {
		t.Errorf("Read in a folder that isn't there: %v", err)
	}
	if err := os.Symlink(data, st.Cfg.Data); err != nil {
		t.Fatal(err)
	}
	if text, _, err := st.OpenPages(pagestoreRules).Read(ctx, "a"); err != nil || text != "# A\n" {
		t.Errorf("Read once the folder is there: %q, %v", text, err)
	}
	if err := os.WriteFile(filepath.Join(data, "b.md"), []byte("# B\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	only := storage.NameRules{Page: func(slug string) bool { return slug == "a" }}
	st.Cfg.Data = filepath.Join(t.TempDir(), "held")
	if err := os.Symlink(data, st.Cfg.Data); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.OpenPages(only).Read(ctx, "b"); !errors.Is(err, storage.ErrNotExist) {
		t.Errorf("Read of a name its rules refuse: %v", err)
	}
	if _, _, err := st.OpenPages(pagestoreRules).Read(ctx, "b"); !errors.Is(err, storage.ErrNotExist) {
		t.Errorf("Read of a name the rules it was opened on refuse: %v", err)
	}
}

// A store that couldn't be opened answers every call with why: no name
// is free (Taken), no slug has a file (PagePath), no listing is empty,
// no version handed in is in its form (VersionForm), and no file of its
// Files is "not there".
func TestPagestoreUnopenedAnswersNothingAsNotThere(t *testing.T) {
	st := testStore(t, map[string]string{"a": "# A\n"})
	ctx := context.Background()
	st.Cfg.Data = filepath.Join(t.TempDir(), "nowhere")
	p := st.OpenPages(pagestoreRules)
	if taken, err := p.Taken(ctx, "spaces/dev"); err == nil && !taken {
		t.Error("Taken: free")
	}
	if path, err := p.PagePath(ctx, "a"); err == nil || path != "" {
		t.Errorf("PagePath: %q, %v", path, err)
	}
	if _, err := p.Stat(ctx, "a"); err == nil || errors.Is(err, storage.ErrNotExist) {
		t.Errorf("Stat: %v", err)
	}
	if err := p.List(ctx, storage.Whole(), func(storage.PageInfo) bool { return true }); err == nil {
		t.Error("List: no error")
	}
	if err := p.Texts(ctx, storage.Whole(), func(storage.PageInfo, string) bool { return true }); err == nil {
		t.Error("Texts: no error")
	}
	if _, err := p.Folders(ctx, ""); err == nil {
		t.Error("Folders: no error")
	}
	h := storage.History(p)
	if _, err := h.Head(ctx); err == nil || !strings.Contains(err.Error(), "couldn't be opened") {
		t.Errorf("Head: %v", err)
	}
	if us, err := h.Unversioned(ctx, storage.UnversionedAsk{In: storage.Whole()}); err == nil || us != nil {
		t.Errorf("Unversioned: %v %v", us, err)
	}
	if _, err := h.TextAt(ctx, "abcdef0", "a.md"); err == nil || errors.Is(err, storage.ErrNotExist) {
		t.Errorf("TextAt: %v", err)
	}
	if storage.VersionForm(h, "abcdef0") {
		t.Error("VersionForm: a version handed to a store that couldn't be opened")
	}
	files := p.Files()
	if f, err := files.Open(ctx, "_assets/a.png"); err == nil || f != nil || errors.Is(err, storage.ErrNotExist) {
		t.Errorf("Files.Open: %v", err)
	}
	if _, err := files.Stat(ctx, "_assets/a.png"); err == nil || errors.Is(err, storage.ErrNotExist) {
		t.Errorf("Files.Stat: %v", err)
	}
	if infos, err := files.List(ctx, "_assets"); err == nil || infos != nil {
		t.Errorf("Files.List: %v, %v", infos, err)
	}
	if err := files.Entries(ctx, storage.Whole(), func(storage.Entry) bool { return true }); err == nil {
		t.Error("Files.Entries: no error")
	}
}

// The pages' store names an unversioned file's writer, and since when,
// from the wiki's drafts: a draft's Land notes alice, NoteDraft bob, a
// hand edit nobody; Drafts lists the two noted, Writers their writers.
func TestPagestoreUnversionedNamesTheDraftsWriters(t *testing.T) {
	st, _, _ := landWritesStore(t)
	ctx := context.Background()
	before := time.Now()
	text := "# A\n"
	if _, err := st.LandWrites(ctx, Landing{User: "alice", Draft: true, Writes: []storage.Write{{Rel: "a.md", Text: &text}}}); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"b.md", "c.md"} {
		if err := os.WriteFile(filepath.Join(st.Cfg.Data, rel), []byte("# "+rel+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	st.NoteDraft(filepath.Join(st.Cfg.Data, "b.md"), "bob")
	ds, err := st.Drafts()
	if a, b := ds["a.md"], ds["b.md"]; err != nil || len(ds) != 2 || a.Writer != "alice" || b.Writer != "bob" ||
		a.Since.Before(before) || b.Since.Before(a.Since) || b.Since.After(time.Now()) {
		t.Errorf("Drafts: %v, %v; want a.md alice's, then b.md bob's, since they were written", ds, err)
	}
	if ws, err := st.Writers(); err != nil || !maps.Equal(ws, map[string]string{"a.md": "alice", "b.md": "bob"}) {
		t.Errorf("Writers: %v, %v", ws, err)
	}
	h := storage.History(st.OpenPages(pagestoreRules))
	own, _, cancel, err := st.history()
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	want := map[string]string{"a.md": "alice", "b.md": "bob", "c.md": ""}
	for name, h := range map[string]storage.History{"OpenPages": h, "the store's history": own} {
		us, err := h.Unversioned(ctx, storage.UnversionedAsk{In: storage.Whole()})
		got := map[string]string{}
		for _, u := range us {
			got[u.Rel] = u.Writer
		}
		if err != nil || !maps.Equal(got, want) {
			t.Errorf("%s: Unversioned's writers: %v %v, want %v", name, got, err, want)
		}
	}
	// The history of a HistoryReader reads the same drafts, or refuses:
	// never a draft as nobody's.
	hr, err := st.HistoryReader().history()
	if err != nil {
		t.Fatal(err)
	}
	us, err := hr.Unversioned(ctx, storage.UnversionedAsk{Rel: "a.md"})
	if err == nil && (len(us) != 1 || us[0].Writer != "alice") {
		t.Errorf("HistoryReader: Unversioned of a.md: %v, want alice's or a refusal", us)
	}
}

// On git a draft typed back to its version's text stays among the
// Drafts (noted at its write, no git status read) while Unversioned no
// longer lists it: a reader of Drafts asks Unversioned before acting.
func TestPagestoreDraftsMayListATextTypedBackToItsVersion(t *testing.T) {
	st, _, _ := landWritesStore(t)
	ctx := context.Background()
	v, d := "# A\n", "# A\ntyped\n"
	if _, err := st.LandWrites(ctx, Landing{User: "alice", Message: "Create a", Writes: []storage.Write{{Rel: "a.md", Text: &v}}}); err != nil {
		t.Fatal(err)
	}
	for _, text := range []*string{&d, &v} {
		if _, err := st.LandWrites(ctx, Landing{User: "alice", Draft: true, Writes: []storage.Write{{Rel: "a.md", Text: text}}}); err != nil {
			t.Fatal(err)
		}
	}
	own, _, cancel, err := st.history()
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	us, err := own.Unversioned(ctx, storage.UnversionedAsk{Rel: "a.md"})
	ds, derr := st.Drafts()
	if err != nil || derr != nil || len(us) != 0 || ds["a.md"].Writer != "alice" {
		t.Errorf("Unversioned %v (%v), Drafts %v (%v): want none unversioned, a.md still alice's draft", us, err, ds, derr)
	}
}
