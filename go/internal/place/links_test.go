package place_test

import (
	_ "embed"
	"encoding/json"
	"slices"
	"testing"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/place"
	"zonewiki/internal/taskmodel"
)

// linksTableJSON: how links resolve and are written under each layout, a
// table the JS twin reads too (design-6b, 6b1 and 6b4).
//
//go:embed testdata/links.json
var linksTableJSON []byte

type linksTableFrom struct {
	Page    *string `json:"page"`
	Space   *string `json:"space"`
	Nowhere bool    `json:"nowhere"`
}

type linksTableWant struct {
	Rel  string `json:"rel"`
	Form string `json:"form"`
	OK   bool   `json:"ok"`
	Want string `json:"want"`
	// Refused: RefusesHref's answer (section refuses).
	Refused bool `json:"refused"`
}

type linksTableRow struct {
	From    linksTableFrom  `json:"from"`
	Link    string          `json:"link"`
	Href    string          `json:"href"`
	Written string          `json:"written"`
	Form    string          `json:"form"`
	Pages   []string        `json:"pages"`
	One     *linksTableWant `json:"one"`
	Spaces  *linksTableWant `json:"spaces"`
}

type linksTable struct {
	Links   []linksTableRow `json:"links"`
	Hrefs   []linksTableRow `json:"hrefs"`
	LinkFor []linksTableRow `json:"linkFor"`
	HrefFor []linksTableRow `json:"hrefFor"`
	Refuses []linksTableRow `json:"refuses"`
}

var linksTableForms = map[string]place.HrefForm{"md": place.RelMd, "bare": place.RelBare, "abs": place.Abs}

// linksTableMakeFrom: the row's from under l, made as the code makes one
// (From{} where the row gives none).
func linksTableMakeFrom(l place.StoreLayout, f linksTableFrom) place.From {
	switch {
	case f.Page != nil:
		from, _ := place.FromPage(l, *f.Page)
		return from
	case f.Space != nil:
		return place.FromSpace(l, *f.Space)
	case f.Nowhere:
		return place.FromNowhere(l)
	}
	return place.From{}
}

// linksTableEach: each row's answer under each layout it gives one for.
func linksTableEach(rows []linksTableRow, each func(l place.StoreLayout, name string, r linksTableRow, w linksTableWant)) {
	for _, r := range rows {
		if r.One != nil {
			each(place.OneStore, "OneStore", r, *r.One)
		}
		if r.Spaces != nil {
			each(place.SpaceStores, "SpaceStores", r, *r.Spaces)
		}
	}
}

// The shared table: every row under every layout it names.
func TestLinksTable(t *testing.T) {
	t.Parallel()
	var table linksTable
	if err := json.Unmarshal(linksTableJSON, &table); err != nil {
		t.Fatal(err)
	}
	if len(table.Links) == 0 || len(table.Hrefs) == 0 || len(table.LinkFor) == 0 || len(table.HrefFor) == 0 || len(table.Refuses) == 0 {
		t.Fatalf("a section of the table is empty: %d %d %d %d %d", len(table.Links), len(table.Hrefs), len(table.LinkFor), len(table.HrefFor), len(table.Refuses))
	}
	linksTableEach(table.Links, func(l place.StoreLayout, name string, r linksTableRow, w linksTableWant) {
		isPage := func(rel string) bool { return slices.Contains(r.Pages, rel) }
		if rel, ok := place.ResolveLink(linksTableMakeFrom(l, r.From), r.Link, isPage); rel != w.Rel || ok != w.OK {
			t.Errorf("%s ResolveLink(%+v, %q) pages %q: %q, %v; want %q, %v", name, r.From, r.Link, r.Pages, rel, ok, w.Rel, w.OK)
		}
	})
	linksTableEach(table.Hrefs, func(l place.StoreLayout, name string, r linksTableRow, w linksTableWant) {
		rel, form, ok := place.ResolveHref(linksTableMakeFrom(l, r.From), r.Href)
		if !ok {
			rel, form = "", -1
		}
		want, known := linksTableForms[w.Form]
		if !w.OK {
			want, known = -1, true
		}
		if !known || rel != w.Rel || ok != w.OK || form != want {
			t.Errorf("%s ResolveHref(%+v, %q): %q, %v, %v; want %+v", name, r.From, r.Href, rel, form, ok, w)
		}
	})
	linksTableEach(table.LinkFor, func(l place.StoreLayout, name string, r linksTableRow, w linksTableWant) {
		if got := place.LinkFor(linksTableMakeFrom(l, r.From), r.Written, w.Rel); got != w.Want {
			t.Errorf("%s LinkFor(%+v, %q, %q): %q; want %q", name, r.From, r.Written, w.Rel, got, w.Want)
		}
	})
	linksTableEach(table.HrefFor, func(l place.StoreLayout, name string, r linksTableRow, w linksTableWant) {
		form, known := linksTableForms[r.Form]
		if got := place.HrefFor(linksTableMakeFrom(l, r.From), w.Rel, form); !known || got != w.Want {
			t.Errorf("%s HrefFor(%+v, %q, %s): %q; want %q", name, r.From, w.Rel, r.Form, got, w.Want)
		}
	})
	linksTableEach(table.Refuses, func(l place.StoreLayout, name string, r linksTableRow, w linksTableWant) {
		if got := place.RefusesHref(linksTableMakeFrom(l, r.From), r.Href); got != w.Refused {
			t.Errorf("%s RefusesHref(%+v, %q): %v; want %v", name, r.From, r.Href, got, w.Refused)
		}
	})
}

