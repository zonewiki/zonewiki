package router

import (
	"context"
	"errors"
	"fmt"
	"io"
	"reflect"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/storage"
)

// underFake: a store that notes what under hands it and hands out
// answers in its own names (below dev), the same for every call.
type underFake struct {
	hooks   storage.Hooks
	rel     string // the last rel or slug asked of
	scope   storage.Scope
	landing storage.Landing
	log     storage.LogAsk
	diff    storage.DiffAsk
	deleted storage.DeletedAsk
	unver   storage.UnversionedAsk
	texts   []storage.At
	// textsErr: what TextsAt fails with after its texts
	textsErr error
	grep     storage.GrepAsk
}

// underSkipped: the fake's listing's error, a Skipped of its own names.
func underSkipped() error {
	return &storage.Skipped{Entries: []string{`"x": why`, "x: a store's own words"}, Folders: []string{"x"}, Pages: []string{"x/p"}, Unread: []string{"x/p"}, Files: []string{"x/f"}}
}

// underChange: the fake's version, a move of a.md to b.md.
var underChange = storage.Change{ID: "v1", Files: []storage.FileChange{{Rel: "b.md", How: storage.Moved, From: "a.md"}}}

func (f *underFake) Read(_ context.Context, slug string) (string, storage.Stamp, error) {
	f.rel = slug
	return "text", storage.Stamp{}, nil
}
func (f *underFake) Stat(_ context.Context, slug string) (storage.PageInfo, error) {
	f.rel = slug
	return storage.PageInfo{Slug: slug}, nil
}
func (f *underFake) Names(_ context.Context, in storage.Scope, see func(string) bool) error {
	f.scope = in
	see("a")
	return underSkipped()
}
func (f *underFake) List(_ context.Context, in storage.Scope, see func(storage.PageInfo) bool) error {
	f.scope = in
	see(storage.PageInfo{Slug: "a"})
	return nil
}
func (f *underFake) Texts(_ context.Context, in storage.Scope, see func(storage.PageInfo, string) bool) error {
	f.scope = in
	see(storage.PageInfo{Slug: "a"}, "text")
	return nil
}
func (f *underFake) Folders(_ context.Context, under string) ([]string, error) {
	f.rel = under
	return []string{strings.TrimPrefix(under+"/x", "/")}, nil
}
func (f *underFake) Land(_ context.Context, l storage.Landing) (storage.Landed, error) {
	f.landing = l
	d := storage.Landed{Changed: []string{"a.md"}, At: map[string]storage.Stamp{"a.md": {}}, Written: []string{"a.md"},
		Failed: []storage.WriteErr{{Rel: "b.md", Err: errors.New("no")}}}
	if f.hooks.Step != nil {
		if err := f.hooks.Step(storage.StepCommit, l); err != nil {
			return storage.Landed{}, err
		}
	}
	if f.hooks.Landed != nil {
		f.hooks.Landed(l, d)
	}
	return d, nil
}
func (f *underFake) Head(context.Context) (storage.Version, error)     { return "v1", nil }
func (f *underFake) Stamp(context.Context) (storage.Stamp, error)      { return storage.Stamp{}, nil }
func (f *underFake) Size(context.Context) (int64, error)               { return 1, nil }
func (f *underFake) Taken(_ context.Context, rel string) (bool, error) { f.rel = rel; return true, nil }
func (f *underFake) Log(_ context.Context, ask storage.LogAsk, see func(storage.Change) bool) error {
	f.log = ask
	see(underChange)
	return nil
}
func (f *underFake) Change(context.Context, storage.Version) (storage.Change, error) {
	return underChange, nil
}
func (f *underFake) Changes(_ context.Context, _ []storage.Version, _ storage.ChangesAsk, see func(storage.Change) bool) error {
	see(underChange)
	return nil
}
func (f *underFake) TextAt(_ context.Context, _ storage.Version, rel string) (string, error) {
	f.rel = rel
	return "text", nil
}
func (f *underFake) TextsAt(_ context.Context, ask []storage.At, see func(int, string, error) bool) error {
	f.texts = ask
	for i, a := range ask {
		if !see(i, "text of "+a.Rel, nil) {
			return nil
		}
	}
	return f.textsErr
}
func (f *underFake) OpenAt(_ context.Context, _ storage.Version, rel string) (io.ReadCloser, error) {
	f.rel = rel
	return io.NopCloser(strings.NewReader("text")), nil
}
func (f *underFake) CopyAt(_ context.Context, _ storage.Version, rel string, _ io.Writer) error {
	f.rel = rel
	return nil
}
func (f *underFake) SizeAt(_ context.Context, _ storage.Version, rel string) (int64, error) {
	f.rel = rel
	return 4, nil
}
func (f *underFake) SameAt(_ context.Context, _ storage.Version, rel string) (bool, error) {
	f.rel = rel
	return true, nil
}
func (f *underFake) Diff(_ context.Context, ask storage.DiffAsk) (string, error) {
	f.diff = ask
	return "--- a/a.md\n", nil
}
func (f *underFake) Deleted(_ context.Context, ask storage.DeletedAsk, see func(storage.Removal) bool) error {
	f.deleted = ask
	see(storage.Removal{Version: "v1", Rel: "a.md", To: "b.md"})
	see(storage.Removal{Version: "v1", Rel: "c.md"})
	return nil
}
func (f *underFake) Unversioned(_ context.Context, ask storage.UnversionedAsk) ([]storage.Unversioned, error) {
	f.unver = ask
	return []storage.Unversioned{{Rel: "u.md", How: storage.Changed}}, nil
}
func (f *underFake) VersionForm(v string) bool { return v == "v1" }
func (f *underFake) Files() storage.Files      { return underFakeFiles{f} }
func (f *underFake) Grep(_ context.Context, ask storage.GrepAsk) ([]storage.GrepHit, error) {
	f.grep = ask
	return []storage.GrepHit{{Slug: "a", Number: 1, Line: "a/b"}}, nil
}

