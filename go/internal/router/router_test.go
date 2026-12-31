package router

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/gitstore"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
)

// routerGit: git run in one store's repository.
type routerGit struct{ repo gitrepo.Repo }

func (g routerGit) RunGit(args ...string) gitrepo.Result {
	return g.RunGitEnv(time.Minute, "", nil, args...)
}
func (g routerGit) RunGitPaths(paths []string, args ...string) gitrepo.Result {
	return g.RunGit(append(append(args, "--"), paths...)...)
}
func (g routerGit) RunGitShares(paths []string, args ...string) gitrepo.Result {
	return g.RunGitPaths(paths, args...)
}
func (g routerGit) RunGitEnv(timeout time.Duration, input string, env []string, args ...string) gitrepo.Result {
	return g.repo.Run(context.Background(), gitrepo.Call{Timeout: timeout, Input: input, Env: env}, args...)
}

// routerRules: the wiki's name rules of the tests: every name.
var routerRules = storage.NameRules{Page: func(string) bool { return true }, File: func(string) bool { return true }}

// routerSpaces: the layout after the flip, place's.
func routerSpaces(rel string) (Key, string, bool) {
	key, inner, ok := place.StoreOf(rel)
	return Key(key), inner, ok
}

// routerWhole: every rel in the one store "", as on SQLite, place's.
func routerWhole(rel string) (Key, string, bool) {
	key, inner, ok := place.KeptWholeOf(rel)
	return Key(key), inner, ok
}

// routerLayoutOf: how the stores of keys split the rels: routerWhole for
// the one store "", else routerSpaces.
func routerLayoutOf(keys []Key) func(string) (Key, string, bool) {
	if slices.Equal(keys, []Key{""}) {
		return routerWhole
	}
	return routerSpaces
}

// routerKeys: the stores of the tests on several roots: main and dev,
// alice's private journal, and blank, which holds nothing.
var routerKeys = []Key{"main", "dev", "~/alice/journal", "blank"}

// routerRootFiles: the files the stores hold, by the wiki's rels.
var routerRootFiles = map[string]string{
	"main/recipes/soup.md":  "# Soup\n",
	"dev/idea.md":           "# Idea\n",
	"dev/notes/a.md":        "# A\n",
	"~/alice/journal/x.md":  "# X\n",
	"spaces/dev/stray.md":   "# no one's\n",
	"recipes/top.md":        "# no one's\n",
	"~/alice/loose-file.md": "# no one's\n",
}

