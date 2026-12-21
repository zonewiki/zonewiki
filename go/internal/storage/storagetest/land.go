// The store's contract beyond its pages (RunStore): Land all or none but
// for its MayFail writes, an Expect that doesn't hold refusing the whole
// Landing, the name rules on every write, drafts without a version, the
// hook after each version; Size and Taken never answering less where they
// can't tell. A store that lacks an operation yet is on onlyYet.

package storagetest

import (
	"context"
	"errors"
	"io"
	"maps"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
)

// StoreMaker: as Maker, the store opened with hooks too.
type StoreMaker func(t *testing.T, rules storage.NameRules, hooks storage.Hooks, files map[string]string) storage.Pages

// onlyYet: the operations of storage.Store (beyond storage.Pages) that a
// store has not yet, "store operation" to the piece of the storage design
// that brings it. RunStore fails for a store that has one listed here
// (take the line out) and for one that lacks one not listed: the list only
// gets shorter, and is empty when both stores are whole (B6.8).
var onlyYet = map[string]string{}

// storeContract: an operation of storage.Store beyond the pages: whether
// a store has it, and its contract.
type storeContract struct {
	has func(storage.Pages) bool
	run func(t *testing.T, make StoreMaker, unlistable Unlistable, failing Failing)
}

// storeContracts: every operation of storage.Store beyond storage.Pages,
// by its name.
var storeContracts = map[string]storeContract{
	"Files": {func(p storage.Pages) bool { _, ok := p.(filesStore); return ok }, contractFiles},
	"Land":  {func(p storage.Pages) bool { _, ok := p.(storage.Lander); return ok }, contractLand},
	"Size":  {func(p storage.Pages) bool { _, ok := p.(sizer); return ok }, contractSize},
	"Taken": {func(p storage.Pages) bool { _, ok := p.(taker); return ok }, contractTaken},
}

type sizer interface {
	Size(ctx context.Context) (int64, error)
}

type taker interface {
	Taken(ctx context.Context, rel string) (bool, error)
}

// RunStore: the store's contract beyond its pages (RunPages), each
// operation a subtest of its name, for the store named store (as onlyYet
// names it); an operation of storage.Store without a contract fails it
// (storage.History's are RunHistory's and RunHistoryWriters', which each
// store's tests run with the store's own way of making versions),
// and so does one the store lacks that onlyYet doesn't list, or has that
// it does. failing makes a file the store can't read (Files' contract).
func RunStore(t *testing.T, store string, make StoreMaker, unlistable Unlistable, failing Failing) {
	t.Helper()
	st := make(t, Rules(), storage.Hooks{}, nil)
	full := reflect.TypeFor[storage.Store]()
	pages := reflect.TypeFor[storage.Pages]()
	hist := reflect.TypeFor[storage.History]()
	for i := range full.NumMethod() {
		name := full.Method(i).Name
		_, page := pages.MethodByName(name)
		if _, past := hist.MethodByName(name); page || past {
			continue
		}
		c, ok := storeContracts[name]
		if !ok {
			t.Errorf("storage.Store.%s has no contract test: every operation of the interface is held for every store", name)
			continue
		}
		piece, listed := onlyYet[store+" "+name]
		switch has := c.has(st); {
		case has && listed:
			t.Errorf("the %s store has %s, which onlyYet says %s brings: take its line out", store, name, piece)
		case !has && !listed:
			t.Errorf("the %s store lacks storage.Store.%s, and onlyYet doesn't name the piece that brings it", store, name)
		case has:
			t.Run(name, func(t *testing.T) { c.run(t, make, unlistable, failing) })
		}
	}
	t.Run("below the top", func(t *testing.T) { contractLandBelowTop(t, make) })
	for key := range onlyYet {
		if s, name, _ := strings.Cut(key, " "); s == store {
			if _, ok := full.MethodByName(name); !ok {
				t.Errorf("onlyYet names %q, no operation of storage.Store", key)
			}
		}
	}
}