// underFakeFiles: underFake's files.
type underFakeFiles struct{ f *underFake }

func (u underFakeFiles) Open(_ context.Context, rel string) (storage.File, error) {
	u.f.rel = rel
	return underFakeFile{strings.NewReader("bytes"), rel}, nil
}
func (u underFakeFiles) Stat(_ context.Context, rel string) (storage.FileInfo, error) {
	u.f.rel = rel
	return storage.FileInfo{Rel: rel}, nil
}
func (u underFakeFiles) List(_ context.Context, folder string) ([]storage.FileInfo, error) {
	u.f.rel = folder
	return []storage.FileInfo{{Rel: strings.TrimPrefix(folder+"/f.png", "/")}}, nil
}
func (u underFakeFiles) Entries(_ context.Context, in storage.Scope, see func(storage.Entry) bool) error {
	u.f.scope = in
	see(storage.Entry{Rel: "_assets/f.png"})
	return nil
}

// underFakeFile: an open file of underFake.
type underFakeFile struct {
	*strings.Reader
	rel string
}

func (underFakeFile) Close() error             { return nil }
func (f underFakeFile) Info() storage.FileInfo { return storage.FileInfo{Rel: f.rel} }

// underFields: a check of each field under translates (design-router
// 1.2), by "Type.Field": the wiki's literal dev/… rels in, the store's
// rels out, through a store under dev. TestUnderListsEveryRelField holds
// this list to the fields of the storage interface.
var underFields = map[string]func(t *testing.T, st storage.Store, f *underFake){
	"PageInfo.Slug": func(t *testing.T, st storage.Store, f *underFake) {
		p, err := st.Stat(underCtx, "dev/notes/a")
		underWant(t, "Stat", f.rel, "notes/a", p.Slug, "dev/notes/a", err)
		var got []string
		err = st.List(underCtx, storage.Whole(), func(p storage.PageInfo) bool { got = append(got, p.Slug); return true })
		underWant(t, "List", "", "", got, []string{"dev/a"}, err)
		got = nil
		err = st.Texts(underCtx, storage.Whole(), func(p storage.PageInfo, _ string) bool { got = append(got, p.Slug); return true })
		underWant(t, "Texts", "", "", got, []string{"dev/a"}, err)
		var names []string
		_ = st.Names(underCtx, storage.Whole(), func(s string) bool { names = append(names, s); return true })
		underWant(t, "Names", "", "", names, []string{"dev/a"}, nil)
		_, _, err = st.Read(underCtx, "dev/b")
		underWant(t, "Read", f.rel, "b", "", "", err)
		folders, err := st.Folders(underCtx, "dev/notes")
		underWant(t, "Folders", f.rel, "notes", folders, []string{"dev/notes/x"}, err)
		folders, err = st.Folders(underCtx, "dev")
		underWant(t, "Folders of the store's own folder", f.rel, "", folders, []string{"dev/x"}, err)
		taken, err := st.Taken(underCtx, "dev/Notes")
		underWant(t, "Taken", f.rel, "Notes", taken, true, err)
	},
	"Skipped.Folders": underSkippedCheck,
	"Skipped.Pages":   underSkippedCheck,
	"Skipped.Unread":  underSkippedCheck,
	"Skipped.Files":   underSkippedCheck,
	"Skipped.Entries": underSkippedCheck,
	"Write.Rel":       underLandCheck,
	"Write.From":      underLandCheck,
	"Expect.Rel":      underLandCheck,
	"Landing.Also":    underLandCheck,
	"Landed.Changed":  underLandCheck,
	"Landed.At":       underLandCheck,
	"Landed.Written":  underLandCheck,
	"WriteErr.Rel":    underLandCheck,
	"FileChange.Rel":  underChangeCheck,
	"FileChange.From": underChangeCheck,
	"LogAsk.Rel": func(t *testing.T, st storage.Store, f *underFake) {
		err := st.Log(underCtx, storage.LogAsk{Rel: "dev/a.md"}, func(storage.Change) bool { return true })
		underWant(t, "Log", f.log.Rel, "a.md", f.log.In, storage.Scope{}, err)
	},
	"LogAsk.In": func(t *testing.T, st storage.Store, f *underFake) {
		err := st.Log(underCtx, storage.LogAsk{In: storage.Under("dev/notes", "main")}, func(storage.Change) bool { return true })
		underWant(t, "Log", f.log.Rel, "", f.log.In, storage.Under("notes"), err)
		err = st.Log(underCtx, storage.LogAsk{In: storage.Under("Dev/Notes"), Fold: true}, func(storage.Change) bool { return true })
		underWant(t, "Log folded", f.log.Rel, "", f.log.In, storage.Under("notes"), err)
	},
	"DiffAsk.FromRel": underDiffCheck,
	"DiffAsk.ToRel":   underDiffCheck,
	"Removal.Rel":     underDeletedCheck,
	"Removal.To":      underDeletedCheck,
	"DeletedAsk.Rel":  underDeletedCheck,
	"DeletedAsk.In": func(t *testing.T, st storage.Store, f *underFake) {
		err := st.Deleted(underCtx, storage.DeletedAsk{In: storage.Under("dev/notes")}, func(storage.Removal) bool { return true })
		underWant(t, "Deleted", f.deleted.Rel, "", f.deleted.In, storage.Under("notes"), err)
	},
	"UnversionedAsk.Rel": underUnversionedCheck,
	"UnversionedAsk.In": func(t *testing.T, st storage.Store, f *underFake) {
		_, err := st.Unversioned(underCtx, storage.UnversionedAsk{In: storage.In("dev")})
		underWant(t, "Unversioned", f.unver.Rel, "", f.unver.In, storage.In(""), err)
	},
	"Unversioned.Rel": underUnversionedCheck,
	"At.Rel": func(t *testing.T, st storage.Store, f *underFake) {
		var got []string
		err := st.TextsAt(underCtx, []storage.At{{Version: "v1", Rel: "dev/a.md"}}, func(_ int, text string, _ error) bool { got = append(got, text); return true })
		underWant(t, "TextsAt", f.texts, []storage.At{{Version: "v1", Rel: "a.md"}}, got, []string{"text of a.md"}, err)
	},
	"FileInfo.Rel": func(t *testing.T, st storage.Store, f *underFake) {
		fi, err := st.Files().Stat(underCtx, "dev/_assets/f.png")
		underWant(t, "Files().Stat", f.rel, "_assets/f.png", fi.Rel, "dev/_assets/f.png", err)
		file, err := st.Files().Open(underCtx, "dev/_assets/g.png")
		if err != nil {
			t.Fatal(err)
		}
		underWant(t, "Files().Open", f.rel, "_assets/g.png", file.Info().Rel, "dev/_assets/g.png", file.Close())
		list, err := st.Files().List(underCtx, "dev/_assets")
		underWant(t, "Files().List", f.rel, "_assets", list, []storage.FileInfo{{Rel: "dev/_assets/f.png"}}, err)
	},
	"Entry.Rel": func(t *testing.T, st storage.Store, f *underFake) {
		var got []string
		err := st.Files().Entries(underCtx, storage.Under("dev/_assets"), func(e storage.Entry) bool { got = append(got, e.Rel); return true })
		underWant(t, "Files().Entries", "", "", got, []string{"dev/_assets/f.png"}, err)
		underWant(t, "Files().Entries' scope", "", "", f.scope, storage.Under("_assets"), nil)
	},
	"GrepAsk.In":   underGrepCheck,
	"GrepHit.Slug": underGrepCheck,
}