// routerRoots: a router over a git repository per key of routerKeys,
// sibling folders of the wiki's folder (returned) holding routerRootFiles,
// committed; open fails for each key in broken while it is there.
func routerRoots(t *testing.T, broken map[Key]error) (*Router, string) {
	t.Helper()
	data := t.TempDir()
	for rel, text := range routerRootFiles {
		p := filepath.Join(data, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, key := range routerKeys {
		dir := filepath.Join(data, filepath.FromSlash(string(key)))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		routerGitIn(t, dir, "init", "-q")
		routerGitIn(t, dir, "config", "user.name", "Zonewiki")
		routerGitIn(t, dir, "config", "user.email", "z@localhost")
		routerGitIn(t, dir, "add", "-A")
		routerGitIn(t, dir, "commit", "-q", "--allow-empty", "-m", "first")
	}
	open := func(key Key, prefix string, rules storage.NameRules) (storage.Store, error) {
		if err := broken[key]; err != nil {
			return nil, err
		}
		dir := filepath.Join(data, filepath.FromSlash(prefix))
		return gitstore.Open(dir, rules, gitstore.Options{Git: routerGit{gitrepo.Repo{Dir: dir}}})
	}
	return New(routerSpaces, Fixed(routerKeys...), open, routerRules), data
}

// routerGitIn: git run in dir, its output; the test fails where git does.
func routerGitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	r := routerGit{gitrepo.Repo{Dir: dir}}.RunGit(args...)
	if r.Code != 0 {
		t.Fatalf("git %s in %s: %s", args[0], dir, r.Stderr)
	}
	return r.Stdout
}

// routerNames: the page names r lists in in, sorted, and its error.
func routerNames(r *Router, in storage.Scope) ([]string, error) {
	var got []string
	err := r.Names(context.Background(), in, func(slug string) bool { got = append(got, slug); return true })
	slices.Sort(got)
	return got, err
}

// A read and a write reach the store of their rel, through its own
// repository; a rel in no store is no page to read and a bad name to
// write.
func TestRouterReadsAndWritesEachStore(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, data := routerRoots(t, nil)
	for slug, want := range map[string]string{"dev/idea": "# Idea\n", "main/recipes/soup": "# Soup\n", "~/alice/journal/x": "# X\n"} {
		if text, _, err := r.Read(ctx, slug); err != nil || text != want {
			t.Errorf("Read(%q): %q, %v", slug, text, err)
		}
	}
	for _, slug := range []string{"recipes/top", "spaces/dev/stray", "~/alice/loose-file", "dev/nope", "other/idea"} {
		if _, _, err := r.Read(ctx, slug); !errors.Is(err, storage.ErrNotExist) {
			t.Errorf("Read(%q): %v; want not there", slug, err)
		}
		if _, err := r.Stat(ctx, slug); !errors.Is(err, storage.ErrNotExist) {
			t.Errorf("Stat(%q): %v; want not there", slug, err)
		}
	}
	if p, err := r.PagePath(ctx, "dev/idea"); err != nil || p != filepath.Join(data, "dev", "idea.md") {
		t.Errorf("PagePath: %q, %v", p, err)
	}
	if fi, err := r.Files().Stat(ctx, "main/recipes/soup.md"); err != nil || fi.Rel != "main/recipes/soup.md" {
		t.Errorf("Files().Stat: %+v, %v", fi, err)
	}

	text := "# New\n"
	l := storage.Landing{User: "bob", Message: "a new page in dev", Writes: []storage.Write{{Rel: "dev/new.md", Text: &text}}}
	key, err := r.For(l)
	if err != nil || key != "dev" {
		t.Fatalf("For: %q, %v", key, err)
	}
	e, err := r.Store(key)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.Store.Land(ctx, l); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(filepath.Join(data, "dev", "new.md")); err != nil || string(got) != text {
		t.Errorf("dev/new.md on disk: %q, %v", got, err)
	}
	if log := routerGitIn(t, filepath.Join(data, "dev"), "log", "--format=%s", "--name-only"); !strings.Contains(log, "a new page in dev\n\nnew.md") {
		t.Errorf("dev's history: %q", log)
	}
	if log := routerGitIn(t, filepath.Join(data, "main"), "log", "--format=%s"); log != "first\n" {
		t.Errorf("main's history: %q", log)
	}
	if text, _, err := r.Read(ctx, "dev/new"); err != nil || text != "# New\n" {
		t.Errorf("Read after the landing: %q, %v", text, err)
	}
	if _, err := r.For(storage.Landing{Writes: []storage.Write{{Rel: "recipes/top.md", Text: &text}}}); !errors.Is(err, storage.ErrBadName) {
		t.Errorf("For a rel in no store: %v", err)
	}
}

// A listing asks every store its scope reaches, the names the wiki's;
// Folders and Taken above the stores' folders answer from the keys,
// a folder only where its store holds something.
func TestRouterListsAboveTheStores(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, _ := routerRoots(t, nil)
	if got, err := routerNames(r, storage.Whole()); err != nil || !slices.Equal(got, []string{"dev/idea", "dev/notes/a", "main/recipes/soup", "~/alice/journal/x"}) {
		t.Errorf("Names(Whole): %q, %v", got, err)
	}
	if got, err := routerNames(r, storage.Under("dev")); err != nil || !slices.Equal(got, []string{"dev/idea", "dev/notes/a"}) {
		t.Errorf("Names(Under dev): %q, %v", got, err)
	}
	seen := 0
	if err := r.Names(ctx, storage.Whole(), func(string) bool { seen++; return false }); err != nil || seen != 1 {
		t.Errorf("Names stopped by see: %d seen, %v", seen, err)
	}
	var entries []string
	if err := r.Files().Entries(ctx, storage.Whole(), func(e storage.Entry) bool { entries = append(entries, e.Rel); return true }); err != nil ||
		!slices.Contains(entries, "dev/notes/a.md") || !slices.Contains(entries, "~/alice/journal/x.md") || slices.Contains(entries, "recipes/top.md") {
		t.Errorf("Entries(Whole): %q, %v", entries, err)
	}
	for under, want := range map[string][]string{
		"": {"dev", "main", "~"}, "~": {"~/alice"}, "~/alice": {"~/alice/journal"}, "dev": {"dev/notes"},
		"dev/notes": nil, "recipes": nil, "spaces": nil, "~/bob": nil,
	} {
		got, err := r.Folders(ctx, under)
		slices.Sort(got)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("Folders(%q): %q, %v; want %q", under, got, err, want)
		}
	}
	for rel, want := range map[string]bool{
		"DEV": true, "Dev/Idea.md": true, "dev/notes": true, "~": true, "~/ALICE": true, "~/alice/journal": true, "blank": true,
		"dev/nope.md": false, "other": false, "recipes/top.md": false, "~/bob": false,
	} {
		if got, err := r.Taken(ctx, rel); err != nil || got != want {
			t.Errorf("Taken(%q): %v, %v; want %v", rel, got, err, want)
		}
	}
	if _, err := r.Taken(ctx, "../x"); err == nil {
		t.Error("Taken of an unclean rel: no error")
	}
	if files, err := r.Files().List(ctx, ""); err != nil || len(files) != 0 {
		t.Errorf("Files().List at the top: %v, %v", files, err)
	}
	if size, err := r.Size(ctx); err != nil || size < int64(len("# Idea\n# A\n# Soup\n# X\n")) {
		t.Errorf("Size: %d, %v", size, err)
	}
	if key, h, err := r.HistoryAt("dev/idea.md"); err != nil || key != "dev" || h == nil {
		t.Errorf("HistoryAt: %q, %v, %v", key, h, err)
	}
	if _, _, err := r.HistoryAt("recipes/top.md"); !errors.Is(err, storage.ErrNotExist) {
		t.Errorf("HistoryAt a rel in no store: %v", err)
	}
}