// contractLandBelowTop: a store below the wiki's top (NameRules.BelowTop)
// lands a page in its lost+found, which it then holds (Taken) and reads,
// as a store at the top refuses it (refusedRels).
func contractLandBelowTop(t *testing.T, make StoreMaker) {
	ctx := context.Background()
	st := make(t, Rules().Below(place.SpaceStores.MainFolder()), storage.Hooks{}, map[string]string{"lost+found/a.md": "# A\n"})
	if tk, ok := st.(taker); ok {
		if got, err := tk.Taken(ctx, "lost+found/a.md"); err != nil || !got {
			t.Errorf("Taken(lost+found/a.md): %v, %v", got, err)
		}
	}
	ld, ok := st.(storage.Lander)
	if !ok {
		return
	}
	if _, err := ld.Land(ctx, storage.Landing{User: "alice", Message: "c", Writes: []storage.Write{{Rel: "lost+found/c.md", Text: Text("# C\n")}}}); err != nil {
		t.Fatalf("Land lost+found/c.md: %v", err)
	}
	if text, _, err := st.Read(ctx, "lost+found/c"); err != nil || text != "# C\n" {
		t.Errorf("Read lost+found/c: %q, %v", text, err)
	}
}

// landWiki: what each of Land's contract tests starts from.
var landWiki = map[string]string{"main/index.md": "# Home\n", "main/notes/a.md": "# A\n", "main/notes/b.md": "# B\n"}

// hooked: the Landed hook's calls, in their order.
type hooked struct {
	mu  sync.Mutex
	got []storage.Landed
}

func (h *hooked) hooks() storage.Hooks {
	return storage.Hooks{Landed: func(_ storage.Landing, d storage.Landed) {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.got = append(h.got, d)
	}}
}

func (h *hooked) calls() []storage.Landed {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.got)
}

// landPages: a store's pages and its Land, what Land's contract asks of
// a store (one without Size yet among them: onlyYet).
type landPages interface {
	storage.Pages
	storage.Lander
}

// landStore: a new store of landWiki, and its hook's calls.
func landStore(t *testing.T, make StoreMaker) (landPages, *hooked) {
	h := &hooked{}
	return make(t, Rules(), h.hooks(), maps.Clone(landWiki)).(landPages), h
}

// Text: a pointer to text, for a Write.
func Text(text string) *string { return &text }

// contractLand: Land's contract, a subtest each.
func contractLand(t *testing.T, make StoreMaker, _ Unlistable, _ Failing) {
	ctx := context.Background()
	for name, f := range map[string]func(t *testing.T, ctx context.Context, st landPages, h *hooked){
		"puts in one version":             landPuts,
		"same bytes make no version":      landSameBytes,
		"an Expect that moved refuses":    landExpect,
		"all or none":                     landAllOrNone,
		"a MayFail write may fail":        landMayFail,
		"names the rules refuse":          landBadNames,
		"a path named twice refuses":      landPathTwice,
		"Placing once, before the hook":   landPlacingOnce,
		"placed once when taken back":     landPlacingTakenBack,
		"a rel in two segments":           landSegmentsTwice,
		"two segments taken back whole":   landSegmentsTakenBack,
		"a reader sees a task somewhere":  landPlacingReaders,
		"removes and moves":               landRemovesAndMoves,
		"a draft makes no version":        landDraft,
		"Also adds nothing versioned":     landAlsoVersioned,
		"an ended context writes nothing": landEndedContext,
		"a body is called once per try":   landBodyPerTry,
		"a body of another size refuses":  landBodySize,
		"a body only alone refuses":       landBodyRefused,
		"no file over a folder or a file": landFileClash,
		"a MayFail body fails alone":      landBodyMayFail,
		"a folder emptied takes a file":   landFolderEmptied,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			st, h := landStore(t, make)
			f(t, ctx, st, h)
		})
	}
	t.Run("a task landing", func(t *testing.T) { contractTaskLanding(t, make, nil, nil) })
}