// underCtx: the tests' context.
var underCtx = context.Background()

// underWant: what the store was asked (asked, wanted inner) and what came out
// (got, wanted out), with no error.
func underWant[A, B any](t *testing.T, what string, asked, inner A, got, out B, err error) {
	t.Helper()
	if !reflect.DeepEqual(asked, inner) || !reflect.DeepEqual(got, out) || err != nil {
		t.Errorf("%s: asked %+v, handed out %+v, %v; want asked %+v, handed out %+v", what, asked, got, err, inner, out)
	}
}

func underSkippedCheck(t *testing.T, st storage.Store, f *underFake) {
	err := st.Names(underCtx, storage.Under("dev/x"), func(string) bool { return true })
	var s *storage.Skipped
	if !errors.As(err, &s) || !storage.OnlySkipped(err) || !strings.HasPrefix(err.Error(), "dev: ") {
		t.Fatalf("Names: %v; want a Skipped, the store's folder named", err)
	}
	underWant(t, "Names' Skipped", f.scope, storage.Under("x"), *s, storage.Skipped{Entries: []string{`"dev/x": why`, "x: a store's own words"},
		Folders: []string{"dev/x"}, Pages: []string{"dev/x/p"}, Unread: []string{"dev/x/p"}, Files: []string{"dev/x/f"}}, nil)
}