// routerLeaks: what of the private key ~/alice/journal, or of its cause,
// err's text holds ("" none).
func routerLeaks(err error, cause string) string {
	for _, part := range []string{"alice", "journal", "~", cause} {
		if strings.Contains(err.Error(), part) {
			return part
		}
	}
	return ""
}

// A store that can't be opened fails its own key's calls and every
// listing that reaches it, never a part of the list, and no other key's;
// a listing's error names no store and no word of its cause, which it
// wraps; the store is tried again on the next call.
func TestRouterFailsOnlyTheUnopenedStore(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	cause := errors.New("the disk under it is gone")
	broken := map[Key]error{"~/alice/journal": cause}
	r, _ := routerRoots(t, broken)
	if _, _, err := r.Read(ctx, "~/alice/journal/x"); err == nil || errors.Is(err, storage.ErrNotExist) {
		t.Errorf("Read in the unopened store: %v; want why", err)
	}
	if text, _, err := r.Read(ctx, "dev/idea"); err != nil || text != "# Idea\n" {
		t.Errorf("Read in another store: %q, %v", text, err)
	}
	if got, err := routerNames(r, storage.Under("dev")); err != nil || len(got) != 2 {
		t.Errorf("Names of a scope not reaching it: %q, %v", got, err)
	}
	entries := func() error { return r.Files().Entries(ctx, storage.Whole(), func(storage.Entry) bool { return true }) }
	fails := map[string]func() error{
		"Names": func() error { _, err := routerNames(r, storage.Whole()); return err },
		"List":  func() error { return r.List(ctx, storage.Under("~"), func(storage.PageInfo) bool { return true }) },
		"Texts": func() error {
			return r.Texts(ctx, storage.Whole(), func(storage.PageInfo, string) bool { return true })
		},
		"Entries":     entries,
		"Folders top": func() error { _, err := r.Folders(ctx, ""); return err },
		"Folders ~":   func() error { _, err := r.Folders(ctx, "~/alice"); return err },
		"Size":        func() error { _, err := r.Size(ctx); return err },
		"Taken":       func() error { _, err := r.Taken(ctx, "~/Alice/Journal/x.md"); return err },
		"HistoryOf":   func() error { _, err := r.HistoryOf("~/alice/journal"); return err },
		"HistoryAt":   func() error { _, _, err := r.HistoryAt("~/alice/journal/x.md"); return err },
	}
	for name, call := range fails {
		err := call()
		if !errors.Is(err, ErrStore) || !strings.Contains(err.Error(), ErrStore.Error()) {
			t.Errorf("%s: %v; want ErrStore", name, err)
			continue
		}
		if leak := routerLeaks(err, "disk"); leak != "" {
			t.Errorf("%s: %q names %q", name, err, leak)
		}
		if storage.OnlySkipped(err) {
			t.Errorf("%s: %v told as a skip", name, err)
		}
	}
	if got, err := r.Taken(ctx, "dev/idea.md"); err != nil || !got {
		t.Errorf("Taken in another store: %v, %v", got, err)
	}
	delete(broken, "~/alice/journal")
	if got, err := routerNames(r, storage.Whole()); err != nil || !slices.Contains(got, "~/alice/journal/x") {
		t.Errorf("Names once it opens: %q, %v", got, err)
	}
}

