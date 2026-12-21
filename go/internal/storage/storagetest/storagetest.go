// The storage contract: what every store's own tests run against it
// (RunPages), so that two stores answer alike: the name rules on every
// method, the zero Scope reading nothing, "" never everything, "not there"
// kept apart from "failed", a listing that meets a folder it can't list
// failing (each store says how to make one: Unlistable). A store's other
// failures are its own tests'.

package storagetest

import (
	"context"
	"errors"
	"maps"
	"path"
	"reflect"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
)

// Rules: the name rules access applies to a slug today (SafePath's, but
// for the disk's: no leading "/" or '"', no control character or
// backslash, a "~" only first in a user's folder (~/alice/home), each part one
// the file systems read as written, no "_" or "." folder on the way), for
// the stores' tests: the wiki hands its own to a store it opens.
func Rules() storage.NameRules {
	page := func(slug string) bool {
		if strings.HasPrefix(slug, "/") || strings.HasPrefix(slug, `"`) || strings.ContainsFunc(slug, mdtext.BadNameRune) {
			return false
		}
		clean := path.Clean(slug)
		if !place.SpaceStores.UserMarkPlaced(clean) {
			return false
		}
		for rest := clean; ; { // part by part, allocating nothing: a walk asks it of every page
			part, after, more := strings.Cut(rest, "/")
			if part == ".." || !pagefiles.PagePart(part) || more && (strings.HasPrefix(part, "_") || strings.HasPrefix(part, ".")) {
				return false
			}
			if !more {
				return true
			}
			rest = after
		}
	}
	return storage.NameRules{Page: page, File: rulesFile(page)}
}

// rulesFile: the file rule beside the page rule page: a page's name, or a
// file directly in an uploads' folder (place.UploadIn, each "*" a part
// pagefiles.UploadFolderPart takes, access's own check) under an upload's
// name (pagefiles.UploadNamed): access's file rule.
func rulesFile(page func(string) bool) func(string) bool {
	return func(rel string) bool {
		if page(rel) {
			return true
		}
		name, ok := place.SpaceStores.UploadIn(rel, pagefiles.UploadFolderPart)
		return ok && pagefiles.UploadNamed(name)
	}
}

// Unlistable: in st, a store its Maker made, a folder below rel (made
// where rel isn't there) that the store can't list, in the store's own way
// (a disk's error, a database's): what the contract's failed listing is
// made with.
type Unlistable func(t *testing.T, st storage.Pages, rel string)

// Maker: a store of the kind under test, opened with rules, holding the
// files named (rel to text: pages as "slug.md", and whatever else the
// wiki's folder may hold). Each call a new one.
type Maker func(t *testing.T, rules storage.NameRules, files map[string]string) storage.Pages

// alice: a user's folder; tildeAlice: a "~" that is no user's folder (not
// followed by a "/" and a user), which the rules refuse.
var alice, tildeAlice = place.SpaceStores.UserFolder("alice"), place.UserMark + "alice"

// pagesWiki: the files every contract test's store holds, as a store of
// the wiki's folder under a repository per space holds them: main's pages
// in main/, the other spaces' and the users' at the top beside it, and what
// is no page (an upload, a task file, a page in a folder or under a name
// the rules refuse, .zone's and .git's files, a file that isn't markdown).
var pagesWiki = map[string]string{
	"main/index.md":        "# Home\r\nline\r\n",
	"main/empty.md":        "",
	"main/notes/a.md":      "# A\n",
	"main/notes/deep/b.md": "# B\n",
	"main/notes-x/c.md":    "# C\n",
	place.SpaceStores.SpaceFolder("dev") + "/d.md": "# D\n",
	alice + "/e.md":                    "# E\n",
	alice + "/_assets/up.md":           "upload",
	"main/_tasks/tasks.md":             "tasks",
	"main/_x/page.md":                  "no page",
	".zone/config.md":                  "secret",
	".git/HEAD.md":                     "ref",
	"main/notes/a.txt":                 "no page",
	"main/notes/~x/f.md":               "a ~ out of place",
	"main/bad\x01name.md":              "a refused rune",
	`"quoted.md`:                       "a leading quote",
	`main/"quoted.md`:                  "a leading quote in main",
	tildeAlice + "/g.md":               "a ~ out of place",
	"main/notes/con.md":                "a device's name",
	"lost+found/lost.md":               "the file system's own folder",
	"main/top-only/_assets/upload.pdf": "an upload in a folder with no page",
	place.SpaceStores.UserFolder("bob") + "/_assets/scan.jpeg": "bob's upload",
}