// TestUnderTranslatesASkippedWrapped: a Skipped wrapped with one %w is
// seen with the wiki's names, the wrapper's words kept around it.
func TestUnderTranslatesASkippedWrapped(t *testing.T) {
	t.Parallel()
	err := Below("dev").err(fmt.Errorf("listing: %w (late)", underSkipped()))
	var s *storage.Skipped
	if !errors.As(err, &s) || !storage.OnlySkipped(err) {
		t.Fatalf("err: %v; want a Skipped", err)
	}
	out := storage.Skipped{Entries: []string{`"dev/x": why`, "x: a store's own words"},
		Folders: []string{"dev/x"}, Pages: []string{"dev/x/p"}, Unread: []string{"dev/x/p"}, Files: []string{"dev/x/f"}}
	underWant(t, "the wrapped Skipped", "", "", *s, out, nil)
	if text := "dev: listing: " + out.Error() + " (late)"; err.Error() != text {
		t.Errorf("err: %q; want %q", err.Error(), text)
	}
}

// TestUnderKeepsAJoinWithoutSkipped: an error wrapping several with no
// Skipped among them is handed on as it is, its type and words kept, as
// one wrapping one is (review 2, finding 5).
func TestUnderKeepsAJoinWithoutSkipped(t *testing.T) {
	t.Parallel()
	inner := fmt.Errorf("%w and %w", io.EOF, io.ErrUnexpectedEOF)
	err := Below("dev").err(inner)
	if errors.Unwrap(err) != inner || err.Error() != "dev: "+inner.Error() {
		t.Errorf("err: %q, under it %#v; want %#v as it is, the store's folder named", err, errors.Unwrap(err), inner)
	}
}