// routerListing: a store whose page listings hand out one page, p, then
// end with its key's error in errs (read at each listing).
type routerListing struct {
	storage.Store
	errs map[Key]error
	key  Key
}

func (s routerListing) Names(_ context.Context, _ storage.Scope, see func(string) bool) error {
	see("p")
	return s.errs[s.key]
}

// A listing over stores each of which skipped entries ends in their
// skips, each in the wiki's names and naming no store; a store failing
// its listing fails the whole, as ErrStore wrapping its error.
func TestRouterJoinsTheStoresSkips(t *testing.T) {
	t.Parallel()
	fire := errors.New("alice's journal is on fire")
	errs := map[Key]error{
		"dev":             &storage.Skipped{Entries: []string{`"s": no file`}, Pages: []string{"s"}},
		"~/alice/journal": &storage.Skipped{Entries: []string{`"t": no file`}, Pages: []string{"t"}},
	}
	open := func(key Key, _ string, _ storage.NameRules) (storage.Store, error) {
		return routerListing{errs: errs, key: key}, nil
	}
	r := New(routerSpaces, Fixed("dev", "~/alice/journal"), open, routerRules)
	got, err := routerNames(r, storage.Whole())
	sk, ok := storage.SkippedOf(err)
	if !ok || !slices.Equal(got, []string{"dev/p", "~/alice/journal/p"}) || !slices.Equal(sk.Pages, []string{"dev/s", "~/alice/journal/t"}) {
		t.Fatalf("Names: %q, %v", got, err)
	}
	if strings.Contains(err.Error(), "journal:") || strings.Contains(err.Error(), "dev:") {
		t.Errorf("the skips name their stores: %q", err)
	}
	errs["~/alice/journal"] = fire
	if _, err := routerNames(r, storage.Whole()); !errors.Is(err, ErrStore) || !errors.Is(err, fire) || routerLeaks(err, "fire") != "" {
		t.Errorf("a store's failed listing: %v", err)
	}
}