// linksRoundTripCase: rels to link to from froms, under one layout.
type linksRoundTripCase struct {
	name  string
	l     place.StoreLayout
	froms []place.From
	rels  []string
}

func linksRoundTripCases(t *testing.T) []linksRoundTripCase {
	t.Helper()
	page := func(l place.StoreLayout, rel string) place.From {
		f, ok := place.FromPage(l, rel)
		if !ok {
			t.Fatalf("FromPage(%v, %q) not ok", l, rel)
		}
		return f
	}
	return []linksRoundTripCase{
		{"OneStore", place.OneStore,
			[]place.From{page(place.OneStore, "p"), page(place.OneStore, "spaces/dev/notes/p"), place.FromSpace(place.OneStore, "dev"), place.FromNowhere(place.OneStore)},
			[]string{"idea", "spaces/dev/idea", "spaces/dev/notes/deep/x", "spaces/~/alice/x", "Meeting Notes", "spaces/dev/Meeting Notes", "a_b/c-d"}},
		{"SpaceStores", place.SpaceStores,
			[]place.From{page(place.SpaceStores, "dev/p"), page(place.SpaceStores, "dev/notes/deep/p"), page(place.SpaceStores, "main/x"),
				page(place.SpaceStores, "~/alice/home/a/p"), place.FromSpace(place.SpaceStores, "~/alice/journal"), place.FromNowhere(place.SpaceStores)},
			[]string{"dev/idea", "dev/notes/x", "main/idea", "main/a/b/c", "~/alice/home/x", "~/alice/journal/a/b", "dev/Meeting Notes", "main/a_b/c-d"}},
	}
}

// What LinkFor and HrefFor write resolves back to the rel they wrote it
// for, in every form, with the rel a page (a written name, "Meeting
// Notes", is found only as one). Under OneStore a link written from the
// top as a written name is today's exception: [[/Meeting Notes]] is
// slugged, as LinkSlug always did.
func TestLinkRoundTrips(t *testing.T) {
	t.Parallel()
	for _, c := range linksRoundTripCases(t) {
		for _, f := range c.froms {
			for _, rel := range c.rels {
				isPage := func(r string) bool { return r == rel }
				for _, written := range []string{"old", "/old/x"} {
					link := place.LinkFor(f, written, rel)
					if c.l == place.OneStore && written != "old" && mdtext.ToSlug(rel) != rel {
						continue
					}
					if got, ok := place.ResolveLink(f, link, isPage); link == "" || !ok || got != rel {
						t.Errorf("%s from %+v: LinkFor(%q, %q) is %q, which resolves to %q, %v", c.name, f, written, rel, link, got, ok)
					}
				}
				for _, form := range []place.HrefForm{place.RelMd, place.RelBare, place.Abs} {
					href := place.HrefFor(f, rel, form)
					got, gotForm, ok := place.ResolveHref(f, href)
					if href == "" || !ok || got != rel || gotForm != form && !(gotForm == place.Abs && c.l == place.SpaceStores) {
						t.Errorf("%s from %+v: HrefFor(%q, %v) is %q, which resolves to %q, %v, %v", c.name, f, rel, form, href, got, gotForm, ok)
					}
				}
			}
		}
	}
}

