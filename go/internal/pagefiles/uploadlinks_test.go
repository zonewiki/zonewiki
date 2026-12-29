package pagefiles

import (
	"net/url"
	"path"
	"strings"
	"testing"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/place"
	"zonewiki/internal/taskmodel"
)

var (
	uploadLinksAlice   = place.Place{Kind: place.OfUser, Name: "alice"}
	uploadLinksJournal = place.Place{Kind: place.OfUser, Name: "alice", Space: "journal"}
	uploadLinksDev     = place.Place{Kind: place.OfSpace, Name: "dev"}
	uploadLinksGuide   = place.Place{Kind: place.OfGuide}
)

func TestResolveUploadResolves(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		p              place.Place
		pageRel, href  string
		name, wantHref string
	}{
		{place.Everyone(), "main/idea.md", "_assets/a.png", "a.png", ""},
		{place.Everyone(), "main/recipes/soup.md", "../_assets/a.png", "a.png", ""},
		{place.Everyone(), "main/recipes/soup.md", "./../_assets/./a.png?v=2#top", "a.png", "../_assets/a.png"},
		{place.Everyone(), "main/a/b/c.md", "../x/../../_assets/My%20Deck%20(v2).pdf", "My Deck (v2).pdf", "../../_assets/My%20Deck%20%28v2%29.pdf"},
		{uploadLinksGuide, "main/wiki-guide.md", "_assets/a.png", "a.png", ""},
		{uploadLinksGuide, "main/AGENTS.md", "_assets/12%3A30.png", "12:30.png", ""},
		{uploadLinksGuide, "main/AGENTS.md", "_assets/12:30.png", "12:30.png", "_assets/12%3A30.png"},
		{uploadLinksDev, "dev/x.md", "_assets/a.png", "a.png", ""},
		{uploadLinksDev, "dev/recipes/soup.md", "../_assets/a.png", "a.png", ""},
		{uploadLinksAlice, "~/alice/home/x.md", "_assets/a.png", "a.png", ""},
		{uploadLinksAlice, "~/alice/home/notes/x.md", "../_assets/a.png", "a.png", ""},
		{uploadLinksJournal, "~/alice/journal/x.md", "_assets/a.png", "a.png", ""},
		{uploadLinksJournal, "~/alice/journal/2026/x.md", "../_assets/%25.png", "%.png", ""},
	} {
		name, ok := ResolveUploadIn(c.p, c.pageRel, c.href)
		if !ok || name != c.name {
			t.Errorf("ResolveUpload(%v, %q, %q) = %q, %v; want %q", c.p, c.pageRel, c.href, name, ok, c.name)
		}
		want := c.wantHref
		if want == "" {
			want = c.href
		}
		if href, ok := UploadHref(c.p, c.pageRel, c.name); !ok || href != want {
			t.Errorf("UploadHref(%v, %q, %q) = %q, %v; want %q", c.p, c.pageRel, c.name, href, ok, want)
		}
	}
}