func underLandCheck(t *testing.T, st storage.Store, f *underFake) {
	var hooked []any
	f.hooks = Below("dev").Hooks(storage.Hooks{
		Step:   func(s storage.Step, l storage.Landing) error { hooked = append(hooked, s, l); return nil },
		Landed: func(l storage.Landing, d storage.Landed) { hooked = append(hooked, l, d) },
	})
	l := storage.Landing{User: "alice", Message: "dev/a.md moved", Also: []string{"dev/c.md"},
		Writes: []storage.Write{{Rel: "dev/b.md", From: "dev/a.md"}, {Rel: "dev/x.md"}},
		Expect: []storage.Expect{{Rel: "dev/a.md"}}}
	d, err := st.Land(underCtx, l)
	inner := storage.Landing{User: "alice", Message: "dev/a.md moved", Also: []string{"c.md"},
		Writes: []storage.Write{{Rel: "b.md", From: "a.md"}, {Rel: "x.md"}},
		Expect: []storage.Expect{{Rel: "a.md"}}}
	out := storage.Landed{Changed: []string{"dev/a.md"}, At: map[string]storage.Stamp{"dev/a.md": {}}, Written: []string{"dev/a.md"},
		Failed: []storage.WriteErr{{Rel: "dev/b.md", Err: errors.New("no")}}}
	underWant(t, "Land", f.landing, inner, d, out, err)
	underWant(t, "the Step and Landed hooks", "", "", hooked, []any{storage.StepCommit, l, l, out}, nil)
	_, err = st.Land(underCtx, storage.Landing{Writes: []storage.Write{{Rel: "dev/a.md", From: "main/a.md"}}})
	if !errors.Is(err, storage.ErrBadName) {
		t.Errorf("a move from another store's rel: %v; want ErrBadName", err)
	}
}

func underChangeCheck(t *testing.T, st storage.Store, f *underFake) {
	out := []storage.FileChange{{Rel: "dev/b.md", How: storage.Moved, From: "dev/a.md"}}
	c, err := st.Change(underCtx, "v1")
	underWant(t, "Change", "", "", c.Files, out, err)
	var got []storage.FileChange
	err = st.Log(underCtx, storage.LogAsk{In: storage.Whole()}, func(c storage.Change) bool { got = append(got, c.Files...); return true })
	underWant(t, "Log", "", "", got, out, err)
	got = nil
	err = st.Changes(underCtx, []storage.Version{"v1"}, storage.ChangesAsk{}, func(c storage.Change) bool { got = append(got, c.Files...); return true })
	underWant(t, "Changes", "", "", got, out, err)
	if underChange.Files[0].Rel != "b.md" {
		t.Error("the store's own Change was changed")
	}
}

func underDiffCheck(t *testing.T, st storage.Store, f *underFake) {
	d, err := st.Diff(underCtx, storage.DiffAsk{From: "v1", FromRel: "dev/a.md", ToRel: "dev/b.md"})
	underWant(t, "Diff", f.diff, storage.DiffAsk{From: "v1", FromRel: "a.md", ToRel: "b.md"}, d, "--- a/a.md\n", err)
	_, err = st.Diff(underCtx, storage.DiffAsk{FromRel: "dev/a.md"})
	underWant(t, "Diff to now", f.diff, storage.DiffAsk{FromRel: "a.md"}, "", "", err)
}

func underDeletedCheck(t *testing.T, st storage.Store, f *underFake) {
	var got []storage.Removal
	err := st.Deleted(underCtx, storage.DeletedAsk{Rel: "dev/a.md"}, func(m storage.Removal) bool { got = append(got, m); return true })
	underWant(t, "Deleted", f.deleted.Rel, "a.md", got, []storage.Removal{{Version: "v1", Rel: "dev/a.md", To: "dev/b.md"},
		{Version: "v1", Rel: "dev/c.md"}}, err)
}

