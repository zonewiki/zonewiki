package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// uploadLinksRenderWiki: alice in dev, with her private space journal.
func uploadLinksRenderWiki(t *testing.T) *wiki.Wiki {
	t.Helper()
	wk := wikitest.New(t, nil)
	wikitest.WithGroups(t, wk, nil, "alice:dev", "bob")
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := wk.Spaces.MakePrivateSpaceOp(ph, access.AsUser("alice"), "journal", "Journal"); err != nil {
			t.Fatal(err)
		}
	})
	return wk
}

// uploadLinksRenderURLRE: the /uploads/ URLs a render's HTML holds.
var uploadLinksRenderURLRE = regexp.MustCompile(`"/uploads/[^"]*"`)

// uploadLinksRenderOnly: html holds want's URL (want "": none at all) and
// no /uploads/ URL but it, so a link from the page never names another
// space's file.
func uploadLinksRenderOnly(t *testing.T, what, html, want string) {
	t.Helper()
	for _, u := range uploadLinksRenderURLRE.FindAllString(html, -1) {
		if u != `"`+want+`"` {
			t.Errorf("%s: renders %s, want only %q:\n%s", what, u, want, html)
		}
	}
	if want != "" && !strings.Contains(html, `"`+want+`"`) {
		t.Errorf("%s: no %q:\n%s", what, want, html)
	}
}

// A relative link or image to an upload renders to its page's own space's
// /uploads/ URL, the place's (PlaceOf of the page's rel), never another's:
// a private space's file from its user's personal space and a folder of
// the page's space named like another space stay as written; a link with
// a ".." above its space (climbs) has no target on SpaceStores, its text
// alone, as noteslinks and render_links have it (Env.Refuses). The wiki's
// guide's links name the main space's uploads, where its files are kept.
func TestUploadLinksRenderFromThePagesOwnSpace(t *testing.T) {
	t.Parallel()
	wk := uploadLinksRenderWiki(t)
	sv, rq := web(wk), &shared.Req{User: access.AsUser("alice")}
	for _, c := range []struct {
		rel, href, want string
		climbs          bool
	}{
		{"main/idea.md", "_assets/a.png", "/uploads/main/a.png", false},
		{"main/recipes/soup.md", "../_assets/My%20Deck.pdf#page=2", "/uploads/main/My%20Deck.pdf#page=2", false},
		{"main/idea.md", "../dev/_assets/a.png", "", true},      // main can't reach dev's uploads
		{"main/idea.md", "spaces/dev/_assets/a.png", "", false}, // main's own folder spaces/dev, not dev
		{"main/idea.md", ".zone/config", "", false},
		{"main/wiki-guide.md", "_assets/a.png", "/uploads/main/a.png", false},
		{"dev/x.md", "_assets/a.png", "/uploads/dev/a.png", false},
		{"dev/sub/x.md", "../_assets/a.png", "/uploads/dev/a.png", false},
		{"dev/x.md", "../_assets/a.png", "", true},
		{"dev/x.md", "../garden/_assets/a.png", "", true},
		{"~/alice/home/notes/x.md", "../_assets/a.png", "/uploads/~alice/a.png", false},
		{"~/alice/home/notes/x.md", "../journal/_assets/a.png", "", false},
		{"~/alice/home/x.md", "journal/_assets/a.png", "", false},
		{"~/alice/journal/x.md", "_assets/a.png", "/uploads/~alice/journal/a.png", false},
		{"~/alice/journal/x.md", "../_assets/a.png", "", true},
		{"~/alice/journal/x.md", "_tasks/files/k3x9/_assets/a.png", "", false},
	} {
		for _, text := range []string{"![i](" + c.href + ")\n", "[l](" + c.href + ")\n", "---\nsources: [\"[s](" + c.href + ")\"]\n---\nText.\n"} {
			html := sv.renderMd(rq, text, RenderOpts{Rel: c.rel})
			uploadLinksRenderOnly(t, c.rel+" "+text, html, c.want)
			switch {
			case c.climbs && strings.Contains(html, `"`+c.href+`"`) && !strings.HasPrefix(text, "!"):
				t.Errorf("%s %q: a link climbing out of its space has a target:\n%s", c.rel, text, html)
			case !c.climbs && c.want == "" && !strings.Contains(html, `"`+c.href+`"`):
				t.Errorf("%s %q: not left as written:\n%s", c.rel, text, html)
			}
		}
	}
}

// The page's Files see the /uploads/ form of a relative upload link.
func TestUploadLinksRenderRecordTheResolvedURL(t *testing.T) {
	t.Parallel()
	wk := uploadLinksRenderWiki(t)
	var links []string
	web(wk).renderMd(&shared.Req{User: access.AsUser("alice")}, "![i](../_assets/a.png)\n", RenderOpts{Rel: "dev/sub/x.md", Links: &links})
	if len(links) != 1 || links[0] != "/uploads/dev/a.png" {
		t.Errorf("Links = %q", links)
	}
}