// A From not made by FromPage, FromSpace or FromNowhere (From{}, a
// field never set) is not ok for any link in either layout, though its
// layout field reads as OneStore's: nothing resolves from the top by
// default (design-6b H3).
func TestZeroFromResolvesNothing(t *testing.T) {
	t.Parallel()
	var zero place.From
	for _, link := range []string{"idea", "/idea", "/dev/idea", "Meeting Notes", "/~/alice/home/x", "spaces/dev/x"} {
		if rel, ok := place.ResolveLink(zero, link, func(string) bool { return true }); ok || rel != "" {
			t.Errorf("ResolveLink(From{}, %q): %q, %v", link, rel, ok)
		}
		if c := place.LinkCandidates(zero, link); c != nil {
			t.Errorf("LinkCandidates(From{}, %q): %q", link, c)
		}
		if got := place.LinkFor(zero, link, "dev/idea"); got != "" {
			t.Errorf("LinkFor(From{}, %q, dev/idea): %q", link, got)
		}
	}
	for _, href := range []string{"a", "a.md", "../a", "/page/a", "/page/dev/a", "./a"} {
		if rel, _, ok := place.ResolveHref(zero, href); ok || rel != "" {
			t.Errorf("ResolveHref(From{}, %q): %q, %v", href, rel, ok)
		}
	}
	for _, form := range []place.HrefForm{place.RelMd, place.RelBare, place.Abs} {
		if got := place.HrefFor(zero, "dev/a", form); got != "" {
			t.Errorf("HrefFor(From{}, dev/a, %v): %q", form, got)
		}
	}
	for _, l := range []place.StoreLayout{place.OneStore, place.SpaceStores, place.StoreLayout(99)} {
		if f, ok := place.FromPage(l, "x"); l != place.OneStore && (ok || f != zero) {
			t.Errorf("FromPage(%v, x), no one's: %+v, %v", l, f, ok)
		}
	}
	for _, rel := range []string{"dev/../p", "dev/a//p", "dev/./p", "dev/a/", "dev/%2e%2e/p", "dev/a%2Eb/p", "dev/a\\b/p"} {
		if f, ok := place.FromPage(place.SpaceStores, rel); ok || f != zero {
			t.Errorf("FromPage(SpaceStores, %q), a name inside the space unclean: %+v, %v", rel, f, ok)
		}
	}
	if place.FromNowhere(place.StoreLayout(99)) != zero || place.FromSpace(place.SpaceStores, "spaces") != zero {
		t.Error("an unknown layout or no space's key made a From")
	}
}

// The candidates in order: the name as written, then its slug, each a rel;
// once where they are one.
func TestLinkCandidatesInOrder(t *testing.T) {
	t.Parallel()
	dev, _ := place.FromPage(place.SpaceStores, "dev/p")
	one, _ := place.FromPage(place.OneStore, "spaces/dev/p")
	for _, c := range []struct {
		f    place.From
		link string
		want []string
	}{
		{one, "Meeting Notes", []string{"Meeting Notes", "meeting-notes"}},
		{one, "idea", []string{"idea"}},
		{one, "", nil},
		{dev, "Meeting Notes", []string{"dev/Meeting Notes", "dev/meeting-notes"}},
		{dev, "/Main/Meeting Notes", []string{"main/Meeting Notes", "main/meeting-notes"}},
		{dev, "idea", []string{"dev/idea"}},
		{dev, "../x", []string{"dev/x"}},
		{dev, "/x", nil},
		{place.FromNowhere(place.SpaceStores), "idea", nil},
	} {
		if got := place.LinkCandidates(c.f, c.link); !slices.Equal(got, c.want) {
			t.Errorf("LinkCandidates(%+v, %q): %q; want %q", c.f, c.link, got, c.want)
		}
	}
}