func TestResolveUploadRefuses(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		why           string
		p             place.Place
		pageRel, href string
	}{
		{"above the space's folder", uploadLinksDev, "dev/x.md", "../_assets/a.png"},
		{"above and back", uploadLinksDev, "dev/x.md", "../dev/_assets/a.png"},
		{"a folder in another case", uploadLinksDev, "Dev/recipes/soup.md", "../_assets/a.png"},
		{"main's folder in another case", place.Everyone(), "MAIN/x.md", "_assets/a.png"},
		{"above the wiki", place.Everyone(), "main/x.md", "../_assets/a.png"},
		{"above a private space", uploadLinksJournal, "~/alice/journal/x.md", "../_assets/a.png"},
		{"private inside personal", uploadLinksAlice, "~/alice/home/notes/x.md", "../journal/_assets/a.png"},
		{"private inside personal, top", uploadLinksAlice, "~/alice/home/x.md", "journal/_assets/a.png"},
		{"a private space beside the personal one", uploadLinksAlice, "~/alice/home/notes/x.md", "../../journal/_assets/a.png"},
		{"encoded dot dot", uploadLinksDev, "dev/a/x.md", "%2E%2E/_assets/a.png"},
		{"encoded dot dot, small", uploadLinksDev, "dev/a/x.md", "%2e%2e/_assets/a.png"},
		{"encoded dot", uploadLinksDev, "dev/x.md", "%2E/_assets/a.png"},
		{"encoded slash", uploadLinksDev, "dev/x.md", "_assets%2Fa.png"},
		{"encoded slash in the name", uploadLinksDev, "dev/x.md", "_assets/b%2Fa.png"},
		{"backslash", uploadLinksDev, "dev/a/x.md", `..\_assets/a.png`},
		// The render asks with a markdown destination as written (finding 12).
		{"a backslash escape", uploadLinksDev, "dev/x.md", `\_assets/e.png`},
		{"an escaped slash", uploadLinksDev, "dev/x.md", `_assets\/e.png`},
		{"a character reference", uploadLinksDev, "dev/x.md", "&#95;assets/n.png"},
		{"a character reference, main", place.Everyone(), "main/x.md", "&#95;assets/n.png"},
		{"encoded backslash", uploadLinksDev, "dev/a/x.md", "..%5C_assets/a.png"},
		{"scheme", place.Everyone(), "main/x.md", "javascript:_assets/a.png"},
		{"scheme http", place.Everyone(), "main/x.md", "http://example.com/_assets/a.png"},
		{"scheme-like", place.Everyone(), "main/x.md", "1:x/../_assets/a.png"},
		{"leading slash", place.Everyone(), "main/x.md", "/_assets/a.png"},
		{"network path", place.Everyone(), "main/x.md", "//evil/_assets/a.png"},
		{"empty segment", uploadLinksDev, "dev/x.md", "_assets//a.png"},
		{"trailing slash", uploadLinksDev, "dev/x.md", "_assets/a.png/"},
		{"empty", uploadLinksDev, "dev/x.md", ""},
		{"only a query", uploadLinksDev, "dev/x.md", "?_assets/a.png"},
		{"control character", uploadLinksDev, "dev/x.md", "_assets/a\x01.png"},
		{"encoded NUL", uploadLinksDev, "dev/x.md", "_assets/a%00.png"},
		{"encoded line break", uploadLinksDev, "dev/x.md", "_assets/a%0A.png"},
		{"control character in a part walked back", uploadLinksDev, "dev/x.md", "a%7F/../_assets/a.png"},
		{"bad percent", uploadLinksDev, "dev/x.md", "_assets/a%zz.png"},
		{"no UTF-8", uploadLinksDev, "dev/x.md", "_assets/a%FF.png"},
		{".zone", place.Everyone(), "main/x.md", ".zone/_assets/a.png"},
		{".zone itself", place.Everyone(), "main/x.md", ".zone/settings.json"},
		{"a space from a main page", place.Everyone(), "main/x.md", "../dev/_assets/a.png"},
		{"a private space from a main page", place.Everyone(), "main/x.md", "../~/alice/home/_assets/a.png"},
		{"task files", place.Everyone(), "main/x.md", "_tasks/files/t1/_assets/a.png"},
		{"task files in a space", uploadLinksDev, "dev/x.md", "_tasks/files/t1/_assets/a.png"},
		{"a page's subfolder", uploadLinksDev, "dev/a/x.md", "_assets/a.png"},
		{"the uploads' folder", uploadLinksDev, "dev/x.md", "_assets"},
		{"below an upload", uploadLinksDev, "dev/x.md", "_assets/a/b.png"},
		{"dot file", uploadLinksDev, "dev/x.md", "_assets/.git"},
		{"device name", uploadLinksDev, "dev/x.md", "_assets/CON"},
		{"another case of _assets", uploadLinksDev, "dev/x.md", "_Assets/a.png"},
		{"no one's", place.Place{}, "~/carol/home/x.md", "_assets/a.png"},
		{"no one's at the top", place.Place{}, "main/x.md", "_assets/a.png"},
		{"a task's", place.PlaceOfTask("t1", taskmodel.SharedOwner()), "_tasks/files/t1/x.md", "_assets/a.png"},
		{"page outside its place", uploadLinksDev, "kiln/x.md", "_assets/a.png"},
		{"page above its place", uploadLinksJournal, "~/alice/home/x.md", "journal/_assets/a.png"},
		{"main place for a space's page", place.Everyone(), "dev/x.md", "../main/_assets/a.png"},
		{"guide for a space's page", uploadLinksGuide, "dev/x.md", "../main/_assets/a.png"},
		{"unclean page path", uploadLinksDev, "dev/../dev/x.md", "_assets/a.png"},
		{"page path above the wiki", place.Everyone(), "../x.md", "_assets/a.png"},
		{"absolute page path", place.Everyone(), "/x.md", "_assets/a.png"},
		{"empty page path", place.Everyone(), "", "_assets/a.png"},
	} {
		if name, ok := ResolveUploadIn(c.p, c.pageRel, c.href); ok || name != "" {
			t.Errorf("%s: ResolveUpload(%v, %q, %q) = %q, %v; want refused", c.why, c.p, c.pageRel, c.href, name, ok)
		}
	}
}