// For names the one store of a landing; a move, an Expect or an Also in
// another store refuses it whole (storage.ErrAcrossStores), naming both,
// and nothing is written in either.
func TestRouterForRefusesALandingAcrossStores(t *testing.T) {
	t.Parallel()
	r, data := routerRoots(t, nil)
	text := "# T\n"
	for name, l := range map[string]storage.Landing{
		"move":   {Writes: []storage.Write{{Rel: "dev/idea.md", From: "main/recipes/soup.md"}}},
		"expect": {Writes: []storage.Write{{Rel: "dev/t.md", Text: &text}}, Expect: []storage.Expect{{Rel: "main/recipes/soup.md"}}},
		"also":   {Writes: []storage.Write{{Rel: "dev/t.md", Text: &text}}, Also: []string{"~/alice/journal/x.md"}},
	} {
		key, err := r.For(l)
		if !errors.Is(err, storage.ErrAcrossStores) || key != "" {
			t.Errorf("%s: %q, %v; want ErrAcrossStores", name, key, err)
		}
	}
	for _, key := range routerKeys {
		dir := filepath.Join(data, filepath.FromSlash(string(key)))
		if st := routerGitIn(t, dir, "status", "--porcelain"); st != "" {
			t.Errorf("%s: written: %q", key, st)
		}
	}
	if _, err := r.For(storage.Landing{}); !errors.Is(err, storage.ErrBadName) {
		t.Errorf("For a landing of no rel: %v", err)
	}
	same := storage.Landing{Writes: []storage.Write{{Rel: "dev/b.md", From: "dev/idea.md"}}, Expect: []storage.Expect{{Rel: "dev/notes/a.md"}}, Also: []string{"dev/c.md"}}
	if key, err := r.For(same); err != nil || key != "dev" {
		t.Errorf("For in one store: %q, %v", key, err)
	}
}

// The router is no history: a history is one store's (HistoryOf).
func TestRouterHasNoMethodOfHistory(t *testing.T) {
	t.Parallel()
	history := reflect.TypeFor[storage.History]()
	router := reflect.TypeFor[*Router]()
	for i := range history.NumMethod() {
		if name := history.Method(i).Name; func() bool { _, ok := router.MethodByName(name); return ok }() {
			t.Errorf("*Router has History's %s", name)
		}
	}
}

// On a wiki kept whole the one store "" is handed out as it was opened: its
// reads, its history and its files the store's own.
func TestRouterOneStoreHandsTheStoreOut(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()
	routerWholeIdea(t, dir)
	raw, err := gitstore.Open(dir, routerRules, gitstore.Options{NoHistory: true})
	if err != nil {
		t.Fatal(err)
	}
	var opened []string
	open := func(key Key, prefix string, _ storage.NameRules) (storage.Store, error) {
		opened = append(opened, string(key)+"|"+prefix)
		return raw, nil
	}
	r := New(routerWhole, Fixed(""), open, routerRules)
	e, err := r.Store("")
	if err != nil || e.Store != storage.Store(raw) || e.Raw != storage.Store(raw) {
		t.Fatalf("Store(\"\"): %+v, %v; want the store as opened", e, err)
	}
	if h, err := r.HistoryOf(""); err != nil || h != storage.History(raw) {
		t.Errorf("HistoryOf(\"\"): %T, %v", h, err)
	}
	if text, _, err := r.Read(ctx, "dev/idea"); err != nil || text != "# Idea\n" {
		t.Errorf("Read: %q, %v", text, err)
	}
	if p, err := r.PagePath(ctx, "dev/idea"); err != nil || p != filepath.Join(dir, "dev", "idea.md") {
		t.Errorf("PagePath: %q, %v", p, err)
	}
	if got, err := routerNames(r, storage.Whole()); err != nil || !slices.Equal(got, []string{"dev/idea"}) {
		t.Errorf("Names: %q, %v", got, err)
	}
	if got, err := r.Folders(ctx, ""); err != nil || !slices.Equal(got, []string{"dev"}) {
		t.Errorf("Folders: %q, %v", got, err)
	}
	if !slices.Equal(opened, []string{"|"}) {
		t.Errorf("opened %q; want the store \"\" once", opened)
	}
}