// A wikilink's target rels: every candidate under SpaceStores, the slug
// alone under OneStore (as before), none from the zero From.
func TestTargetRelsKeepEveryCandidate(t *testing.T) {
	t.Parallel()
	dev, _ := place.FromPage(place.SpaceStores, "dev/p")
	one, _ := place.FromPage(place.OneStore, "spaces/dev/p")
	for _, c := range []struct {
		f    place.From
		link string
		want []string
	}{
		{one, "Meeting Notes", []string{"meeting-notes"}},
		{one, "/Idea", []string{"idea"}},
		{one, "???", nil},
		{dev, "Meeting Notes", []string{"dev/Meeting Notes", "dev/meeting-notes"}},
		{dev, "/main/Idea", []string{"main/Idea", "main/idea"}},
		{dev, "/x", nil},
		{place.FromNowhere(place.SpaceStores), "idea", nil},
		{place.From{}, "idea", nil},
	} {
		if got := place.TargetRels(c.f, c.link); !slices.Equal(got, c.want) {
			t.Errorf("TargetRels(%+v, %q): %q; want %q", c.f, c.link, got, c.want)
		}
	}
}

// The space an owner's tasks are in under SpaceStores, their text's From:
// the shared ones main, a user's their personal space, a private space's
// and a group's their own; none for the zero Owner or an owner no space
// is.
func TestOwnerSpaceNamesTheTasksSpace(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		o   taskmodel.Owner
		key string
	}{
		{taskmodel.SharedOwner(), "main"},
		{taskmodel.UserOwner("alice"), "~/alice/home"},
		{taskmodel.PrivateSpaceOwner("alice", "journal"), "~/alice/journal"},
		{taskmodel.SpaceOwner("dev"), "dev"},
		{taskmodel.Owner{}, ""},
		{taskmodel.UserOwner(""), ""},
		{taskmodel.UserOwner("@"), ""},
		{taskmodel.UserOwner("Alice"), ""},
		{taskmodel.ParseOwner("alice/"), ""},
		{taskmodel.PrivateSpaceOwner("alice", "home"), ""},
		{taskmodel.SpaceOwner("main"), ""},
		{taskmodel.SpaceOwner("spaces"), ""},
		{taskmodel.SpaceOwner("Dev"), ""},
	} {
		key, ok := place.OwnerSpace(c.o)
		if key != c.key || ok != (c.key != "") {
			t.Errorf("OwnerSpace(%v): %q, %v; want %q", c.o, key, ok, c.key)
		}
		if ok && place.FromSpace(place.SpaceStores, key) == (place.From{}) {
			t.Errorf("OwnerSpace(%v) is %q, which FromSpace refuses", c.o, key)
		}
	}
}

// A task's text resolves from its owner's space under SpaceStores (a bare
// link in it, a ".." above it refused), from the top under OneStore
// whoever owns it, and from nowhere for an owner of no space.
func TestFromOwnerIsTheOwnersSpace(t *testing.T) {
	t.Parallel()
	never := func(string) bool { return false }
	for _, c := range []struct {
		l    place.StoreLayout
		o    taskmodel.Owner
		want string // ResolveLink of "x"; "": not ok
	}{
		{place.SpaceStores, taskmodel.SpaceOwner("dev"), "dev/x"},
		{place.SpaceStores, taskmodel.UserOwner("alice"), "~/alice/home/x"},
		{place.SpaceStores, taskmodel.SharedOwner(), "main/x"},
		{place.SpaceStores, taskmodel.Owner{}, ""},
		{place.OneStore, taskmodel.SpaceOwner("dev"), "x"},
		{place.OneStore, taskmodel.Owner{}, "x"},
	} {
		f := place.FromOwner(c.l, c.o)
		if rel, ok := place.ResolveLink(f, "x", never); rel != c.want && (ok || c.want != "") {
			t.Errorf("FromOwner(%v, %v): [[x]] is %q, %v; want %q", c.l, c.o, rel, ok, c.want)
		}
	}
	if f := place.FromOwner(place.SpaceStores, taskmodel.SpaceOwner("dev")); !place.RefusesHref(f, "../main/x") || place.RefusesHref(f, "y") {
		t.Error(`FromOwner(dev): "../main/x" not refused or "y" refused`)
	}
}

