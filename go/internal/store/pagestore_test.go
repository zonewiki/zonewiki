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
	"zonewiki/internal/layouttest"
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
	t.Parallel()
	st := startedStore(t, map[string]string{"main/a": "# A\n"})
	ctx := context.Background()
	data := st.Cfg.Data
	st.Cfg.Data = filepath.Join(t.TempDir(), "later")
	if _, _, err := st.OpenPages(pagestoreRules).Read(ctx, "main/a"); err == nil || errors.Is(err, storage.ErrNotExist) {
		t.Errorf("Read in a folder that isn't there: %v", err)
	}
	if err := os.Symlink(data, st.Cfg.Data); err != nil {
		t.Fatal(err)
	}
	if text, _, err := st.OpenPages(pagestoreRules).Read(ctx, "main/a"); err != nil || text != "# A\n" {
		t.Errorf("Read once the folder is there: %q, %v", text, err)
	}
	if err := os.WriteFile(filepath.Join(data, "main", "b.md"), []byte("# B\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	only := storage.NameRules{Page: func(slug string) bool { return slug == "main/a" }}
	st.Cfg.Data = filepath.Join(t.TempDir(), "held")
	if err := os.Symlink(data, st.Cfg.Data); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.OpenPages(only).Read(ctx, "main/b"); !errors.Is(err, storage.ErrNotExist) {
		t.Errorf("Read of a name its rules refuse: %v", err)
	}
	if _, _, err := st.OpenPages(pagestoreRules).Read(ctx, "main/b"); !errors.Is(err, storage.ErrNotExist) {
		t.Errorf("Read of a name the rules it was opened on refuse: %v", err)
	}
}

// OpenPages failing itself, not a store its router opens later (a wiki
// kept whole in the store openStore names, whose database can't be
// opened): every call fails, never "no page", the failed open isn't kept,
// and the next OpenPages tries again.
// Not parallel: it sets the opener.
func TestPagestoreTriesAgainAfterOpenPagesFailed(t *testing.T) {
	st, fake := openStoreFaked(t)
	ctx := context.Background()
	st.ClosePages()
	opens, openErr := 0, error(os.ErrNotExist)
	setAlone(t, &openStore, &Opener{Caps: openStore.Caps,
		Open: func(string, storage.NameRules, bool) (storage.Store, error) { opens++; return fake, openErr }})
	if _, err := st.OpenPages(pagestoreRules).Stat(ctx, "main/a"); err == nil || errors.Is(err, storage.ErrNotExist) {
		t.Errorf("Stat with the store not opened: %v, want an error other than no page", err)
	}
	if opens != 1 {
		t.Fatalf("%d opens by the first OpenPages, want 1", opens)
	}
	openErr = nil
	if _, err := st.OpenPages(pagestoreRules).Stat(ctx, "main/a"); !errors.Is(err, storage.ErrNotExist) {
		t.Errorf("Stat once the store opens: %v, want the store's own answer, no page", err)
	}
	if opens != 2 {
		t.Errorf("%d opens after the second OpenPages, want 2", opens)
	}
}

// A store that couldn't be opened answers every call with why: no name
// is free (Taken), no slug has a file (PagePath), no listing is empty,
// no version handed in is in its form (VersionForm), and no file of its
// Files is "not there".
func TestPagestoreUnopenedAnswersNothingAsNotThere(t *testing.T) {
	t.Parallel()
	st := startedStore(t, map[string]string{"main/a": "# A\n"})
	ctx := context.Background()
	st.Cfg.Data = filepath.Join(t.TempDir(), "nowhere")
	p := st.OpenPages(pagestoreRules)
	if taken, err := p.Taken(ctx, layouttest.Space("main", "dev")); err == nil && !taken {
		t.Error("Taken: free")
	}
	if path, err := p.PagePath(ctx, "main/a"); err == nil || path != "" {
		t.Errorf("PagePath: %q, %v", path, err)
	}
	if _, err := p.Stat(ctx, "main/a"); err == nil || errors.Is(err, storage.ErrNotExist) {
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
	if h, err := p.HistoryOf(mainStore); err == nil || h != nil || !strings.Contains(err.Error(), "can't be read now") {
		t.Errorf("HistoryOf: %v, %v", h, err)
	}
	if err := p.LogAll(ctx, storage.LogAll{In: storage.Whole()}, func(storage.VersionAt, storage.Change) bool { return true }); err == nil || !strings.Contains(err.Error(), "can't be read now") {
		t.Errorf("LogAll: %v", err)
	}
	if _, _, ok := p.Version("abcdef0"); ok {
		t.Error("Version: a version handed to a store that couldn't be opened")
	}
	files := p.Files()
	if f, err := files.Open(ctx, layouttest.Uploads(layouttest.Main, "a.png")); err == nil || f != nil || errors.Is(err, storage.ErrNotExist) {
		t.Errorf("Files.Open: %v", err)
	}
	if _, err := files.Stat(ctx, layouttest.Uploads(layouttest.Main, "a.png")); err == nil || errors.Is(err, storage.ErrNotExist) {
		t.Errorf("Files.Stat: %v", err)
	}
	if infos, err := files.List(ctx, layouttest.Uploads(layouttest.Main)); err == nil || infos != nil {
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
	t.Parallel()
	st, _, _ := landWritesOn(t, gitStoreRepo(t))
	ctx := context.Background()
	before := time.Now()
	text := "# A\n"
	if _, err := st.LandWrites(ctx, Landing{User: "alice", Draft: true, Writes: []storage.Write{{Rel: "main/a.md", Text: &text}}}); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"main/b.md", "main/c.md"} {
		if err := os.WriteFile(filepath.Join(st.Cfg.Data, rel), []byte("# "+rel+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	st.NoteDraft(filepath.Join(st.Cfg.Data, "main", "b.md"), "bob")
	ds, err := st.Drafts()
	if a, b := ds["main/a.md"], ds["main/b.md"]; err != nil || len(ds) != 2 || a.Writer() != "alice" || b.Writer() != "bob" ||
		a.Since.Before(before) || b.Since.Before(a.Since) || b.Since.After(time.Now()) {
		t.Errorf("Drafts: %v, %v; want a.md alice's, then b.md bob's, since they were written", ds, err)
	}
	if ws, err := st.Writers(); err != nil || !maps.Equal(ws, map[string]string{"main/a.md": "alice", "main/b.md": "bob"}) {
		t.Errorf("Writers: %v, %v", ws, err)
	}
	h, err := st.OpenPages(pagestoreRules).HistoryOf(mainStore)
	if err != nil {
		t.Fatal(err)
	}
	own, _, cancel, err := portHistory(st)
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	want := map[string]string{"main/a.md": "alice", "main/b.md": "bob", "main/c.md": ""}
	for name, h := range map[string]storage.History{"OpenPages": h, "the store's history": own} {
		us, err := h.Unversioned(ctx, storage.UnversionedAsk{In: storage.Whole()})
		got := map[string]string{}
		for _, u := range us {
			got["main/"+strings.TrimPrefix(u.Rel, "main/")] = u.Writer() // own names main/'s files without it
		}
		if err != nil || !maps.Equal(got, want) {
			t.Errorf("%s: Unversioned's writers: %v %v, want %v", name, got, err, want)
		}
	}
}

// On git a draft typed back to its version's text stays among the
// Drafts (noted at its write, no git status read) while Unversioned no
// longer lists it: a reader of Drafts asks Unversioned before acting.
func TestPagestoreDraftsMayListATextTypedBackToItsVersion(t *testing.T) {
	t.Parallel()
	st, _, _ := landWritesOn(t, gitStoreRepo(t))
	ctx := context.Background()
	v, d := "# A\n", "# A\ntyped\n"
	if _, err := st.LandWrites(ctx, Landing{User: "alice", Message: "Create a", Writes: []storage.Write{{Rel: "main/a.md", Text: &v}}}); err != nil {
		t.Fatal(err)
	}
	for _, text := range []*string{&d, &v} {
		if _, err := st.LandWrites(ctx, Landing{User: "alice", Draft: true, Writes: []storage.Write{{Rel: "main/a.md", Text: text}}}); err != nil {
			t.Fatal(err)
		}
	}
	own, _, cancel, err := portHistory(st)
	if err != nil {
		t.Fatal(err)
	}
	defer cancel()
	us, err := own.Unversioned(ctx, storage.UnversionedAsk{Rel: "a.md"})
	ds, derr := st.Drafts()
	if err != nil || derr != nil || len(us) != 0 || ds["main/a.md"].Writer() != "alice" {
		t.Errorf("Unversioned %v (%v), Drafts %v (%v): want none unversioned, a.md still alice's draft", us, err, ds, derr)
	}
}