// routerWholeIdea: the page dev/idea in dir, a wiki kept whole.
func routerWholeIdea(t *testing.T, dir string) {
	t.Helper()
	if err := os.Mkdir(filepath.Join(dir, "dev"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "dev", "idea.md"), []byte("# Idea\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// On a wiki kept whole a listing's error is the store's as it is, a failure
// or a join of skips alike, and a store that can't be opened says so as
// before the router: the one store of a wiki kept whole names no space.
func TestRouterOneStoreKeepsItsErrors(t *testing.T) {
	t.Parallel()
	fire := errors.New("the disk is on fire")
	skips := errors.Join(&storage.Skipped{Entries: []string{"a: why"}}, &storage.Skipped{Entries: []string{"b: why"}})
	errs := map[Key]error{}
	var refused error
	open := func(key Key, _ string, _ storage.NameRules) (storage.Store, error) {
		return routerListing{errs: errs, key: key}, refused
	}
	r := New(routerWhole, Fixed(""), open, routerRules)
	for _, want := range []error{fire, skips} {
		errs[""] = want
		if _, err := routerNames(r, storage.Whole()); err != want {
			t.Errorf("Names: %v; want the store's %v as it is", err, want)
		}
	}
	refused = errors.New("no folder")
	r = New(routerWhole, Fixed(""), open, routerRules)
	if _, err := routerNames(r, storage.Whole()); err == nil || err.Error() != "the pages' store couldn't be opened: no folder" {
		t.Errorf("Names in an unopened store: %v", err)
	}
}

// On a wiki kept whole Taken is the store's own: a page it holds is taken, a
// case variant of it too, a free name not.
func TestRouterOneStoreTakenIsTheStores(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	dir := t.TempDir()
	routerWholeIdea(t, dir)
	open := func(Key, string, storage.NameRules) (storage.Store, error) {
		return gitstore.Open(dir, routerRules, gitstore.Options{NoHistory: true})
	}
	r := New(routerWhole, Fixed(""), open, routerRules)
	for rel, want := range map[string]bool{"dev/idea.md": true, "dev/Idea.MD": true, "dev/free.md": false} {
		if got, err := r.Taken(ctx, rel); err != nil || got != want {
			t.Errorf("Taken(%q): %v, %v; want %v", rel, got, err, want)
		}
	}
}

// A store's error that says "not there", or a store dropped from the
// keys while a listing runs, never makes the listing's error read as
// storage.ErrNotExist (a folder not there, nothing in it): it fails
// closed. An open's other causes stay reachable, its text naming none.
func TestRouterListingNeverReadsAsNotThere(t *testing.T) {
	t.Parallel()
	keys := []Key{"main", "dev"}
	errs := map[Key]error{"dev": storage.ErrNotExist}
	var refused error
	open := func(key Key, _ string, _ storage.NameRules) (storage.Store, error) {
		if key == "dev" && refused != nil {
			return nil, refused
		}
		return routerListing{errs: errs, key: key}, nil
	}
	r := New(routerSpaces, Fixed(keys...), open, routerRules)
	if _, err := routerNames(r, storage.Whole()); !errors.Is(err, ErrStore) || errors.Is(err, storage.ErrNotExist) {
		t.Errorf("a store's ErrNotExist: %v reads as not there %v", err, errors.Is(err, storage.ErrNotExist))
	}

	r = New(routerSpaces, storesOf(func() ([]Listed, error) { return Fixed(keys...).All() }), open, routerRules)
	errs["dev"] = nil
	err := r.Names(context.Background(), storage.Whole(), func(string) bool { keys = []Key{"main"}; return true })
	keys = []Key{"main", "dev"}
	if !errors.Is(err, ErrStore) || !errors.Is(err, ErrGone) || errors.Is(err, storage.ErrNotExist) {
		t.Errorf("a store dropped mid-listing: %v skipped or reads as not there", err)
	}

	r = New(routerSpaces, Fixed(keys...), open, routerRules)
	for _, cause := range []error{os.ErrPermission, storage.ErrNotExist} {
		refused = cause
		_, err := routerNames(r, storage.Whole())
		_, _, readErr := r.Read(context.Background(), "dev/p")
		if errors.Is(err, os.ErrPermission) != (cause == os.ErrPermission) || errors.Is(err, storage.ErrNotExist) ||
			errors.Is(readErr, os.ErrPermission) != (cause == os.ErrPermission) || errors.Is(readErr, storage.ErrNotExist) {
			t.Errorf("an open failing with %v: listing %v, read %v", cause, err, readErr)
		}
		if routerLeaks(err, "permission") != "" || strings.Contains(err.Error(), "dev") {
			t.Errorf("the listing's error names the store or its cause: %q", err)
		}
	}

	top := New(routerSpaces, Fixed(""), func(Key, string, storage.NameRules) (storage.Store, error) {
		return nil, storage.ErrNotExist
	}, routerRules)
	if _, err := top.Store(""); err == nil || errors.Is(err, storage.ErrNotExist) {
		t.Errorf("the pages' store failing to open: %v reads as not there", err)
	}
}

// The routed files and folders reach their store, or say why; PagePath
// is ErrNotExist for no one's slug and ErrNoFile where the store keeps
// no file; Store refuses a key that is none; Close closes each store
// opened and forgets it.
func TestRouterRoutesFilesAndCloses(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, _ := routerRoots(t, nil)
	f, err := r.Files().Open(ctx, "dev/notes/a.md")
	if err != nil {
		t.Fatal(err)
	}
	if got, err := io.ReadAll(f); err != nil || string(got) != "# A\n" || f.Info().Rel != "dev/notes/a.md" {
		t.Errorf("Files().Open: %q, %v, %q", got, err, f.Info().Rel)
	}
	f.Close()
	if _, err := r.Files().Open(ctx, "recipes/top.md"); !errors.Is(err, storage.ErrNotExist) {
		t.Errorf("Files().Open of no one's: %v", err)
	}
	if _, err := r.Files().Stat(ctx, "recipes/top.md"); !errors.Is(err, storage.ErrNotExist) {
		t.Errorf("Files().Stat of no one's: %v", err)
	}
	if got, err := r.Files().List(ctx, "dev/notes"); err != nil || len(got) != 1 || got[0].Rel != "dev/notes/a.md" {
		t.Errorf("Files().List(dev/notes): %+v, %v", got, err)
	}
	if _, err := r.PagePath(ctx, "recipes/top"); !errors.Is(err, storage.ErrNotExist) {
		t.Errorf("PagePath of no one's: %v", err)
	}
	if _, err := r.Store("other"); err == nil {
		t.Error("Store of no key: no error")
	}

	broken := map[Key]error{"dev": errors.New("gone")}
	b, _ := routerRoots(t, broken)
	if _, err := b.Folders(ctx, "dev/notes"); err == nil {
		t.Error("Folders in an unopened store: no error")
	}
	if _, err := b.Files().List(ctx, "dev"); err == nil {
		t.Error("Files().List in an unopened store: no error")
	}
	if _, err := b.Files().Open(ctx, "dev/idea.md"); err == nil || errors.Is(err, storage.ErrNotExist) {
		t.Errorf("Files().Open in an unopened store: %v", err)
	}

	closed, opened := 0, 0
	open := func(key Key, _ string, _ storage.NameRules) (storage.Store, error) {
		opened++
		return routerClosing{routerListing{key: key}, &closed}, nil
	}
	c := New(routerSpaces, Fixed("main", "dev"), open, routerRules)
	if _, err := c.PagePath(ctx, "dev/p"); !errors.Is(err, storage.ErrNoFile) {
		t.Errorf("PagePath in a store of no files: %v", err)
	}
	if err := c.Close(); err != nil || closed != 1 {
		t.Errorf("Close: %v, %d closed; want the one opened", err, closed)
	}
	if _, err := c.Store("dev"); !errors.Is(err, ErrClosed) {
		t.Errorf("Store after Close: %v, want ErrClosed", err)
	}
	if _, _, err := c.Read(ctx, "main/p"); !errors.Is(err, ErrClosed) {
		t.Errorf("Read after Close: %v, want ErrClosed", err)
	}
	if err := c.Names(ctx, storage.Whole(), func(string) bool { return true }); !errors.Is(err, ErrClosed) {
		t.Errorf("Names after Close: %v, want ErrClosed", err)
	}
	if _, err := c.Size(ctx); !errors.Is(err, ErrClosed) {
		t.Errorf("Size after Close: %v, want ErrClosed", err)
	}
	if opened != 1 || c.Close() != nil || closed != 1 {
		t.Errorf("after Close: %d opened, %d closed; want the one, none again", opened, closed)
	}
}

// RelsOf: the store ""'s Rels change nothing (its store and hooks handed
// out as they are, every rel its own); a store's below its folder take
// the folder off a wiki rel (none of another's), put it back on what its
// store landed and on the marked file it refused one for, and hand its hooks the wiki's rels.
func TestRouterRelsOfAStore(t *testing.T) {
	t.Parallel()
	st := &routerListing{key: "x"}
	top := RelsOf("")
	if got := top.Store(st); got != storage.Store(st) {
		t.Errorf("RelsOf(\"\").Store: %T, want the store itself", got)
	}
	if inner, ok := top.Inner("main/a.md"); !ok || inner != "main/a.md" {
		t.Errorf("RelsOf(\"\").Inner: %q, %v", inner, ok)
	}
	d := storage.Landed{Changed: []string{"a.md"}}
	if got := top.Out(d); !reflect.DeepEqual(got, d) {
		t.Errorf("RelsOf(\"\").Out: %+v", got)
	}
	var heard []string
	h := storage.Hooks{Landed: func(l storage.Landing, d storage.Landed) { heard = append(append(heard, d.Changed...), l.Also...) }}
	top.Hooks(h).Landed(storage.Landing{Also: []string{"b.md"}}, d)

	dev := RelsOf("dev")
	for rel, want := range map[string]string{"dev/a.md": "a.md", "dev/notes/b.md": "notes/b.md", "main/a.md": "", "dev": "", "devx/a.md": ""} {
		if inner, ok := dev.Inner(rel); ok != (want != "") || inner != want && ok {
			t.Errorf("RelsOf(dev).Inner(%q) = %q, %v; want %q", rel, inner, ok, want)
		}
	}
	out := dev.Out(storage.Landed{Changed: []string{"a.md"}, Written: []string{"n/b.md"}, At: map[string]storage.Stamp{"a.md": {}}})
	if !slices.Equal(out.Changed, []string{"dev/a.md"}) || !slices.Equal(out.Written, []string{"dev/n/b.md"}) || len(out.At) != 1 || out.At["dev/a.md"] != (storage.Stamp{}) {
		t.Errorf("RelsOf(dev).Out: %+v", out)
	}
	marked := (*storage.MarkedError)(nil)
	if _, err := dev.Store(routerMarking{}).Land(context.Background(), storage.Landing{}); !errors.As(err, &marked) || marked.Rel != "dev/a.md" || !marked.Untracked {
		t.Errorf("a landing refused for a marked file: %v, want dev/a.md named", err)
	}
	dev.Hooks(h).Landed(storage.Landing{Also: []string{"b.md"}}, storage.Landed{Changed: []string{"a.md"}})
	if want := []string{"a.md", "b.md", "dev/a.md", "dev/b.md"}; !slices.Equal(heard, want) {
		t.Errorf("the hooks heard %q, want %q", heard, want)
	}
	if got := dev.Store(st); got == storage.Store(st) {
		t.Error("RelsOf(dev).Store: the store itself, not seen with the wiki's names")
	}
}

// routerMarking: a store whose landings are refused as its a.md is marked.
type routerMarking struct{ storage.Store }

func (routerMarking) Land(context.Context, storage.Landing) (storage.Landed, error) {
	return storage.Landed{}, fmt.Errorf("a write: %w", &storage.MarkedError{Rel: "a.md", Untracked: true})
}

// routerClosing: a store that counts its Close.
type routerClosing struct {
	routerListing
	closed *int
}

func (c routerClosing) Close() error { *c.closed++; return nil }
