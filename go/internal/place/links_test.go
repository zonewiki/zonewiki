package place_test

import (
	_ "embed"
	"encoding/json"
	"slices"
	"testing"
	"zonewiki/internal/place"
	"zonewiki/internal/taskmodel"
)

// linksTableJSON: how links resolve and are written, a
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
	From    linksTableFrom `json:"from"`
	Link    string         `json:"link"`
	Href    string         `json:"href"`
	Written string         `json:"written"`
	Form    string         `json:"form"`
	Pages   []string       `json:"pages"`
	Spaces  linksTableWant `json:"spaces"`
}

type linksTable struct {
	Links   []linksTableRow `json:"links"`
	Hrefs   []linksTableRow `json:"hrefs"`
	LinkFor []linksTableRow `json:"linkFor"`
	HrefFor []linksTableRow `json:"hrefFor"`
	Refuses []linksTableRow `json:"refuses"`
}

var linksTableForms = map[string]place.HrefForm{"md": place.RelMd, "bare": place.RelBare, "abs": place.Abs}

// linksTableMakeFrom: the row's from, made as the code makes one
// (From{} where the row gives none).
func linksTableMakeFrom(f linksTableFrom) place.From {
	switch {
	case f.Page != nil:
		from, _ := place.FromPage(*f.Page)
		return from
	case f.Space != nil:
		return place.FromSpace(*f.Space)
	case f.Nowhere:
		return place.FromNowhere()
	}
	return place.From{}
}

// The shared table: every row.
func TestLinksTable(t *testing.T) {
	t.Parallel()
	var table linksTable
	if err := json.Unmarshal(linksTableJSON, &table); err != nil {
		t.Fatal(err)
	}
	if len(table.Links) == 0 || len(table.Hrefs) == 0 || len(table.LinkFor) == 0 || len(table.HrefFor) == 0 || len(table.Refuses) == 0 {
		t.Fatalf("a section of the table is empty: %d %d %d %d %d", len(table.Links), len(table.Hrefs), len(table.LinkFor), len(table.HrefFor), len(table.Refuses))
	}
	for _, r := range table.Links {
		w := r.Spaces
		isPage := func(rel string) bool { return slices.Contains(r.Pages, rel) }
		if rel, ok := place.ResolveLink(linksTableMakeFrom(r.From), r.Link, isPage); rel != w.Rel || ok != w.OK {
			t.Errorf("ResolveLink(%+v, %q) pages %q: %q, %v; want %q, %v", r.From, r.Link, r.Pages, rel, ok, w.Rel, w.OK)
		}
	}
	for _, r := range table.Hrefs {
		w := r.Spaces
		rel, form, ok := place.ResolveHref(linksTableMakeFrom(r.From), r.Href)
		if !ok {
			rel, form = "", -1
		}
		want, known := linksTableForms[w.Form]
		if !w.OK {
			want, known = -1, true
		}
		if !known || rel != w.Rel || ok != w.OK || form != want {
			t.Errorf("ResolveHref(%+v, %q): %q, %v, %v; want %+v", r.From, r.Href, rel, form, ok, w)
		}
	}
	for _, r := range table.LinkFor {
		w := r.Spaces
		if got := place.LinkFor(linksTableMakeFrom(r.From), r.Written, w.Rel); got != w.Want {
			t.Errorf("LinkFor(%+v, %q, %q): %q; want %q", r.From, r.Written, w.Rel, got, w.Want)
		}
	}
	for _, r := range table.HrefFor {
		w := r.Spaces
		form, known := linksTableForms[r.Form]
		if got := place.HrefFor(linksTableMakeFrom(r.From), w.Rel, form); !known || got != w.Want {
			t.Errorf("HrefFor(%+v, %q, %s): %q; want %q", r.From, w.Rel, r.Form, got, w.Want)
		}
	}
	for _, r := range table.Refuses {
		w := r.Spaces
		if got := place.RefusesHref(linksTableMakeFrom(r.From), r.Href); got != w.Refused {
			t.Errorf("RefusesHref(%+v, %q): %v; want %v", r.From, r.Href, got, w.Refused)
		}
	}
}

// What LinkFor and HrefFor write resolves back to the rel they wrote it
// for, in every form, with the rel a page (a written name, "Meeting
// Notes", is found only as one).
func TestLinkRoundTrips(t *testing.T) {
	t.Parallel()
	page := func(rel string) place.From {
		f, ok := place.FromPage(rel)
		if !ok {
			t.Fatalf("FromPage(%q) not ok", rel)
		}
		return f
	}
	for _, f := range []place.From{page("dev/p"), page("dev/notes/deep/p"), page("main/x"), page("~/alice/home/a/p"),
		place.FromSpace("~/alice/journal"), place.FromNowhere()} {
		for _, rel := range []string{"dev/idea", "dev/notes/x", "main/idea", "main/a/b/c", "~/alice/home/x", "~/alice/journal/a/b", "dev/Meeting Notes", "main/a_b/c-d"} {
			isPage := func(r string) bool { return r == rel }
			for _, written := range []string{"old", "/old/x"} {
				link := place.LinkFor(f, written, rel)
				if got, ok := place.ResolveLink(f, link, isPage); link == "" || !ok || got != rel {
					t.Errorf("from %+v: LinkFor(%q, %q) is %q, which resolves to %q, %v", f, written, rel, link, got, ok)
				}
			}
			for _, form := range []place.HrefForm{place.RelMd, place.RelBare, place.Abs} {
				href := place.HrefFor(f, rel, form)
				got, gotForm, ok := place.ResolveHref(f, href)
				if href == "" || !ok || got != rel || gotForm != form && gotForm != place.Abs {
					t.Errorf("from %+v: HrefFor(%q, %v) is %q, which resolves to %q, %v, %v", f, rel, form, href, got, gotForm, ok)
				}
			}
		}
	}
}