// pagesThere: the pages of pagesWiki.
var pagesThere = []string{place.SpaceStores.SpaceFolder("dev") + "/d", "main/empty", "main/index", "main/notes-x/c", "main/notes/a", "main/notes/deep/b", alice + "/e"}

// refusedNames: slugs no method may reach a file by: they leave the wiki,
// name the store's own files, or the rules refuse them (each is a file of
// pagesWiki, or would name one but for its spelling).
var refusedNames = []string{"", "..", "../main/index", "main/notes/../index", "/main/index", "main/notes//a", "./main/index", `main/notes\a`,
	"main/_x/page", ".zone/config", ".git/HEAD", "main/notes/~x/f", tildeAlice + "/g", "main/bad\x01name", `"quoted`, `main/"quoted`, "main/notes/con",
	alice + "/_assets/up", "main/_tasks/tasks", "lost+found/lost"}

// RunPages: the pages' contract, each method a subtest of its name;
// a method of storage.Pages without one fails it.
func RunPages(t *testing.T, make Maker, unlistable Unlistable) {
	t.Helper()
	ran := map[string]bool{}
	run := func(name string, f func(t *testing.T)) {
		ran[name] = true
		t.Run(name, f)
	}
	ctx := context.Background()
	open := func(t *testing.T) storage.Pages { return make(t, Rules(), maps.Clone(pagesWiki)) }
	run("Read", func(t *testing.T) { t.Parallel(); contractRead(t, ctx, open(t)) })
	run("Stat", func(t *testing.T) { t.Parallel(); contractStat(t, ctx, open(t)) })
	run("Names", func(t *testing.T) {
		t.Parallel()
		st := open(t)
		contractListing(t, ctx, st, func(in storage.Scope, see func(string) bool) error { return st.Names(ctx, in, see) })
	})
	run("List", func(t *testing.T) {
		t.Parallel()
		st := open(t)
		contractListing(t, ctx, st, func(in storage.Scope, see func(string) bool) error {
			return st.List(ctx, in, func(pi storage.PageInfo) bool {
				if want, err := st.Stat(ctx, pi.Slug); err != nil || want.At != pi.At || pi.At.IsZero() || want.Size != pi.Size {
					t.Errorf("List's %s: %+v, Stat's %+v, %v", pi.Slug, pi, want, err)
				}
				return see(pi.Slug)
			})
		})
	})
	run("Texts", func(t *testing.T) {
		t.Parallel()
		st := open(t)
		contractListing(t, ctx, st, func(in storage.Scope, see func(string) bool) error {
			return st.Texts(ctx, in, func(pi storage.PageInfo, text string) bool {
				if want, at, err := st.Read(ctx, pi.Slug); err != nil || want != text || at != pi.At {
					t.Errorf("Texts' %s: %q at %v, Read's %q at %v, %v", pi.Slug, text, pi.At, want, at, err)
				}
				return see(pi.Slug)
			})
		})
	})
	run("Folders", func(t *testing.T) { t.Parallel(); contractFolders(t, ctx, open(t)); contractFoldersHeld(t, ctx, make) })
	t.Run("a page past a file", func(t *testing.T) { t.Parallel(); pagesPastAFile(t, ctx, make) })
	t.Run("a failed listing", func(t *testing.T) {
		t.Parallel()
		st := open(t)
		// The refused ones in dev sort before its page d.md and
		// after it: Folders("dev") looks into dev and must not
		// go into them.
		for _, rel := range []string{"main/notes/long", "main/only/long", "lost+found", "_x", ".git", place.SpaceStores.SpaceFolder("dev") + "/.git", place.SpaceStores.SpaceFolder("dev") + "/_x", place.SpaceStores.SpaceFolder("dev") + "/~x"} {
			unlistable(t, st, rel)
		}
		contractFailedListing(t, ctx, st)
	})
	t.Run("past refused folders only", func(t *testing.T) {
		t.Parallel()
		st := open(t)
		for _, rel := range []string{"lost+found", "_x", ".git"} {
			unlistable(t, st, rel)
		}
		contractPastRefused(t, ctx, st)
	})
	t.Run("lost+found below the top", func(t *testing.T) { t.Parallel(); contractLostFoundBelow(t, ctx, make, unlistable) })
	t.Run("a store below the top", func(t *testing.T) { t.Parallel(); contractStoreBelowTop(t, ctx, make) })
	pages := reflect.TypeFor[storage.Pages]()
	for i := range pages.NumMethod() {
		if name := pages.Method(i).Name; !ran[name] {
			t.Errorf("storage.Pages.%s has no contract test: every method of the interface is held for every store", name)
		}
	}
}