// Text that is no page's (no Rel: a task's notes and comments, which go
// with the task onto any page showing its list, and the import report)
// leaves every relative link as written: it never resolves against the
// page it is shown on.
func TestUploadLinksRenderNothingWithoutAPage(t *testing.T) {
	t.Parallel()
	wk := uploadLinksRenderWiki(t)
	sv, rq := web(wk), &shared.Req{User: access.AsUser("alice")}
	for _, html := range append(sv.renderNotes(rq, notesFrom6b2c(place.FromOwner(place.SpaceStores, taskmodel.SpaceOwner("dev")), "![i](_assets/a.png)", "[l](../_assets/a.png)"), true),
		sv.renderMd(rq, "![i](_assets/a.png)\n", RenderOpts{Page: "dev/x"})) {
		uploadLinksRenderOnly(t, "no page", html, "")
	}
}

// The page view, the editor's Files, the search's preview and the
// editor's preview (?page=, only a page the asker may see) resolve from
// the page whose text it is, and name no other /uploads/ URL.
func TestUploadLinksRenderAtEveryPageDoor(t *testing.T) {
	t.Parallel()
	wk := uploadLinksRenderWiki(t)
	storetest.GitOn(t, wk.Store, "dev", "~/alice/journal") // a landing names who wrote, which history keeps
	text, file := "# X\n\n![i](_assets/a.png)\n", "an image"
	wikitest.LandTexts(t, wk, "alice", "dev's page", map[string]*string{layouttest.Space("dev", "x.md"): &text})
	wikitest.LandTexts(t, wk, "alice", "journal's page", map[string]*string{layouttest.Private("alice", "journal", "y.md"): &text})
	for _, rel := range []string{layouttest.Uploads(layouttest.Space("dev"), "a.png"), layouttest.Uploads(layouttest.Private("alice", "journal"), "a.png")} {
		wikitest.ByHand(t, wk, rel, &file) // so the Files list them
	}
	h := web(wk).NewHandler()
	for _, c := range []struct{ path, want string }{
		{"/page/" + layouttest.Space("dev", "x"), "/uploads/dev/a.png"},
		{"/edit/" + layouttest.Space("dev", "x"), "/uploads/dev/a.png"},
		{"/api/page-preview/" + layouttest.Space("dev", "x"), "/uploads/dev/a.png"},
		{"/page/" + layouttest.Private("alice", "journal", "y"), "/uploads/~alice/journal/a.png"},
		{"/edit/" + layouttest.Private("alice", "journal", "y"), "/uploads/~alice/journal/a.png"},
		{"/api/page-preview/" + layouttest.Private("alice", "journal", "y"), "/uploads/~alice/journal/a.png"},
	} {
		w := editorChoiceDo(t, wk, h, "alice", "GET", c.path, nil, nil)
		body := w.Body.String()
		if strings.HasPrefix(c.path, "/api/") {
			var got struct{ HTML string }
			if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
				t.Errorf("GET %s: %v", c.path, err)
			}
			body = got.HTML
		}
		if w.Code != http.StatusOK {
			t.Errorf("GET %s: %d", c.path, w.Code)
		}
		uploadLinksRenderOnly(t, "GET "+c.path, body, c.want)
	}
	sv := web(wk)
	for _, c := range []struct{ who, page, want string }{
		{"alice", layouttest.Space("dev", "x"), "/uploads/dev/a.png"},
		{"alice", layouttest.Private("alice", "journal", "y"), "/uploads/~alice/journal/a.png"},
		{"bob", layouttest.Space("dev", "x"), ""}, // not his to see: no page, left as written
		{"alice", "", ""},
	} {
		r := httptest.NewRequest("POST", "/api/preview?page="+c.page, strings.NewReader(text))
		w := httptest.NewRecorder()
		sv.apiPreview(w, withAsker(r, access.AsUser(c.who), ""))
		uploadLinksRenderOnly(t, c.who+" previews "+c.page, w.Body.String(), c.want)
	}
}