func TestUploadHrefRefuses(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		p             place.Place
		pageRel, name string
	}{
		{uploadLinksDev, "dev/x.md", ""},
		{uploadLinksDev, "dev/x.md", "a/b.png"},
		{uploadLinksDev, "dev/x.md", ".."},
		{uploadLinksDev, "dev/x.md", ".git"},
		{uploadLinksDev, "dev/x.md", "a\nb.png"},
		{uploadLinksDev, "kiln/x.md", "a.png"},
		{place.Place{}, "~/carol/home/x.md", "a.png"},
		{place.PlaceOfTask("t1", taskmodel.SharedOwner()), "_tasks/files/t1/x.md", "a.png"},
		{place.Everyone(), "dev/x.md", "a.png"},
	} {
		if href, ok := UploadHref(c.p, c.pageRel, c.name); ok || href != "" {
			t.Errorf("UploadHref(%v, %q, %q) = %q, %v; want refused", c.p, c.pageRel, c.name, href, ok)
		}
	}
}

// uploadLinksPages: the pages the fuzz tests link from, each spelled as
// its place's folder is, so the walk's result can be checked against a
// plain path.Join.
var uploadLinksPages = []struct {
	p       place.Place
	pageRel string
}{
	{place.Everyone(), "main/x.md"},
	{place.Everyone(), "main/a/b/x.md"},
	{uploadLinksGuide, "main/AGENTS.md"},
	{uploadLinksDev, "dev/x.md"},
	{uploadLinksDev, "dev/a/b/x.md"},
	{uploadLinksAlice, "~/alice/home/x.md"},
	{uploadLinksAlice, "~/alice/home/notes/x.md"},
	{uploadLinksJournal, "~/alice/journal/x.md"},
	{uploadLinksJournal, "~/alice/journal/2026/x.md"},
	{place.Place{}, "~/carol/home/x.md"},
	{place.PlaceOfTask("t1", taskmodel.SharedOwner()), "_tasks/files/t1/x.md"},
}