// contractRead: a page's text with "\n" line ends and a stamp; an empty
// page "" with one; a page that isn't there, and every refused name,
// ErrNotExist.
func contractRead(t *testing.T, ctx context.Context, st storage.Pages) {
	text, at, err := st.Read(ctx, "main/index")
	if err != nil || text != "# Home\nline\n" || at.IsZero() {
		t.Errorf("main/index: %q, %v, %v", text, at, err)
	}
	if text, at, err := st.Read(ctx, "main/empty"); err != nil || text != "" || at.IsZero() {
		t.Errorf("main/empty: %q, %v, %v", text, at, err)
	}
	if _, other, err := st.Read(ctx, "main/notes/a"); err != nil || other == at {
		t.Errorf("main/notes/a: %v, the same stamp as index's: %v", err, other == at)
	}
	for _, slug := range append([]string{"main/missing", "main/notes/missing", "main/missing/deeper"}, refusedNames...) {
		if text, at, err := st.Read(ctx, slug); !errors.Is(err, storage.ErrNotExist) || text != "" || !at.IsZero() {
			t.Errorf("%q: %q, %v, %v: not ErrNotExist", slug, text, at, err)
		}
	}
}

// contractStat: a page's facts, its stamp Read's; ErrNotExist as Read.
func contractStat(t *testing.T, ctx context.Context, st storage.Pages) {
	pi, err := st.Stat(ctx, "main/notes/a")
	_, at, rerr := st.Read(ctx, "main/notes/a")
	if err != nil || rerr != nil || pi.Slug != "main/notes/a" || pi.At != at || pi.At.IsZero() || pi.Size != 4 || pi.Modified.IsZero() {
		t.Errorf("main/notes/a: %+v, %v (Read: %v, %v)", pi, err, at, rerr)
	}
	for _, slug := range append([]string{"main/missing", "main/notes/missing"}, refusedNames...) {
		if pi, err := st.Stat(ctx, slug); !errors.Is(err, storage.ErrNotExist) || pi != (storage.PageInfo{}) {
			t.Errorf("%q: %+v, %v: not ErrNotExist", slug, pi, err)
		}
		if there, err := storage.Exists(ctx, st, slug); there || err != nil {
			t.Errorf("Exists(%q): %v, %v", slug, there, err)
		}
	}
}