// Only a From of OneStore refuses nothing (RefusesAny): the zero From and
// every From of SpaceStores may refuse.
func TestRefusesAnyButOneStore(t *testing.T) {
	t.Parallel()
	for f, want := range map[place.From]bool{
		place.FromNowhere(place.OneStore):                               false,
		place.FromOwner(place.OneStore, taskmodel.SpaceOwner("dev")):    false,
		place.FromNowhere(place.SpaceStores):                            true,
		place.FromOwner(place.SpaceStores, taskmodel.SpaceOwner("dev")): true,
		{}: true,
	} {
		if place.RefusesAny(f) != want {
			t.Errorf("RefusesAny(%+v) = %v", f, !want)
		}
	}
}

// The converter (6c's, built and tested here): a link or href resolved
// under the old From, its rel moved, written under the new one; left as
// written where it doesn't resolve or moved has no place for it.
func TestConverterRewritesThroughMoved(t *testing.T) {
	t.Parallel()
	moved := func(rel string) (string, bool) {
		switch {
		case rel == "gone":
			return "", false
		case len(rel) > len("spaces/dev/") && rel[:len("spaces/dev/")] == "spaces/dev/":
			return "dev/" + rel[len("spaces/dev/"):], true
		}
		return "main/" + rel, true
	}
	oldDev, _ := place.FromPage(place.OneStore, "spaces/dev/notes/p")
	newDev, _ := place.FromPage(place.SpaceStores, "dev/notes/p")
	oldMain, _ := place.FromPage(place.OneStore, "recipes/soup")
	newMain, _ := place.FromPage(place.SpaceStores, "main/recipes/soup")
	pages := func(rel string) bool { return rel == "Meeting Notes" }
	for _, c := range []struct {
		from, to    place.From
		link, want  string
		ok          bool
		href, wantH string
		okH         bool
	}{
		{oldDev, newDev, "spaces/dev/idea", "idea", true, "../idea.md", "../idea.md", true},
		{oldDev, newDev, "idea", "/main/idea", true, "/page/idea", "/page/main/idea", true},
		{oldDev, newDev, "/spaces/dev/idea", "/dev/idea", true, "/page/spaces/dev/x", "/page/dev/x", true},
		{oldDev, newDev, "Meeting Notes", "/main/Meeting Notes", true, "../../../x", "/page/main/x", true},
		{oldMain, newMain, "idea", "idea", true, "../idea", "../idea", true},
		{oldMain, newMain, "/idea", "/main/idea", true, "/page/recipes/x", "/page/main/recipes/x", true},
		{oldMain, newMain, "Spaces/Dev/X", "/dev/x", true, "../spaces/dev/x.md", "/page/dev/x", true},
		{oldMain, newMain, "gone", "gone", false, "../gone", "../gone", false},
		{oldMain, newMain, "", "", false, "https://example.com", "https://example.com", false},
		{oldMain, place.From{}, "idea", "idea", false, "../idea", "../idea", false},
		{place.From{}, newMain, "idea", "idea", false, "../idea", "../idea", false},
	} {
		conv := place.Convert(c.from, c.to, moved)
		if got, ok := conv.Link(c.link, pages); got != c.want || ok != c.ok {
			t.Errorf("Link(%q): %q, %v; want %q, %v", c.link, got, ok, c.want, c.ok)
		}
		if got, ok := conv.Href(c.href); got != c.wantH || ok != c.okH {
			t.Errorf("Href(%q): %q, %v; want %q, %v", c.href, got, ok, c.wantH, c.okH)
		}
	}
}