// FuzzResolveUpload: whatever resolves is p's own upload: name is one an
// upload can have, the target walked as a plain path from the page's
// folder is UploadRel(p, name) (the main space's for the guide), and
// UploadHref writes a link that reads back as name.
func FuzzResolveUpload(f *testing.F) {
	for _, s := range []string{"_assets/a.png", "../_assets/a.png", "../journal/_assets/a.png", "%2E%2E/_assets/a.png",
		"../../_assets/a%20b.png", "./_assets/a.png?x#y", "x/../_assets/a.png", "_assets/..", ".zone/a", "spaces/dev/_assets/a.png",
		"_tasks/files/t1/_assets/a.png", "_assets/%2e%2e", `_assets\a.png`, "/_assets/a.png", "a:b/_assets/c.png"} {
		for i := range uploadLinksPages {
			f.Add(uint8(i), s)
		}
	}
	f.Fuzz(func(t *testing.T, i uint8, href string) {
		pg := uploadLinksPages[int(i)%len(uploadLinksPages)]
		name, ok := ResolveUploadIn(pg.p, pg.pageRel, href)
		if !ok {
			if name != "" {
				t.Fatalf("refused with a name %q", name)
			}
			return
		}
		up := pg.p
		if up.WikiGuide() {
			up = place.Everyone()
		}
		rel := UploadRel(up, name)
		if !uploadLinkName(name) || strings.Contains(name, "/") || rel == "" {
			t.Fatalf("ResolveUpload(%v, %q, %q) = %q: no upload's name", pg.p, pg.pageRel, href, name)
		}
		if _, rest, _, ok := place.UploadPath(UploadURL(up, name)); !ok || rest != mdtext.PathURL(name)[1:] {
			t.Fatalf("%q: no upload's address", UploadURL(up, name))
		}
		target, _, _ := strings.Cut(href, "?")
		target, _, _ = strings.Cut(target, "#")
		plain, err := url.PathUnescape(target)
		if err != nil || path.Join(path.Dir(pg.pageRel), plain) != rel {
			t.Fatalf("ResolveUpload(%v, %q, %q) = %q, not %q", pg.p, pg.pageRel, href, name, rel)
		}
		back, ok := UploadHref(pg.p, pg.pageRel, name)
		if !ok {
			t.Fatalf("UploadHref(%v, %q, %q) refused", pg.p, pg.pageRel, name)
		}
		if again, ok := ResolveUploadIn(pg.p, pg.pageRel, back); !ok || again != name {
			t.Fatalf("UploadHref %q reads back as %q, %v; want %q", back, again, ok, name)
		}
	})
}

// FuzzUploadHref: a link UploadHref writes reads back as the name, and
// it writes one exactly for a name a link to an upload can spell, on a page of a
// place whose uploads a page may link to.
func FuzzUploadHref(f *testing.F) {
	for _, s := range []string{"a.png", "My Deck (v2).pdf", "12:30.png", "%2E%2E", "a?b#c.png", "..", ".git", "a/b", `a\b`, "", "ä ö.png", "CON"} {
		for i := range uploadLinksPages {
			f.Add(uint8(i), s)
		}
	}
	f.Fuzz(func(t *testing.T, i uint8, name string) {
		pg := uploadLinksPages[int(i)%len(uploadLinksPages)]
		href, ok := UploadHref(pg.p, pg.pageRel, name)
		_, keeps := pg.p.Uploads()
		linkable := keeps && pg.p != place.PlaceOfTask("t1", taskmodel.SharedOwner()) || pg.p.WikiGuide()
		if want := linkable && uploadLinkName(name); ok != want {
			t.Fatalf("UploadHref(%v, %q, %q) = %q, %v; want ok %v", pg.p, pg.pageRel, name, href, ok, want)
		}
		if !ok {
			return
		}
		if again, ok := ResolveUploadIn(pg.p, pg.pageRel, href); !ok || again != name {
			t.Fatalf("UploadHref %q reads back as %q, %v; want %q", href, again, ok, name)
		}
	})
}

func TestUploadAddressURLIsBuiltFromThePlace(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		p          place.Place
		file, want string
	}{
		{place.Everyone(), "a.png", "/uploads/main/a.png"},
		{uploadLinksGuide, "a.png", "/uploads/main/a.png"},
		{uploadLinksDev, "My Deck (v2).pdf", "/uploads/dev/My%20Deck%20%28v2%29.pdf"},
		{uploadLinksAlice, "a.png", "/uploads/~alice/a.png"},
		{uploadLinksJournal, "%.png", "/uploads/~alice/journal/%25.png"},
		{place.PlaceOfTask("k3x9", taskmodel.SpaceOwner("dev")), "a.png", "/uploads/_tasks/k3x9%40dev/a.png"},
		{place.PlaceOfTask("k3x9", taskmodel.PrivateSpaceOwner("alice", "journal")), "a.png", "/uploads/_tasks/k3x9%40~/alice/journal/a.png"},
		{place.Place{}, "a.png", ""},
	} {
		if got := UploadAddressURL(c.p, c.file); got != c.want {
			t.Errorf("UploadAddressURL(%v, %q) = %q; want %q", c.p, c.file, got, c.want)
		}
	}
}