// contractListing: what a listing hands out (as slugs, by list) for each
// kind of scope; the zero Scope nothing; a refused scope ErrBadScope and
// nothing; see answering false ends it.
func contractListing(t *testing.T, ctx context.Context, st storage.Pages, list func(storage.Scope, func(string) bool) error) {
	slugs := func(in storage.Scope) ([]string, error) {
		var out []string
		err := list(in, func(slug string) bool { out = append(out, slug); return true })
		slices.Sort(out)
		return out, err
	}
	cases := []struct {
		name string
		in   storage.Scope
		want []string
	}{
		{"Whole()", storage.Whole(), pagesThere},
		{`In("")`, storage.In(""), nil},
		{`In("main")`, storage.In("main"), []string{"main/empty", "main/index"}},
		{`Under("main/notes")`, storage.Under("main/notes"), []string{"main/notes/a", "main/notes/deep/b"}},
		{`In("main/notes")`, storage.In("main/notes"), []string{"main/notes/a"}},
		{"Under(alice)", storage.Under(alice), []string{alice + "/e"}},
		{`Whole().But("dev")`, storage.Whole().But(place.SpaceStores.SpaceFolder("dev")), []string{"main/empty", "main/index", "main/notes-x/c", "main/notes/a", "main/notes/deep/b", alice + "/e"}},
		{`Whole().But("main/notes/a", "main/index")`, storage.Whole().But("main/notes/a", "main/index"), []string{place.SpaceStores.SpaceFolder("dev") + "/d", "main/empty", "main/notes-x/c", "main/notes/deep/b", alice + "/e"}},
		{`In("main").And(Under("dev"))`, storage.In("main").And(storage.Under(place.SpaceStores.SpaceFolder("dev"))), []string{place.SpaceStores.SpaceFolder("dev") + "/d", "main/empty", "main/index"}},
		{`Under("missing")`, storage.Under("missing"), nil},
		{"zero", storage.Scope{}, nil},
		{"Under()", storage.Under(), nil},
		{"zero.But", storage.Scope{}.But("main/notes"), nil},
	}
	for _, c := range cases {
		if got, err := slugs(c.in); err != nil || !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, %v; want %q", c.name, got, err, c.want)
		}
	}
	for _, in := range []storage.Scope{storage.Under("_x"), storage.Under("main/_x"), storage.Under("main/_tasks"), storage.Under("main/_assets"), storage.Under(".zone"), storage.Under(".git"), storage.Under("main/notes/../_x"),
		storage.Under("main/notes/~x"), storage.In("../x"), storage.Whole().But(".."), storage.Under(".GIT"), storage.Under("main/notes/.git"), storage.Under("lost+found")} {
		if got, err := slugs(in); !errors.Is(err, storage.ErrBadScope) || got != nil {
			t.Errorf("%+v: %q, %v: not ErrBadScope", in, got, err)
		}
	}
	contractUnderNothing(t)
	n := 0
	if err := list(storage.Whole(), func(string) bool { n++; return n < 2 }); err != nil || n != 2 {
		t.Errorf("see answered false on the second page: %d seen, %v", n, err)
	}
}

// contractFolders: the folders one level down that hold something, the
// rules held; none for a folder that isn't there; ErrBadScope for a name
// the rules refuse.
func contractFolders(t *testing.T, ctx context.Context, st storage.Pages) {
	cases := map[string][]string{
		"":                                   {place.SpaceStores.SpaceFolder("dev"), place.SpaceStores.MainFolder(), place.UserMark},
		"main":                               {"main/notes", "main/notes-x", "main/top-only"},
		"main/notes":                         {"main/notes/deep"},
		place.UserMark:                       {"~/alice", "~/bob"},
		"~/alice":                            {alice},
		place.SpaceStores.SpaceFolder("dev"): nil,
		alice:                                nil,
		"missing":                            nil,
		"main/notes/a":                       nil,
	}
	for under, want := range cases {
		got, err := st.Folders(ctx, under)
		slices.Sort(got)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("Folders(%q): %q, %v; want %q", under, got, err, want)
		}
	}
	for _, under := range []string{"_x", ".zone", ".git", "..", "main/notes/..", "/main/notes", "main/notes/~x", tildeAlice} {
		if got, err := st.Folders(ctx, under); !errors.Is(err, storage.ErrBadScope) || got != nil {
			t.Errorf("Folders(%q): %q, %v: not ErrBadScope", under, got, err)
		}
	}
}