// A revision resolves from the rel the page had at that version, never
// the one it has now: a page moved within dev to a folder of its own,
// whose version before is read at its old name and at its new one (from
// dev/sub/x.md, "_assets/a.png" would be no upload of dev's).
func TestUploadLinksRenderARevisionFromItsOldRel(t *testing.T) {
	t.Parallel()
	wikitest.OnDiskOnly(t, "a revision's rel is git's history")
	for _, c := range []struct{ from, to, at, want string }{
		{layouttest.Space("dev", "x.md"), layouttest.Space("dev", "sub/x.md"), "from", "/uploads/dev/a.png"},
		{layouttest.Space("dev", "x.md"), layouttest.Space("dev", "sub/x.md"), "to", "/uploads/dev/a.png"},
	} {
		wk := uploadLinksRenderWiki(t)
		storetest.GitOn(t, wk.Store, "dev")
		text := "# X\n\n![i](_assets/a.png)\n"
		wikitest.LandTexts(t, wk, "alice", "written", map[string]*string{c.from: &text})
		before := wikitest.HeadSHA(t, wk, "dev") // the version in dev's store
		wikitest.LandTexts(t, wk, "alice", "moved", map[string]*string{c.from: nil, c.to: &text})
		name := map[string]string{"from": c.from, "to": c.to}[c.at]
		w := editorChoiceDo(t, wk, web(wk).NewHandler(), "alice", "GET", "/revision/"+strings.TrimSuffix(name, ".md")+"/"+before, nil, nil)
		if w.Code != http.StatusOK {
			t.Fatalf("revision %s of %s: %d", before, name, w.Code)
		}
		uploadLinksRenderOnly(t, "revision of "+name, w.Body.String(), c.want)
	}
}

// A deleted page's version that the history of its name no longer reaches
// (a page renamed onto the name since, then deleted too: Deleted Pages'
// line, DeletedVersion) resolves from the name it was read at.
func TestUploadLinksRenderADeletedPagesRevision(t *testing.T) {
	t.Parallel()
	wikitest.OnDiskOnly(t, "a deleted page's version is git's history")
	wk := uploadLinksRenderWiki(t)
	storetest.GitOn(t, wk.Store, "dev")
	x, y := layouttest.Space("dev", "x.md"), layouttest.Space("dev", "y.md")
	text, other := "# X\n\n![i](_assets/a.png)\n", "# Y\n\nAnother page.\n"
	wikitest.LandTexts(t, wk, "alice", "written", map[string]*string{x: &text})
	wikitest.LandTexts(t, wk, "alice", "deleted", map[string]*string{x: nil})
	deleted := wikitest.HeadSHA(t, wk, "dev")
	wikitest.LandTexts(t, wk, "alice", "y", map[string]*string{y: &other})
	wikitest.LandTexts(t, wk, "alice", "y renamed onto x", map[string]*string{y: nil, x: &other})
	wikitest.LandTexts(t, wk, "alice", "deleted again", map[string]*string{x: nil})
	w := editorChoiceDo(t, wk, web(wk).NewHandler(), "alice", "GET", "/revision/"+strings.TrimSuffix(x, ".md")+"/"+deleted, nil, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("revision %s: %d", deleted, w.Code)
	}
	uploadLinksRenderOnly(t, "deleted page's revision", w.Body.String(), "/uploads/dev/a.png")
}

// A link whose file's name has a "]", a parenthesis that doesn't close or
// a title after it renders as a link where the file is there in a place
// the reader sees, as an address (/spaces/dev/_assets/, OwnUploadRE's) or
// relative; for a reader dev doesn't cover, or a name no file has, it
// stays text (review 6a4 round 2). So does "/dev/_assets/…", dev's folder
// from the data's top, which is no address (served: /uploads/dev/…).
func TestUploadLinksRenderANameWithBracketsWhereItsFileIs(t *testing.T) {
	t.Parallel()
	wk := uploadLinksRenderWiki(t)
	storetest.GitOn(t, wk.Store, "dev") // dev's store made before its files are put there
	for _, n := range []string{"Scan [2] copy.pdf", "x y.pdf"} {
		wikitest.ByHand(t, wk, layouttest.Uploads(layouttest.Space("dev"), n), &n)
	}
	text := "[a](/spaces/dev/_assets/Scan [2] copy.pdf) [c](_assets/x y.pdf (title)) [g](/spaces/dev/_assets/Gone [1].pdf) [r](/dev/_assets/Scan [2] copy.pdf)\n"
	for who, want := range map[string][]string{
		"alice": {`href="/spaces/dev/_assets/Scan%20%5B2%5D%20copy.pdf"`, `href="/uploads/dev/x%20y.pdf"`},
		"bob":   nil,
	} {
		html := web(wk).renderMd(&shared.Req{User: access.AsUser(who)}, text, RenderOpts{Rel: "dev/x.md"})
		for _, w := range want {
			if !strings.Contains(html, w) {
				t.Errorf("%s: no %s:\n%s", who, w, html)
			}
		}
		if n := strings.Count(html, "<a "); n != len(want) {
			t.Errorf("%s: %d links, want %d:\n%s", who, n, len(want), html)
		}
	}
}