// A From not made by FromPage, FromSpace or FromNowhere (From{}, a
// field never set) is not ok for any link: nothing resolves from the
// top by default (design-6b H3).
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
	if !place.RefusesHref(zero, "a.md") || !place.RefusesHref(place.FromNowhere(), "a.md") {
		t.Error("a relative href not refused from no space")
	}
	for _, form := range []place.HrefForm{place.RelMd, place.RelBare, place.Abs} {
		if got := place.HrefFor(zero, "dev/a", form); got != "" {
			t.Errorf("HrefFor(From{}, dev/a, %v): %q", form, got)
		}
	}
	for _, rel := range []string{"x", "dev/../p", "dev/a//p", "dev/./p", "dev/a/", "dev/%2e%2e/p", "dev/a%2Eb/p", "dev/a\\b/p"} {
		if f, ok := place.FromPage(rel); ok || f != zero {
			t.Errorf("FromPage(%q), no one's or a name inside the space unclean: %+v, %v", rel, f, ok)
		}
	}
	if place.FromSpace("spaces") != zero {
		t.Error("no space's key made a From")
	}
}

// The candidates in order: the name as written, then its slug, each a rel;
// once where they are one.
func TestLinkCandidatesInOrder(t *testing.T) {
	t.Parallel()
	dev, _ := place.FromPage("dev/p")
	for _, c := range []struct {
		f    place.From
		link string
		want []string
	}{
		{dev, "", nil},
		{dev, "Meeting Notes", []string{"dev/Meeting Notes", "dev/meeting-notes"}},
		{dev, "/Main/Meeting Notes", []string{"main/Meeting Notes", "main/meeting-notes"}},
		{dev, "idea", []string{"dev/idea"}},
		{dev, "../x", []string{"dev/x"}},
		{dev, "/x", nil},
		{place.FromNowhere(), "idea", nil},
	} {
		if got := place.LinkCandidates(c.f, c.link); !slices.Equal(got, c.want) {
			t.Errorf("LinkCandidates(%+v, %q): %q; want %q", c.f, c.link, got, c.want)
		}
	}
}

// The space an owner's tasks are in in a store per space, their text's From:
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
		if ok && place.FromSpace(key) == (place.From{}) {
			t.Errorf("OwnerSpace(%v) is %q, which FromSpace refuses", c.o, key)
		}
		// A task of it is named by that space, and read back as the owner's.
		text, ref := "t", taskmodel.TaskRef{ID: "t"}
		if ok {
			text, ref = "t@"+c.key, taskmodel.TaskRef{ID: "t", Owner: c.o, Copy: true}
		}
		if got := place.TaskRefText("t", c.o); got != text || place.ParseTaskRef(got) != ref {
			t.Errorf("TaskRefText(%v): %q, read back as %v; want %q, %v", c.o, got, place.ParseTaskRef(got), text, ref)
		}
	}
}

// A task named by a space there is none of is no owner's, never the id alone.
func TestATaskOfNoSpaceIsNoOnes(t *testing.T) {
	t.Parallel()
	for _, space := range []string{"", "Dev", "~/alice", "~alice", "../dev", "dev@main"} {
		if ref := place.ParseTaskRef("t@" + space); ref != (taskmodel.TaskRef{ID: "t", Copy: true}) {
			t.Errorf("ParseTaskRef(t@%s): %+v", space, ref)
		}
	}
}

// A task's text resolves from its owner's space (a bare link in it, a ".."
// above it refused), and from nowhere for an owner of no space.
func TestFromOwnerIsTheOwnersSpace(t *testing.T) {
	t.Parallel()
	never := func(string) bool { return false }
	for _, c := range []struct {
		o    taskmodel.Owner
		want string // ResolveLink of "x"; "": not ok
	}{
		{taskmodel.SpaceOwner("dev"), "dev/x"},
		{taskmodel.UserOwner("alice"), "~/alice/home/x"},
		{taskmodel.SharedOwner(), "main/x"},
		{taskmodel.Owner{}, ""},
	} {
		f := place.FromOwner(c.o)
		if rel, ok := place.ResolveLink(f, "x", never); rel != c.want && (ok || c.want != "") {
			t.Errorf("FromOwner(%v): [[x]] is %q, %v; want %q", c.o, rel, ok, c.want)
		}
	}
	if f := place.FromOwner(taskmodel.SpaceOwner("dev")); !place.RefusesHref(f, "../main/x") || place.RefusesHref(f, "y") {
		t.Error(`FromOwner(dev): "../main/x" not refused or "y" refused`)
	}
}

// A wikilink is a name, never a path that climbs: in a store per space its
// ".." names are slugged away and it stays in the from's space (its
// written name, holding them, is no candidate), even where a page of
// the climbed-to rel exists. Decided in round 1 of 6b1's review: only a
// markdown href's ".." climbs, and above the space's top it is refused.
func TestAWikilinkNeverClimbsOutOfItsSpace(t *testing.T) {
	t.Parallel()
	f, _ := place.FromPage("dev/notes/p")
	every := func(string) bool { return true }
	for link, want := range map[string]string{"../x": "dev/x", "../../main/x": "dev/main/x", "./../~/alice/home/x": "dev/alice/home/x", "/dev/../main/x": "dev/main/x"} {
		if rel, ok := place.ResolveLink(f, link, every); rel != want || !ok {
			t.Errorf("ResolveLink(dev/notes/p, %q): %q, %v; want %q", link, rel, ok, want)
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
