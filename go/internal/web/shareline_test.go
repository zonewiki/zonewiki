package web

import (
	"encoding/json"
	"html"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

var (
	shareLineRE   = regexp.MustCompile(`(?s)<span class="page-shared">(.*?)</span>`)
	shareLineText = regexp.MustCompile(`(?s)<textarea id="editor-textarea".*?</textarea>`)
)

// shareLineOf: the share line in body, "" for none.
func shareLineOf(body string) string {
	if m := shareLineRE.FindStringSubmatch(body); m != nil {
		return html.UnescapeString(m[1])
	}
	return ""
}

// Above a page a share link shows, in its view and its editor (a section's
// and a page's not made yet too), whoever is in its space reads until when
// and by whom, a folder's as the folder's; not in the text the editor saves.
// Who isn't in it, a visitor and an admin outside, reads nothing of it, also
// where it can't be told.
func TestTheShareLineIsForThePagesMembers(t *testing.T) {
	t.Parallel()
	wk, do := brokenPastWeb(t)
	wk.Store.Cfg.ShareLinks, wk.Store.Cfg.Public = true, store.PublicEdit
	share := func(target string, days int) string {
		_, until := wikitest.Share(t, wk, "bob", target, days)
		return until.In(wk.Store.Zone()).Format("2 January")
	}
	week := share("zeta/p", 7)
	share("zeta/f/", 7)
	share("main/f/", 7)
	line := func(user, at string) string { return shareLineOf(do(user, "GET", at, nil).Body.String()) }
	page, folder, main := "Shared by link until "+week+", by bob", "The folder zeta/f/ is shared by link until "+week+", by bob", "The folder main/f/ is shared by link until "+week+", by bob"
	for at, want := range map[string]string{"/page/zeta/p": page, "/page/zeta/p?from=uncommitted": page, "/edit/zeta/p": page, "/edit/zeta/p?section=0": page,
		"/page/zeta/f/x": folder, "/edit/zeta/f/x": folder, "/edit/zeta/f/new": folder, "/page/zeta/index": "", "/edit/zeta/new": "",
		"/page/main/f/x": main} {
		if got := line("alice", at); got != want {
			t.Errorf("alice at %s reads %q, want %q", at, got, want)
		}
	}
	if text := shareLineText.FindString(do("alice", "GET", "/edit/zeta/f/x", nil).Body.String()); text == "" || strings.Contains(text, "hared") {
		t.Errorf("the editor's text is %q, want the page's alone", text)
	}
	outside := func(when string) {
		for user, at := range map[string]string{"dana": "/page/zeta/f/x", "": "/page/main/f/x"} {
			for _, at := range []string{at, strings.Replace(at, "/page/", "/edit/", 1)} {
				if rec := do(user, "GET", at, nil); strings.Contains(rec.Body.String(), "page-shared") || strings.Contains(rec.Body.String(), "hared by") {
					t.Errorf("%s: %q at %s is told of the link", when, user, at)
				}
			}
		}
		for _, at := range []string{"/page/main/f/x", "/edit/main/f/x"} {
			if rec := do("", "GET", at, nil); rec.Code != http.StatusOK {
				t.Fatalf("a visitor isn't shown %s: %d", at, rec.Code)
			}
		}
	}
	outside("shared")
	last := share("zeta/f/x", 30)
	if got, want := line("alice", "/page/zeta/f/x"), "Shared by 2 links until "+last+", with the folder zeta/f/"; got != want {
		t.Errorf("two links: %q, want %q", got, want)
	}

	path := wk.Store.StatePath("share-links")
	if err := os.WriteFile(path, []byte("null"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := line("alice", "/page/zeta/f/x"); !strings.Contains(got, "can't be told") || strings.Contains(got, "zeta") {
		t.Errorf("with the links damaged: %q, want that it can't be told", got)
	}
	outside("damaged")
	// The two pages of a new password name share links only where they are on.
	reset, err := wk.Spaces.MakeLink(wk.Store.Settings(), "reset", "alice", "", "dana")
	if err != nil {
		t.Fatal(err)
	}
	for _, on := range []bool{true, false} {
		wk.Store.Cfg.ShareLinks = on
		for user, at := range map[string]string{"alice": "/password", "": "/welcome/" + reset} {
			if rec := do(user, "GET", at, nil); rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "share links") != on {
				t.Errorf("share links on %v: %s answers %d and names them %v", on, at, rec.Code, !on)
			}
		}
	}
	for _, at := range []string{"/page/zeta/f/x", "/edit/zeta/f/x", "/edit/zeta/f/new", "/folder/zeta/f"} {
		if body := strings.ToLower(do("alice", "GET", at, nil).Body.String()); strings.Contains(body, "page-shared") || strings.Contains(body, "share link") || strings.Contains(body, "by link") {
			t.Errorf("with share links off %s has a word of them", at)
		}
	}
}

// Before Import and beside every Restore of a deleted page, whoever is told of
// share links reads that strangers will read what lands in a shared folder,
// or that it can't be told; elsewhere and with share links off there is no
// word of it. Whom it is told is the share line's to ask (ShareSaidTo).
func TestImportAndRestoreSayWhoReadsByLink(t *testing.T) {
	t.Parallel()
	wk, do := brokenPastWeb(t)
	wk.Store.Cfg.ShareLinks = true
	one := "# Gone\n"
	for _, rel := range []string{"zeta/f/gone.md", "main/f/gone.md"} {
		wikitest.LandTexts(t, wk, "bob", "Create", map[string]*string{rel: &one})
		wikitest.LandTexts(t, wk, "bob", "Delete", map[string]*string{rel: nil})
	}
	wikitest.Share(t, wk, "bob", "zeta/f/", 7)
	waiting := func(folder, id string) string {
		wi := wiki.WaitingImport{ID: strings.Repeat(id, 32), User: "alice", Folder: folder, Name: "v", Pages: 1, At: wk.Store.Now()}
		if err := os.MkdirAll(wi.Dir(wk), 0o700); err != nil {
			t.Fatal(err)
		}
		b, err := json.Marshal(wi)
		if err == nil {
			err = os.WriteFile(filepath.Join(wi.Dir(wk), "import.json"), b, 0o600)
		}
		if err != nil {
			t.Fatal(err)
		}
		return "/import?id=" + wi.ID
	}
	inF, beside := waiting("zeta/f/v", "a"), waiting("zeta/v", "b")
	tagged := "---\ntags: [noshare]\n---\n# Hid\n"
	wikitest.LandTexts(t, wk, "bob", "Create", map[string]*string{"zeta/f/hid.md": &tagged})
	wikitest.LandTexts(t, wk, "bob", "Delete", map[string]*string{"zeta/f/hid.md": nil})
	said := func(at string) string {
		rec := do("alice", "GET", at, nil)
		if rec.Code != http.StatusOK {
			t.Fatalf("alice at %s: %d", at, rec.Code)
		}
		return strings.Join(regexp.MustCompile(`(Strangers with a link|Whether strangers)[^<]*`).FindAllString(html.UnescapeString(rec.Body.String()), -1), "|")
	}
	last := map[string]string{} // the version Deleted Pages' line opens
	for _, m := range regexp.MustCompile(`href="(/revision/zeta/f/(gone|hid)/[0-9a-f]+)"`).FindAllStringSubmatch(do("alice", "GET", "/page/_deleted", nil).Body.String(), -1) {
		last[m[2]] = m[1]
	}
	if len(last) != 2 {
		t.Fatalf("Deleted Pages has only %v", last)
	}
	const lands, back = "Strangers with a link read what lands there.", "Strangers with a link read it once it is restored."
	const backUnless = "Strangers with a link read it once it is restored, unless its noshare tag hides it."
	const home, homeUntold = "Strangers with a link read the home page, which gets a line with the import's name.", "Whether strangers read the home page, which gets a line with the import's name, by a share link can't be told now. Ask an admin of this wiki."
	const landsUntold, backUntold = "Whether strangers read this folder by a share link can't be told now. Ask an admin of this wiki.", "Whether strangers will read it by a share link can't be told now. Ask an admin of this wiki."
	check := func(when string, want map[string]string) {
		t.Helper()
		for at, want := range want {
			if got := said(at); got != want {
				t.Errorf("%s: alice at %s reads %q, want %q", when, at, got, want)
			}
		}
	}
	check("shared", map[string]string{inF: lands, beside: "", "/page/_deleted": backUnless + "|" + backUnless, "/page/zeta/f/gone": backUnless, last["gone"]: back, last["hid"]: "", "/page/zeta/gone": "", "/page/main/f/gone": ""})
	wikitest.Share(t, wk, "bob", "zeta/index", 7)
	check("the home page shared", map[string]string{inF: lands + "|" + home, beside: home})
	if err := os.WriteFile(wk.Store.StatePath("share-links"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	check("damaged", map[string]string{inF: landsUntold + "|" + homeUntold, "/page/zeta/f/gone": backUntold, last["gone"]: backUntold, last["hid"]: ""})
	wk.Store.Cfg.ShareLinks = false
	check("off", map[string]string{inF: "", "/page/_deleted": "", "/page/zeta/f/gone": "", last["gone"]: ""})
}

// Renamed into a shared folder of its own space, a page comes back with the
// question in its dialog, and moves with that dialog's yes.
func TestTheRenameDialogAsksOfAShareLink(t *testing.T) {
	t.Parallel()
	wk, do := brokenPastWeb(t)
	wk.Store.Cfg.ShareLinks = true
	_, end := wikitest.Share(t, wk, "bob", "zeta/f/", 7)
	until := end.In(wk.Store.Zone()).Format("2 January")
	form := url.Values{"new_name": {"zeta/f/p"}, "from": {"page"}}
	back := do("bob", "POST", "/rename/zeta/p", form).Header().Get("Location")
	body := html.UnescapeString(do("bob", "GET", back, nil).Body.String())
	if want := "Whoever has the share link to zeta/f/, without an account too, will read “zeta/p” there, until " + until + "."; !strings.Contains(body, want) {
		t.Fatalf("back at %q the dialog doesn't ask %q", back, want)
	}
	yes := regexp.MustCompile(`name="confirmed" value="(zeta/f/p#[0-9a-f]+)"`).FindStringSubmatch(body)
	if yes == nil {
		t.Fatal("the dialog has no yes")
	}
	form.Set("confirmed", yes[1])
	if got := do("bob", "POST", "/rename/zeta/p", form).Header().Get("Location"); got != "/page/zeta/f/p" {
		t.Errorf("with the yes it leads to %q, want the page moved", got)
	}
}
