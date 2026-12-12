// The storage contract: what every store's own tests run against it
// (RunPages), so that two stores answer alike: the name rules on every
// method, the zero Scope reading nothing, "" never everything, "not there"
// kept apart from "failed". A store's own failures (a disk that fails)
// are its own tests'; the contract holds what every store can be made to
// show.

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
// backslash, a "~" only first in a user's folder in spaces/, each part one
// the file systems read as written, no "_" or "." folder on the way), for
// the stores' tests: the wiki hands its own to a store it opens.
func Rules() storage.NameRules {
	page := func(slug string) bool {
		if strings.HasPrefix(slug, "/") || strings.HasPrefix(slug, `"`) || strings.ContainsFunc(slug, mdtext.BadNameRune) {
			return false
		}
		clean := path.Clean(slug)
		if !place.UserMarkPlaced(clean) {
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
	return storage.NameRules{Page: page, File: page}
}

// Maker: a store of the kind under test, opened with rules, holding the
// files named (rel to text: pages as "slug.md", and whatever else the
// wiki's folder may hold). Each call a new one.
type Maker func(t *testing.T, rules storage.NameRules, files map[string]string) storage.Pages

// alice: a user's folder; tildeAlice: where it was before spaces/~/,
// which the rules refuse.
var alice, tildeAlice = place.UserFolder("alice"), place.SpacesDir + "/" + place.UserMark + "alice"

// pagesWiki: the files every contract test's store holds: pages at the
// top, in folders and in spaces, and what is no page (an upload, a task
// file, a page in a folder or under a name the rules refuse, .zone's and
// .git's files, a file that isn't markdown).
var pagesWiki = map[string]string{
	"index.md":                    "# Home\r\nline\r\n",
	"empty.md":                    "",
	"notes/a.md":                  "# A\n",
	"notes/deep/b.md":             "# B\n",
	"notes-x/c.md":                "# C\n",
	"spaces/dev/d.md":             "# D\n",
	alice + "/e.md":               "# E\n",
	alice + "/_assets/up.md":      "upload",
	"_tasks/tasks.md":             "tasks",
	"_x/page.md":                  "no page",
	".zone/config.md":             "secret",
	".git/HEAD.md":                "ref",
	"notes/a.txt":                 "no page",
	"notes/~x/f.md":               "a ~ out of place",
	"bad\x01name.md":              "a refused rune",
	`"quoted.md`:                  "a leading quote",
	tildeAlice + "/g.md":          "a ~ out of place",
	"notes/con.md":                "a device's name",
	"top-only/_assets/upload.pdf": "an upload in a folder with no page",
	place.UserFolder("bob") + "/_assets/scan.jpeg": "bob's upload",
}

// pagesThere: the pages of pagesWiki.
var pagesThere = []string{"empty", "index", "notes-x/c", "notes/a", "notes/deep/b", "spaces/dev/d", alice + "/e"}

// refusedNames: slugs no method may reach a file by: they leave the wiki,
// name the store's own files, or the rules refuse them (each is a file of
// pagesWiki, or would name one but for its spelling).
var refusedNames = []string{"", "..", "../index", "notes/../index", "/index", "notes//a", "./index", `notes\a`,
	"_x/page", ".zone/config", ".git/HEAD", "notes/~x/f", tildeAlice + "/g", "bad\x01name", `"quoted`, "notes/con",
	alice + "/_assets/up", "_tasks/tasks"}

// RunPages: the pages' contract, each method a subtest of its name;
// a method of storage.Pages without one fails it.
func RunPages(t *testing.T, make Maker) {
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
	run("Folders", func(t *testing.T) { t.Parallel(); contractFolders(t, ctx, open(t)) })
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
	text, at, err := st.Read(ctx, "index")
	if err != nil || text != "# Home\nline\n" || at.IsZero() {
		t.Errorf("index: %q, %v, %v", text, at, err)
	}
	if text, at, err := st.Read(ctx, "empty"); err != nil || text != "" || at.IsZero() {
		t.Errorf("empty: %q, %v, %v", text, at, err)
	}
	if _, other, err := st.Read(ctx, "notes/a"); err != nil || other == at {
		t.Errorf("notes/a: %v, the same stamp as index's: %v", err, other == at)
	}
	for _, slug := range append([]string{"missing", "notes/missing", "missing/deeper"}, refusedNames...) {
		if text, at, err := st.Read(ctx, slug); !errors.Is(err, storage.ErrNotExist) || text != "" || !at.IsZero() {
			t.Errorf("%q: %q, %v, %v: not ErrNotExist", slug, text, at, err)
		}
	}
}

// contractStat: a page's facts, its stamp Read's; ErrNotExist as Read.
func contractStat(t *testing.T, ctx context.Context, st storage.Pages) {
	pi, err := st.Stat(ctx, "notes/a")
	_, at, rerr := st.Read(ctx, "notes/a")
	if err != nil || rerr != nil || pi.Slug != "notes/a" || pi.At != at || pi.At.IsZero() || pi.Size != 4 || pi.Modified.IsZero() {
		t.Errorf("notes/a: %+v, %v (Read: %v, %v)", pi, err, at, rerr)
	}
	for _, slug := range append([]string{"missing", "notes/missing"}, refusedNames...) {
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
		{`In("")`, storage.In(""), []string{"empty", "index"}},
		{`Under("notes")`, storage.Under("notes"), []string{"notes/a", "notes/deep/b"}},
		{`In("notes")`, storage.In("notes"), []string{"notes/a"}},
		{"Under(alice)", storage.Under(alice), []string{alice + "/e"}},
		{`Whole().But("spaces")`, storage.Whole().But("spaces"), []string{"empty", "index", "notes-x/c", "notes/a", "notes/deep/b"}},
		{`Whole().But("notes/a", "index")`, storage.Whole().But("notes/a", "index"), []string{"empty", "notes-x/c", "notes/deep/b", "spaces/dev/d", alice + "/e"}},
		{`In("").And(Under("spaces"))`, storage.In("").And(storage.Under("spaces")), []string{"empty", "index", "spaces/dev/d", alice + "/e"}},
		{`Under("missing")`, storage.Under("missing"), nil},
		{"zero", storage.Scope{}, nil},
		{"Under()", storage.Under(), nil},
		{"zero.But", storage.Scope{}.But("notes"), nil},
	}
	for _, c := range cases {
		if got, err := slugs(c.in); err != nil || !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, %v; want %q", c.name, got, err, c.want)
		}
	}
	for _, in := range []storage.Scope{storage.Under(""), storage.Under("_x"), storage.Under("_tasks"), storage.Under("_assets"), storage.Under(".zone"), storage.Under(".git"), storage.Under("notes/../_x"),
		storage.Under("notes/~x"), storage.In("../x"), storage.Whole().But(".."), storage.Whole().And(storage.Under(""))} {
		if got, err := slugs(in); !errors.Is(err, storage.ErrBadScope) || got != nil {
			t.Errorf("%+v: %q, %v: not ErrBadScope", in, got, err)
		}
	}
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
		"":             {"notes", "notes-x", "spaces", "top-only"},
		"notes":        {"notes/deep"},
		"spaces":       {"spaces/dev", place.UsersDir},
		place.UsersDir: {alice, place.UserFolder("bob")},
		alice:          nil,
		"missing":      nil,
		"notes/a":      nil,
	}
	for under, want := range cases {
		got, err := st.Folders(ctx, under)
		slices.Sort(got)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("Folders(%q): %q, %v; want %q", under, got, err, want)
		}
	}
	for _, under := range []string{"_x", ".zone", ".git", "..", "notes/..", "/notes", "notes/~x", tildeAlice} {
		if got, err := st.Folders(ctx, under); !errors.Is(err, storage.ErrBadScope) || got != nil {
			t.Errorf("Folders(%q): %q, %v: not ErrBadScope", under, got, err)
		}
	}
}