// contractFailedListing: a folder the rules accept that can't be listed
// (unlistable's, below main/notes/long and main/only/long) fails every listing that
// covers it, with an error that is not ErrNotExist: no shorter list taken
// for the whole (access's walk read it as a wiki without that folder's
// pages). A scope that doesn't cover it still answers, and so does every
// listing past a folder the rules refuse (lost+found at the top, _x,
// .git, a misplaced ~), at the top or one level down, which no store reads.
func contractFailedListing(t *testing.T, ctx context.Context, st storage.Pages) {
	listings := map[string]func(storage.Scope) error{
		"Names": func(in storage.Scope) error { return st.Names(ctx, in, func(string) bool { return true }) },
		"List":  func(in storage.Scope) error { return st.List(ctx, in, func(storage.PageInfo) bool { return true }) },
		"Texts": func(in storage.Scope) error {
			return st.Texts(ctx, in, func(storage.PageInfo, string) bool { return true })
		},
	}
	for name, list := range listings {
		for _, in := range []storage.Scope{storage.Whole(), storage.Under("main/notes"), storage.Under("main/notes/long"), storage.Whole().But("main/only")} {
			if err := list(in); err == nil || errors.Is(err, storage.ErrNotExist) {
				t.Errorf("%s(%+v) over a folder that can't be listed: %v", name, in, err)
			} else if !namesItsFolders(err, in) {
				t.Errorf("%s(%+v): a Skipped that names no folder it couldn't go into: %v", name, in, err)
			}
		}
		for _, in := range []storage.Scope{storage.In(""), storage.Under(place.SpaceStores.SpaceFolder("dev")), storage.Whole().But("main/notes", "main/only")} {
			if err := list(in); err != nil {
				t.Errorf("%s(%+v), which doesn't cover it: %v", name, in, err)
			}
		}
	}
	for _, under := range []string{"main", "main/notes", "main/notes/long"} {
		if got, err := st.Folders(ctx, under); err == nil || errors.Is(err, storage.ErrNotExist) {
			t.Errorf("Folders(%q) over a folder that can't be listed: %q, %v", under, got, err)
		}
	}
	if got, err := st.Folders(ctx, place.SpaceStores.SpaceFolder("dev")); err != nil || len(got) != 0 {
		t.Errorf("Folders(\"dev\"), past none: %q, %v", got, err)
	}
	if got, err := st.Folders(ctx, place.UserMark); err != nil || len(got) != 2 {
		t.Errorf("Folders(\"~\"), past none: %q, %v", got, err)
	}
}

// contractPastRefused: where only folders the rules refuse can't be
// listed (lost+found at the top, _x, .git), every listing of the whole
// wiki answers, as if they weren't there.
func contractPastRefused(t *testing.T, ctx context.Context, st storage.Pages) {
	var names []string
	if err := st.Names(ctx, storage.Whole(), func(slug string) bool { names = append(names, slug); return true }); err != nil || len(names) != len(pagesThere) {
		t.Errorf("Names past folders the rules refuse: %q, %v", names, err)
	}
	if err := st.Texts(ctx, storage.Whole(), func(storage.PageInfo, string) bool { return true }); err != nil {
		t.Errorf("Texts past folders the rules refuse: %v", err)
	}
	got, err := st.Folders(ctx, "")
	if slices.Sort(got); err != nil || !slices.Equal(got, []string{place.SpaceStores.SpaceFolder("dev"), place.SpaceStores.MainFolder(), place.UserMark}) {
		t.Errorf("Folders(\"\") past folders the rules refuse: %q, %v", got, err)
	}
}