func underUnversionedCheck(t *testing.T, st storage.Store, f *underFake) {
	un, err := st.Unversioned(underCtx, storage.UnversionedAsk{Rel: "dev/u.md"})
	underWant(t, "Unversioned", f.unver.Rel, "u.md", un, []storage.Unversioned{{Rel: "dev/u.md", How: storage.Changed}}, err)
}

func underGrepCheck(t *testing.T, st storage.Store, f *underFake) {
	g, ok := storage.GrepperOf(st)
	if !ok {
		t.Fatal("no Grepper")
	}
	hits, err := g.Grep(underCtx, storage.GrepAsk{Pattern: "dev/", In: storage.Under("dev/a")})
	underWant(t, "Grep", f.grep, storage.GrepAsk{Pattern: "dev/", In: storage.Under("a")}, hits,
		[]storage.GrepHit{{Slug: "dev/a", Number: 1, Line: "a/b"}}, err)
}

// TextsAt keeps each file's place in the ask, with names of other stores
// among them (not there, in their turn, the store never asked), hands the
// store's failure on with none of the files after it called not there, and
// stops where see says so.
func TestUnderKeepsEachTextsPlace(t *testing.T) {
	t.Parallel()
	ask := []storage.At{{Version: "v1", Rel: "main/a.md"}, {Version: "v1", Rel: "dev/b.md"}, {Version: "v2", Rel: "devs/a.md"},
		{Version: "v2", Rel: "dev/c.md"}, {Version: "v1", Rel: "main/d.md"}}
	want := []string{"0 not there", "1 text of b.md", "2 not there", "3 text of c.md", "4 not there"}
	read := func(f *underFake, stopAt int) (got []string, err error) {
		err = under("dev", f).TextsAt(underCtx, ask, func(i int, text string, err error) bool {
			if errors.Is(err, storage.ErrNotExist) && text == "" {
				text = "not there"
			}
			got = append(got, fmt.Sprintf("%d %s", i, text))
			return i != stopAt
		})
		return got, err
	}
	f := &underFake{}
	if got, err := read(f, -1); err != nil || !slices.Equal(got, want) || !slices.Equal(f.texts, []storage.At{{Version: "v1", Rel: "b.md"}, {Version: "v2", Rel: "c.md"}}) {
		t.Errorf("TextsAt: %q %v, the store asked %+v; want %q", got, err, f.texts, want)
	}
	for stopAt := range ask {
		if got, err := read(&underFake{}, stopAt); err != nil || !slices.Equal(got, want[:stopAt+1]) {
			t.Errorf("TextsAt stopped at %d: %q %v", stopAt, got, err)
		}
	}
	if got, err := read(&underFake{textsErr: io.ErrUnexpectedEOF}, -1); !errors.Is(err, io.ErrUnexpectedEOF) || !slices.Equal(got, want[:4]) {
		t.Errorf("TextsAt of a failing store: %q %v; want its failure, nothing said of the last", got, err)
	}
}

// under translates every field it lists, in and out, between the wiki's
// literal dev/… rels and the store's (design-router 1.2).
func TestUnderTranslatesEachRelField(t *testing.T) {
	t.Parallel()
	for _, name := range slices.Sorted(func(yield func(string) bool) {
		for k := range underFields {
			if !yield(k) {
				return
			}
		}
	}) {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := &underFake{}
			underFields[name](t, under("dev", f), f)
		})
	}
}