// A wikilink is a name, never a path that climbs: under SpaceStores its
// ".." names are slugged away and it stays in the from's space (its
// written name, holding them, is no candidate), even where a page of
// the climbed-to rel exists. Decided in round 1 of 6b1's review: only a
// markdown href's ".." climbs, and above the space's top it is refused.
func TestAWikilinkNeverClimbsOutOfItsSpace(t *testing.T) {
	t.Parallel()
	f, _ := place.FromPage(place.SpaceStores, "dev/notes/p")
	every := func(string) bool { return true }
	for link, want := range map[string]string{"../x": "dev/x", "../../main/x": "dev/main/x", "./../~/alice/home/x": "dev/alice/home/x", "/dev/../main/x": "dev/main/x"} {
		if rel, ok := place.ResolveLink(f, link, every); rel != want || !ok {
			t.Errorf("ResolveLink(dev/notes/p, %q): %q, %v; want %q", link, rel, ok, want)
		}
	}
}

// Under OneStore a wikilink resolves as mdtext.LinkSlug resolved it, from
// the top, whatever page it is on, and a writer writes the rel, "/"-led
// where the link it replaces was (pages/repointlinks.go before 6b).
func TestOneStoreWikilinksAnswerAsLinkSlug(t *testing.T) {
	t.Parallel()
	sources := []string{"", "p", "a/b/p", "spaces/dev/notes/p", "spaces/~/alice/x", "../a/p", "/p", "Meeting Notes/x"}
	pages := []string{"", "x", "/x", "idea", "Idea", "Meeting Notes", "/Meeting Notes", "spaces/~/Alice/x", "~/alice/x", "a/../b", "%%", " x ",
		"Spaces/Dev/Idea", "/spaces/dev/x", "a_b", "über", "a/b/", " /x"}
	rels := []string{"", "x", "a/x", "../x", "/x", "Meeting Notes", "a//x", "./x"}
	for _, source := range sources {
		f, ok := place.FromPage(place.OneStore, source)
		if !ok {
			t.Fatalf("FromPage(OneStore, %q) not ok", source)
		}
		for _, page := range pages {
			for _, isPage := range []func(string) bool{
				func(string) bool { return false }, func(string) bool { return true }, func(r string) bool { return r == page },
			} {
				want := mdtext.LinkSlug(page, isPage)
				if rel, ok := place.ResolveLink(f, page, isPage); rel != want || ok != (want != "") {
					t.Errorf("ResolveLink(OneStore %q, %q): %q, %v; was %q", source, page, rel, ok, want)
				}
			}
			for _, rel := range rels {
				want := rel
				if mdtext.TopLink(page) {
					want = "/" + rel
				}
				if got := place.LinkFor(f, page, rel); got != want {
					t.Errorf("LinkFor(OneStore %q, %q, %q): %q; was %q", source, page, rel, got, want)
				}
			}
		}
	}
}

// A From says the layout it resolves under, so its callers ask no other.
func TestFromSaysItsLayout(t *testing.T) {
	t.Parallel()
	dev, _ := place.FromPage(place.SpaceStores, "dev/p")
	for f, want := range map[place.From]place.StoreLayout{dev: place.SpaceStores, place.FromNowhere(place.SpaceStores): place.SpaceStores,
		place.FromSpace(place.OneStore, ""): place.OneStore, place.FromNowhere(place.OneStore): place.OneStore} {
		if f.Layout() != want {
			t.Errorf("%+v: %v, want %v", f, f.Layout(), want)
		}
	}
}

// Only ~/<user>/ at the end is a user's folder: no folder in it, no text
// that is no name, and nothing after its slash.
func TestEndsInUserFolder(t *testing.T) {
	for text, want := range map[string]bool{
		"~/alice/": true, "https://wiki/~/a-b1/": true, "see ~/alice/": true,
		"": false, "/": false, "~/": false, "~//": false, "~/alice": false, "~/alice/notes/": false, "~/the alice/": false, "alice/": false,
	} {
		if got := place.EndsInUserFolder(text); got != want {
			t.Errorf("%q: %v", text, got)
		}
	}
}