// landTexts: the pages' texts by slug, and their stamps, the missing ones
// absent: what a refused Land must leave as it was.
func landTexts(t *testing.T, ctx context.Context, st landPages) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := st.Texts(ctx, storage.Whole(), func(pi storage.PageInfo, text string) bool {
		out[pi.Slug] = text + "@" + pi.At.String()
		return true
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func landPuts(t *testing.T, ctx context.Context, st landPages, h *hooked) {
	_, before, _ := st.Read(ctx, "main/notes/a")
	d, err := st.Land(ctx, storage.Landing{User: "alice", Message: "two", Writes: []storage.Write{
		{Rel: "main/notes/c.md", Text: Text("# C\r\n")}, {Rel: "main/index.md", Text: Text("# Home 2\n")},
	}, Expect: []storage.Expect{{Rel: "main/notes/c.md"}}})
	if err != nil || d.Version == "" || !d.Tells || len(d.Failed) != 0 {
		t.Fatalf("%+v, %v", d, err)
	}
	if slices.Sort(d.Changed); !slices.Equal(d.Changed, []string{"main/index.md", "main/notes/c.md"}) || !slices.Equal(d.Written, []string{"main/notes/c.md", "main/index.md"}) {
		t.Errorf("changed %q, written %q", d.Changed, d.Written)
	}
	for slug, want := range map[string]string{"main/notes/c": "# C\n", "main/index": "# Home 2\n"} {
		if text, at, err := st.Read(ctx, slug); err != nil || text != want || at != d.At[slug+".md"] || at.IsZero() {
			t.Errorf("%s: %q at %v, %v; landed at %v", slug, text, at, err, d.At[slug+".md"])
		}
	}
	if _, after, _ := st.Read(ctx, "main/notes/a"); after != before {
		t.Error("a page no write named has another stamp")
	}
	if got := h.calls(); len(got) != 1 || got[0].Version != d.Version {
		t.Errorf("the hook was called %d times (%+v), want once with %s", len(got), got, d.Version)
	}
	landParent(t, ctx, st, h, d)
}

// landParent: a second version after d's: its parent d's, not told
// (Quiet), the hook's call after d's.
func landParent(t *testing.T, ctx context.Context, st landPages, h *hooked, d storage.Landed) {
	d2, err := st.Land(ctx, storage.Landing{User: "bob", Quiet: true, Writes: []storage.Write{{Rel: "main/notes/c.md", Text: Text("# C 2\n")}}})
	if err != nil || d2.Parent != d.Version || d2.Version == d.Version || d2.Version == "" || d2.Tells {
		t.Errorf("the second version: %+v, %v; want the parent %s and Tells false (Quiet)", d2, err, d.Version)
	}
	if got := h.calls(); len(got) != 2 || got[1].Version != d2.Version {
		t.Errorf("the hook's calls %+v: want the second version's after the first's", got)
	}
}

func landSameBytes(t *testing.T, ctx context.Context, st landPages, h *hooked) {
	d, err := st.Land(ctx, storage.Landing{User: "alice", Writes: []storage.Write{{Rel: "main/notes/a.md", Text: Text("# A\n")}}})
	if err != nil || d.Version != "" || len(d.Changed) != 0 || !slices.Equal(d.Written, []string{"main/notes/a.md"}) {
		t.Errorf("%+v, %v: want no version, nothing changed", d, err)
	}
	if got := h.calls(); len(got) != 0 {
		t.Errorf("the hook was called for no version: %+v", got)
	}
}

func landExpect(t *testing.T, ctx context.Context, st landPages, h *hooked) {
	_, at, err := st.Read(ctx, "main/notes/a")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.Land(ctx, storage.Landing{Writes: []storage.Write{{Rel: "main/notes/a.md", Text: Text("# A 2\n")}}, Expect: []storage.Expect{{Rel: "main/notes/a.md", At: at}}}); err != nil {
		t.Fatalf("an Expect that holds: %v", err)
	}
	was := landTexts(t, ctx, st)
	hooks := len(h.calls())
	for name, e := range map[string]storage.Expect{
		"a stamp it had before": {Rel: "main/notes/a.md", At: at},
		"not there, but it is":  {Rel: "main/notes/b.md"},
		"there, but it isn't":   {Rel: "main/notes/missing.md", At: at},
	} {
		_, err := st.Land(ctx, storage.Landing{Writes: []storage.Write{
			{Rel: "main/notes/new.md", Text: Text("x")}, {Rel: "main/notes/b.md", Text: Text("y")},
		}, Expect: []storage.Expect{{Rel: "main/notes/new.md"}, e}})
		if !errors.Is(err, storage.ErrChanged) {
			t.Errorf("%s: %v, want ErrChanged", name, err)
		}
		if now := landTexts(t, ctx, st); !maps.Equal(now, was) {
			t.Errorf("%s: written though refused: %q, was %q", name, now, was)
		}
	}
	if len(h.calls()) != hooks {
		t.Error("the hook was called for a refused Land")
	}
}

func landAllOrNone(t *testing.T, ctx context.Context, st landPages, h *hooked) {
	was := landTexts(t, ctx, st)
	for name, last := range map[string]storage.Write{
		"a removal of what isn't there": {Rel: "main/notes/missing.md"},
		"a move from what isn't there":  {Rel: "main/notes/moved.md", From: "main/notes/missing.md"},
		"a move onto what is there":     {Rel: "main/index.md", From: "main/notes/a.md"},
	} {
		var writes []storage.Write // each path named once (NamedTwice)
		for _, w := range []storage.Write{{Rel: "main/notes/new.md", Text: Text("x")}, {Rel: "main/index.md", Text: Text("changed")}, {Rel: "main/notes/b.md", Text: nil, From: ""}} {
			if w.Rel != last.Rel && w.Rel != last.From {
				writes = append(writes, w)
			}
		}
		d, err := st.Land(ctx, storage.Landing{User: "alice", Writes: append(writes, last)})
		if err == nil || errors.Is(err, storage.ErrChanged) || errors.Is(err, storage.ErrBadName) || len(d.Written) != 0 || d.Version != "" {
			t.Errorf("%s: %+v, %v; want the write's own error, nothing written", name, d, err)
		}
		if now := landTexts(t, ctx, st); !maps.Equal(now, was) {
			t.Errorf("%s: a part was written: %q, was %q", name, now, was)
		}
	}
	if got := h.calls(); len(got) != 0 {
		t.Errorf("the hook was called for a failed Land: %+v", got)
	}
	landTakesBackFolders(t, ctx, st, was)
}

// landTakesBackFolders: a Landing of pages in new folders that fails at
// its last placing (PlacingFailer's, or a Body that fails) leaves none of
// them, and none of the folders made for them: a file takes each name.
func landTakesBackFolders(t *testing.T, ctx context.Context, st landPages, was map[string]string) {
	last := storage.Write{Rel: "main/notes/fails.md", Size: 1, Body: func(io.Writer) error { return errors.New("the source failed") }}
	if f, ok := st.(PlacingFailer); ok {
		f.FailPlacing("main/notes/fails.md")
		last = storage.Write{Rel: "main/notes/fails.md", Text: Text("F")}
	}
	d, err := st.Land(ctx, storage.Landing{User: "alice", Writes: []storage.Write{
		{Rel: "x/y/1.md", Text: Text("1")}, {Rel: "z/2.md", Text: Text("2")}, last}})
	if err == nil || len(d.Written) != 0 || d.Version != "" {
		t.Errorf("new folders, the last placing failing: %+v, %v; want its error, nothing written", d, err)
	}
	if now := landTexts(t, ctx, st); !maps.Equal(now, was) {
		t.Errorf("new folders: a part was written: %q, was %q", now, was)
	}
	for _, rel := range []string{"x", "z"} {
		if _, err := st.Land(ctx, storage.Landing{Writes: []storage.Write{{Rel: rel, Text: Text("a file")}}}); err != nil {
			t.Errorf("a file at %s, a folder the failed Landing made: %v", rel, err)
		}
		if _, err := st.Land(ctx, storage.Landing{Writes: []storage.Write{{Rel: rel}}}); err != nil {
			t.Fatal(err)
		}
	}
}

func landMayFail(t *testing.T, ctx context.Context, st landPages, h *hooked) {
	d, err := st.Land(ctx, storage.Landing{User: "alice", Writes: []storage.Write{
		{Rel: "main/notes/new.md", Text: Text("x")}, {Rel: "main/notes/missing.md", MayFail: true}, {Rel: "main/notes/b.md", Text: Text("# B 2\n")},
	}})
	if err != nil || d.Version == "" || !slices.Equal(d.Written, []string{"main/notes/new.md", "main/notes/b.md"}) ||
		len(d.Failed) != 1 || d.Failed[0].Rel != "main/notes/missing.md" || !errors.Is(d.Failed[0].Err, storage.ErrNotExist) {
		t.Fatalf("%+v, %v", d, err)
	}
	if text, _, err := st.Read(ctx, "main/notes/b"); err != nil || text != "# B 2\n" {
		t.Errorf("the write after the failed one: %q, %v", text, err)
	}
	if slices.Sort(d.Changed); !slices.Equal(d.Changed, []string{"main/notes/b.md", "main/notes/new.md"}) {
		t.Errorf("changed %q", d.Changed)
	}
}

// refusedRels: rels no Land may write, move from or expect; a removal
// may name those of them that are clean (CleanRel: no "..", no .git or
// .zone), whatever the rules say of them (settled point 2 of the B6.2
// design).
var refusedRels = []string{"", "..", "../x.md", "main/notes/../index.md", "/main/index.md", "main/notes//a.md", `main/notes\a.md`, ".zone/config", ".git/HEAD",
	".GIT/x.md", "main/notes/.git/x.md", "main/_x/page.md", "main/notes/~x/f.md", "lost+found/x.md", "main/bad\x01name.md"}

func landBadNames(t *testing.T, ctx context.Context, st landPages, h *hooked) {
	was := landTexts(t, ctx, st)
	for _, rel := range refusedRels {
		for name, l := range map[string]storage.Landing{
			"put":         {Writes: []storage.Write{{Rel: "main/notes/ok.md", Text: Text("x")}, {Rel: rel, Text: Text("x"), MayFail: true}}},
			"move from":   {Writes: []storage.Write{{Rel: "main/notes/ok.md", Text: Text("x")}, {Rel: "main/notes/to.md", From: rel}}},
			"remove":      {Writes: []storage.Write{{Rel: "main/notes/ok.md", Text: Text("x")}, {Rel: rel}}},
			"expect":      {Writes: []storage.Write{{Rel: "main/notes/ok.md", Text: Text("x")}}, Expect: []storage.Expect{{Rel: rel}}},
			"draft's put": {Draft: true, Writes: []storage.Write{{Rel: "main/notes/ok.md", Text: Text("x")}, {Rel: rel, Text: Text("x")}}},
		} {
			if name == "move from" && rel == "" {
				continue // From "" is no move: the write is notes/to.md's removal
			}
			d, err := st.Land(ctx, l)
			if name == "remove" && storage.CleanRel(rel) { // a removal may name what the rules refuse: here nothing is there
				if err == nil || errors.Is(err, storage.ErrBadName) || len(d.Written) != 0 {
					t.Errorf("%s %q: %+v, %v; want a removal of what isn't there, nothing written", name, rel, d, err)
				}
				continue
			}
			if !errors.Is(err, storage.ErrBadName) || len(d.Written) != 0 {
				t.Errorf("%s %q: %+v, %v; want ErrBadName", name, rel, d, err)
			}
		}
	}
	if now := landTexts(t, ctx, st); !maps.Equal(now, was) {
		t.Errorf("written though refused: %q, was %q", now, was)
	}
	if got := h.calls(); len(got) != 0 {
		t.Errorf("the hook was called for a refused Land: %+v", got)
	}
}

// landPathTwice: a Landing whose writes name one path twice, as the
// target or the source of any write or move, is refused whole
// (ErrBadName) before anything is placed: a take-back of the second
// would undo the first's from what was there before either.
func landPathTwice(t *testing.T, ctx context.Context, st landPages, h *hooked) {
	was := landTexts(t, ctx, st)
	for name, writes := range map[string][]storage.Write{
		"two texts":            {{Rel: "main/notes/a.md", Text: Text("1")}, {Rel: "main/notes/a.md", Text: Text("2")}},
		"a move, then a text":  {{Rel: "main/notes/c.md", From: "main/notes/a.md"}, {Rel: "main/notes/c.md", Text: Text("C")}},
		"a move from a text":   {{Rel: "main/notes/a.md", Text: Text("A")}, {Rel: "main/notes/c.md", From: "main/notes/a.md"}},
		"a text on a source":   {{Rel: "main/notes/c.md", From: "main/notes/a.md"}, {Rel: "main/notes/a.md", Text: Text("A")}},
		"two moves from one":   {{Rel: "main/notes/c.md", From: "main/notes/a.md"}, {Rel: "main/notes/d.md", From: "main/notes/a.md"}},
		"a removal, then text": {{Rel: "main/notes/b.md"}, {Rel: "main/notes/b.md", Text: Text("B"), MayFail: true}},
		"a move onto itself":   {{Rel: "main/notes/a.md", From: "main/notes/a.md"}},
	} {
		if d, err := st.Land(ctx, storage.Landing{User: "alice", Writes: writes}); !errors.Is(err, storage.ErrBadName) || len(d.Written) != 0 || d.Version != "" {
			t.Errorf("%s: %+v, %v; want ErrBadName, nothing written", name, d, err)
		}
	}
	if now := landTexts(t, ctx, st); !maps.Equal(now, was) {
		t.Errorf("written though refused: %q, was %q", now, was)
	}
	if got := h.calls(); len(got) != 0 {
		t.Errorf("the hook was called for a refused Land: %+v", got)
	}
}

func landRemovesAndMoves(t *testing.T, ctx context.Context, st landPages, h *hooked) {
	d, err := st.Land(ctx, storage.Landing{User: "alice", Writes: []storage.Write{
		{Rel: "main/notes/b.md"}, {Rel: "main/moved/a.md", From: "main/notes/a.md"}, {Rel: "main/renamed.md", From: "main/index.md", Text: Text("# Renamed\n")},
	}})
	if err != nil || d.Version == "" {
		t.Fatalf("%+v, %v", d, err)
	}
	if slices.Sort(d.Changed); !slices.Equal(d.Changed, []string{"main/index.md", "main/moved/a.md", "main/notes/a.md", "main/notes/b.md", "main/renamed.md"}) {
		t.Errorf("changed %q", d.Changed)
	}
	for _, gone := range []string{"main/notes/a", "main/notes/b", "main/index"} {
		if _, _, err := st.Read(ctx, gone); !errors.Is(err, storage.ErrNotExist) {
			t.Errorf("%s after its removal or move: %v", gone, err)
		}
	}
	for slug, want := range map[string]string{"main/moved/a": "# A\n", "main/renamed": "# Renamed\n"} {
		if text, at, err := st.Read(ctx, slug); err != nil || text != want || at != d.At[slug+".md"] {
			t.Errorf("%s: %q, %v, %v", slug, text, at, err)
		}
	}
	var names []string
	if err := st.Names(ctx, storage.Whole(), func(s string) bool { names = append(names, s); return true }); err != nil {
		t.Fatal(err)
	}
	if slices.Sort(names); !slices.Equal(names, []string{"main/moved/a", "main/renamed"}) {
		t.Errorf("the pages after: %q", names)
	}
}

// landDraft: a draft puts its texts in place, no version, no hook; a
// version after it changes only its own files. A removal or a move a
// draft can't keep without a version: one in it refuses it whole.
func landDraft(t *testing.T, ctx context.Context, st landPages, h *hooked) {
	was := landTexts(t, ctx, st)
	for name, w := range map[string]storage.Write{"removal": {Rel: "main/notes/b.md"}, "move": {Rel: "main/notes/c.md", From: "main/notes/b.md"}} {
		if d, err := st.Land(ctx, storage.Landing{User: "bob", Draft: true, Writes: []storage.Write{{Rel: "main/notes/a.md", Text: Text("draft")}, w}}); err == nil || len(d.Written) != 0 {
			t.Errorf("a draft's %s: %+v, %v; want refused", name, d, err)
		}
	}
	if now := landTexts(t, ctx, st); !maps.Equal(now, was) {
		t.Errorf("a refused draft wrote: %q, was %q", now, was)
	}
	d, err := st.Land(ctx, storage.Landing{User: "bob", Draft: true, Writes: []storage.Write{{Rel: "main/notes/a.md", Text: Text("# A draft\n")}}})
	if err != nil || d.Version != "" || !slices.Equal(d.Written, []string{"main/notes/a.md"}) {
		t.Fatalf("%+v, %v", d, err)
	}
	if text, at, err := st.Read(ctx, "main/notes/a"); err != nil || text != "# A draft\n" || at != d.At["main/notes/a.md"] {
		t.Errorf("the draft: %q, %v, %v", text, at, err)
	}
	if got := h.calls(); len(got) != 0 {
		t.Errorf("the hook was called for a draft: %+v", got)
	}
	v, err := st.Land(ctx, storage.Landing{User: "alice", Writes: []storage.Write{{Rel: "main/notes/c.md", Text: Text("# C\n")}}})
	if err != nil || v.Version == "" || !slices.Equal(v.Changed, []string{"main/notes/c.md"}) {
		t.Errorf("a version after the draft: %+v, %v; want notes/c.md alone changed", v, err)
	}
}

// landAlsoVersioned: Also of a rel with nothing unversioned makes no
// version and no error, alone or beside a write; a draft with Also is
// refused, nothing written.
func landAlsoVersioned(t *testing.T, ctx context.Context, st landPages, h *hooked) {
	d, err := st.Land(ctx, storage.Landing{User: "alice", Message: "nothing", Also: []string{"main/notes/a.md"}})
	if err != nil || d.Version != "" || len(d.Changed) != 0 || len(h.calls()) != 0 {
		t.Errorf("Also alone: %+v, %v, hook %+v; want no version, no error, no hook", d, err, h.calls())
	}
	v, err := st.Land(ctx, storage.Landing{User: "alice", Message: "c", Also: []string{"main/notes/a.md"}, Writes: []storage.Write{{Rel: "main/notes/c.md", Text: Text("# C\n")}}})
	if err != nil || v.Version == "" || !slices.Equal(v.Changed, []string{"main/notes/c.md"}) {
		t.Errorf("Also beside a write: %+v, %v; want notes/c.md alone changed", v, err)
	}
	was := landTexts(t, ctx, st)
	if _, err := st.Land(ctx, storage.Landing{User: "bob", Draft: true, Also: []string{"main/notes/a.md"}, Writes: []storage.Write{{Rel: "main/notes/d.md", Text: Text("x")}}}); err == nil {
		t.Error("a draft with Also: landed; want refused")
	}
	if now := landTexts(t, ctx, st); !maps.Equal(now, was) {
		t.Errorf("a refused draft wrote: %v, was %v", now, was)
	}
}

func landEndedContext(t *testing.T, ctx context.Context, st landPages, h *hooked) {
	was := landTexts(t, ctx, st)
	ended, cancel := context.WithCancel(ctx)
	cancel()
	if d, err := st.Land(ended, storage.Landing{Writes: []storage.Write{{Rel: "main/notes/new.md", Text: Text("x")}}}); err == nil || len(d.Written) != 0 {
		t.Errorf("%+v, %v; want the context's error", d, err)
	}
	if now := landTexts(t, ctx, st); !maps.Equal(now, was) {
		t.Errorf("written: %q, was %q", now, was)
	}
}

// sizeWiki: Size's wiki: a page, a file that is none, a task file, an
// upload: 7 + 5 + 2 + 3 bytes.
var sizeWiki = map[string]string{"main/index.md": "# Home\n", "main/notes/a.txt": "12345", "main/_tasks/open.json": "[]", alice + "/_assets/x.png": "png"}

// contractSize: every kind of file counted, Land's writes counted at once,
// an empty store 0, and a folder the store can't read an error.
func contractSize(t *testing.T, make StoreMaker, unlistable Unlistable, _ Failing) {
	ctx := context.Background()
	size := func(st storage.Pages) (int64, error) { return st.(sizer).Size(ctx) }
	t.Run("counts every file", func(t *testing.T) {
		t.Parallel()
		st := make(t, Rules(), storage.Hooks{}, maps.Clone(sizeWiki))
		if n, err := size(st); err != nil || n != 17 {
			t.Fatalf("%d, %v; want 17", n, err)
		}
		if l, ok := st.(storage.Lander); ok {
			if _, err := l.Land(ctx, storage.Landing{Writes: []storage.Write{{Rel: "main/notes/b.md", Text: Text("abcd")}}}); err != nil {
				t.Fatal(err)
			}
			if n, err := size(st); err != nil || n != 21 {
				t.Errorf("after a page of 4 bytes: %d, %v; want 21", n, err)
			}
			if _, err := l.Land(ctx, storage.Landing{Writes: []storage.Write{{Rel: "main/index.md"}}}); err != nil {
				t.Fatal(err)
			}
			if n, err := size(st); err != nil || n != 14 {
				t.Errorf("after the removal of 7 bytes: %d, %v; want 14", n, err)
			}
		}
	})
	t.Run("empty", func(t *testing.T) {
		t.Parallel()
		if n, err := size(make(t, Rules(), storage.Hooks{}, nil)); err != nil || n != 0 {
			t.Errorf("%d, %v; want 0", n, err)
		}
	})
	t.Run("a folder it can't read", func(t *testing.T) {
		t.Parallel()
		st := make(t, Rules(), storage.Hooks{}, maps.Clone(sizeWiki))
		unlistable(t, st, "main/notes/long")
		if n, err := size(st); err == nil || errors.Is(err, storage.ErrNotExist) {
			t.Errorf("%d, %v; want an error: a size counting less lets a full wiki take more", n, err)
		}
	})
}

// takenWiki: Taken's wiki: a space's folder in another case, a user's
// holding only an upload, a page in main, a name with a letter that
// folds outside ASCII (k, the Kelvin sign's fold).
var takenWiki = map[string]string{place.SpaceStores.SpaceFolder("Dev") + "/p.md": "x", alice + "/_assets/x.png": "x", "main/Notes.md": "x", place.SpaceStores.SpaceFolder("kelvin") + "/q.md": "x"}

// contractTaken: a name in any case, a file or a folder holding anything;
// a name that isn't clean an error, never false.
func contractTaken(t *testing.T, make StoreMaker, _ Unlistable, _ Failing) {
	t.Parallel()
	ctx := context.Background()
	st := make(t, Rules(), storage.Hooks{}, maps.Clone(takenWiki)).(taker)
	sp := place.SpaceStores.SpaceFolder
	for _, rel := range []string{sp("dev"), strings.ToUpper(sp("dev")), sp("dev") + "/P.md", strings.ToUpper(alice), alice + "/_assets", "main/notes.md", sp("Kelvin"), place.SpaceStores.MainFolder()} {
		if taken, err := st.Taken(ctx, rel); err != nil || !taken {
			t.Errorf("%q: %v, %v; want taken", rel, taken, err)
		}
	}
	for _, rel := range []string{sp("de"), sp("dev") + "/p", "main/notes", sp("other"), sp("dev") + "/p.md/x", sp("dev2")} {
		if taken, err := st.Taken(ctx, rel); err != nil || taken {
			t.Errorf("%q: %v, %v; want not taken", rel, taken, err)
		}
	}
	for _, rel := range []string{"", "..", sp("..") + "/x", ".zone", "/" + sp("dev"), ".git/x", sp("dev") + "//p.md"} {
		if taken, err := st.Taken(ctx, rel); err == nil && !taken {
			t.Errorf("%q: not taken, no error: a name the store can't hold read as free", rel)
		}
	}
}