// A rel of no store under dev is not there to a read, refused to a
// landing and to Taken (never "free"), and nothing to a listing or a
// question about a scope beside dev, which asks the store nothing.
func TestUnderKeepsOtherStoresRelsOut(t *testing.T) {
	t.Parallel()
	f := &underFake{}
	st := under("dev", f)
	for _, rel := range []string{"main/a.md", "devs/a.md", "de", "", "dev/"} {
		if _, _, err := st.Read(underCtx, rel); !errors.Is(err, storage.ErrNotExist) {
			t.Errorf("Read(%q): %v; want ErrNotExist", rel, err)
		}
		if _, err := st.TextAt(underCtx, "v1", rel); !errors.Is(err, storage.ErrNotExist) {
			t.Errorf("TextAt(%q): %v; want ErrNotExist", rel, err)
		}
		if _, err := st.Files().Open(underCtx, rel); !errors.Is(err, storage.ErrNotExist) {
			t.Errorf("Files().Open(%q): %v; want ErrNotExist", rel, err)
		}
		if taken, err := st.Taken(underCtx, rel); taken || !errors.Is(err, storage.ErrBadName) {
			t.Errorf("Taken(%q): %v, %v; want ErrBadName", rel, taken, err)
		}
		if _, err := st.Land(underCtx, storage.Landing{Writes: []storage.Write{{Rel: rel}}}); !errors.Is(err, storage.ErrBadName) {
			t.Errorf("Land of %q: %v; want ErrBadName", rel, err)
		}
		if f.rel != "" || f.landing.Writes != nil {
			t.Fatalf("%q reached the store: %q, %+v", rel, f.rel, f.landing)
		}
	}
	called := false
	see := func(string) bool { called = true; return true }
	for _, in := range []storage.Scope{storage.Under("main"), storage.In(""), {}} {
		if err := st.Names(underCtx, in, see); err != nil || called {
			t.Errorf("Names(%+v): %v, called %v; want nothing", in, err, called)
		}
	}
	if !reflect.DeepEqual(f.scope, storage.Scope{}) {
		t.Errorf("a scope beside dev reached the store: %+v", f.scope)
	}
	if under("", f) != storage.Store(f) {
		t.Error(`under("") is not the store as it is`)
	}
}

// The store's folder named as a file is no file of the store: a
// question about it asks the store nothing, never one about the store's
// whole (Rel "" and In Whole() would be every version). Only a folder's
// question (Folders, Files().List) reads it as the store's top.
func TestUnderAsksNothingOfItsFolderAsAFile(t *testing.T) {
	t.Parallel()
	f := &underFake{}
	st := under("dev", f)
	whole := storage.Whole()
	if err := st.Log(underCtx, storage.LogAsk{Rel: "dev", In: whole}, func(storage.Change) bool { return true }); err != nil || !reflect.DeepEqual(f.log, storage.LogAsk{}) {
		t.Errorf("Log of the file dev: %v, the store asked %+v; want nothing asked", err, f.log)
	}
	if err := st.Deleted(underCtx, storage.DeletedAsk{Rel: "dev", In: whole}, func(storage.Removal) bool { return true }); err != nil || !reflect.DeepEqual(f.deleted, storage.DeletedAsk{}) {
		t.Errorf("Deleted of the file dev: %v, the store asked %+v; want nothing asked", err, f.deleted)
	}
	if got, err := st.Unversioned(underCtx, storage.UnversionedAsk{Rel: "dev", In: whole}); err != nil || got != nil || !reflect.DeepEqual(f.unver, storage.UnversionedAsk{}) {
		t.Errorf("Unversioned of the file dev: %v, %v, the store asked %+v; want nothing asked", got, err, f.unver)
	}
	if _, err := st.Diff(underCtx, storage.DiffAsk{FromRel: "dev"}); !errors.Is(err, storage.ErrNotExist) || !reflect.DeepEqual(f.diff, storage.DiffAsk{}) {
		t.Errorf("Diff of the file dev: %v, the store asked %+v; want ErrNotExist", err, f.diff)
	}
	if _, _, err := st.Read(underCtx, "dev"); !errors.Is(err, storage.ErrNotExist) {
		t.Errorf("Read of dev: %v; want ErrNotExist", err)
	}
	if _, err := st.Land(underCtx, storage.Landing{Writes: []storage.Write{{Rel: "dev"}}}); !errors.Is(err, storage.ErrBadName) {
		t.Errorf("Land of dev: %v; want ErrBadName", err)
	}
	if taken, err := st.Taken(underCtx, "dev"); taken || !errors.Is(err, storage.ErrBadName) {
		t.Errorf("Taken(dev): %v, %v; want ErrBadName", taken, err)
	}
	if f.rel != "" {
		t.Errorf("the file dev reached the store as %q", f.rel)
	}
	if got, err := st.Folders(underCtx, "dev"); err != nil || !reflect.DeepEqual(got, []string{"dev/x"}) {
		t.Errorf("Folders(dev): %q, %v; want the store's top, [dev/x]", got, err)
	}
}