// contractLostFoundBelow: lost+found is the file system's own folder
// only at the wiki's top: below it, a folder like any other, its pages
// listed and read; one that can't be listed an error, never "none".
func contractLostFoundBelow(t *testing.T, ctx context.Context, make Maker, unlistable Unlistable) {
	st := make(t, Rules(), map[string]string{"main/notes/lost+found/p.md": "# P\n", "lost+found/q.md": "# Q\n"})
	var names []string
	if err := st.Names(ctx, storage.Whole(), func(slug string) bool { names = append(names, slug); return true }); err != nil || !slices.Equal(names, []string{"main/notes/lost+found/p"}) {
		t.Errorf("Names: %q, %v", names, err)
	}
	if text, _, err := st.Read(ctx, "main/notes/lost+found/p"); err != nil || text != "# P\n" {
		t.Errorf("Read: %q, %v", text, err)
	}
	if got, err := st.Folders(ctx, "main/notes"); err != nil || !slices.Equal(got, []string{"main/notes/lost+found"}) {
		t.Errorf("Folders(\"main/notes\"): %q, %v", got, err)
	}
	unlistable(t, st, "main/notes/lost+found/locked")
	if err := st.Names(ctx, storage.Whole(), func(string) bool { return true }); err == nil || errors.Is(err, storage.ErrNotExist) {
		t.Errorf("Names over main/notes/lost+found that can't be listed: %v", err)
	}
	if got, err := st.Folders(ctx, "main/notes/lost+found"); err == nil {
		t.Errorf("Folders(\"main/notes/lost+found\") over a folder it can't list: %q", got)
	}
}

// contractStoreBelowTop: a store below the wiki's top (a space's:
// NameRules.BelowTop) holds a file system's own folder as any other: its
// lost+found/a.md is listed and read, where a store at the top
// skips it (contractLostFoundBelow).
func contractStoreBelowTop(t *testing.T, ctx context.Context, make Maker) {
	rules := Rules().Below(place.SpaceStores.MainFolder())
	st := make(t, rules, map[string]string{"lost+found/a.md": "# A\n", "b.md": "# B\n"})
	var names []string
	if err := st.Names(ctx, storage.Whole(), func(slug string) bool { names = append(names, slug); return true }); err != nil || !slices.Equal(names, []string{"b", "lost+found/a"}) {
		t.Errorf("Names: %q, %v", names, err)
	}
	names = nil
	if err := st.Names(ctx, storage.Under("lost+found"), func(slug string) bool { names = append(names, slug); return true }); err != nil || !slices.Equal(names, []string{"lost+found/a"}) {
		t.Errorf("Names(Under(\"lost+found\")): %q, %v", names, err)
	}
	if text, _, err := st.Read(ctx, "lost+found/a"); err != nil || text != "# A\n" {
		t.Errorf("Read: %q, %v", text, err)
	}
	if got, err := st.Folders(ctx, ""); err != nil || !slices.Equal(got, []string{"lost+found"}) {
		t.Errorf("Folders(\"\"): %q, %v", got, err)
	}
}

// namesItsFolders: err, of a listing over in past the unlistable folders
// below notes/long and only/long, fails as a whole, or is a Skipped whose
// Folders name, at or below each of them in, a folder it couldn't go
// into. A Skipped with no Folders means only pages were skipped: access's
// guides (guides.go keep) would read the places of those folders as
// read whole.
func namesItsFolders(err error, in storage.Scope) bool {
	var sk *storage.Skipped
	if !errors.As(err, &sk) {
		return true
	}
	for _, rel := range []string{"main/notes/long", "main/only/long"} {
		below := func(f string) bool { return f == rel || strings.HasPrefix(f, rel+"/") }
		if in.Covers(rel+"/x") && !slices.ContainsFunc(sk.Folders, below) {
			return false
		}
	}
	return true
}

// contractUnderNothing: Under("") panics in a test (storage.Under), the
// mistake seen where it is made; outside one it is ErrBadScope.
func contractUnderNothing(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error(`Under("") in a test: no panic`)
		}
	}()
	storage.Under("")
}