// underUntouched: the fields of the storage interface that hold a string
// under leaves as it is, each with why.
var underUntouched = map[string]string{
	"Landing.User": "a user's name", "Landing.Email": "an address", "Landing.Message": "the commit's words",
	"Write.Text":          "a page's text",
	"Landed.Version":      "a version",
	"Landed.Parent":       "a version",
	"Change.ID":           "a version",
	"Change.Parents":      "versions",
	"Change.Author":       "a user's name",
	"Change.Email":        "an address",
	"Change.Message":      "the commit's words",
	"At.Version":          "a version",
	"LogAsk.Author":       "a user's name",
	"LogAsk.After":        "a version",
	"LogAsk.Upto":         "a version",
	"LogAsk.Before":       "a version",
	"DiffAsk.From":        "a version",
	"DiffAsk.To":          "a version",
	"Removal.Version":     "a version",
	"Removal.Parent":      "a version",
	"Removal.Text":        "a page's text",
	"DeletedAsk.After":    "a version",
	"Unversioned.Writers": "users' names",
	"GrepAsk.Pattern":     "a regex",
	"GrepHit.Line":        "a page's line",
	"GrepError.Pattern":   "the dialect's words",
	"GrepError.Detail":    "the grep's words",
}

// Every field of the storage interface's asks and answers that holds a
// string, strings, a map keyed by one, or a Scope is in underFields
// (translated, and checked) or underUntouched: a field added later fails
// here until it is placed.
func TestUnderListsEveryRelField(t *testing.T) {
	t.Parallel()
	seen := map[reflect.Type]bool{}
	var fields []string
	var walk func(reflect.Type)
	walk = func(ty reflect.Type) {
		if seen[ty] {
			return
		}
		seen[ty] = true
		switch ty.Kind() {
		case reflect.Pointer, reflect.Slice:
			walk(ty.Elem())
		case reflect.Map:
			walk(ty.Key())
			walk(ty.Elem())
		case reflect.Func:
			for i := range ty.NumIn() {
				walk(ty.In(i))
			}
			for i := range ty.NumOut() {
				walk(ty.Out(i))
			}
		case reflect.Interface:
			for i := range ty.NumMethod() {
				walk(ty.Method(i).Type)
			}
		case reflect.Struct:
			if ty.PkgPath() != reflect.TypeFor[storage.Scope]().PkgPath() {
				return
			}
			for _, fl := range reflect.VisibleFields(ty) {
				if !fl.IsExported() || fl.Anonymous {
					continue
				}
				if underStringy(fl.Type) {
					fields = append(fields, ty.Name()+"."+fl.Name)
				}
				walk(fl.Type)
			}
		}
	}
	for _, ty := range []reflect.Type{reflect.TypeFor[storage.Store](), reflect.TypeFor[storage.Files](),
		reflect.TypeFor[storage.File](), reflect.TypeFor[storage.Grepper](), reflect.TypeFor[storage.Hooks](),
		reflect.TypeFor[storage.Skipped](), reflect.TypeFor[storage.GrepError]()} {
		walk(ty)
	}
	for _, name := range fields {
		_, done := underFields[name]
		if _, why := underUntouched[name]; done == why {
			t.Errorf("%s: in underFields %v, in underUntouched %v; want it in one of them", name, done, why)
		}
	}
	for name := range underFields {
		if !slices.Contains(fields, name) {
			t.Errorf("underFields names %s, no field of the storage interface", name)
		}
	}
	for name := range underUntouched {
		if !slices.Contains(fields, name) {
			t.Errorf("underUntouched names %s, no field of the storage interface", name)
		}
	}
}

// underStringy: ty holds a string a rel could be: a string, a pointer, slice
// or map of strings (or keyed by them), or a Scope.
func underStringy(ty reflect.Type) bool {
	switch ty.Kind() {
	case reflect.String:
		return true
	case reflect.Pointer, reflect.Slice:
		return underStringy(ty.Elem())
	case reflect.Map:
		return underStringy(ty.Key()) || underStringy(ty.Elem())
	}
	return ty == reflect.TypeFor[storage.Scope]()
}
