package web

import (
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki/wikitest"
)

var (
	folderMoveChosenRE  = regexp.MustCompile(`<option value="([^"]*)" selected>`)
	folderMovePathRE    = regexp.MustCompile(`id="folder-move-path" value="([^"]*)"`)
	folderMoveConfirmRE = regexp.MustCompile(`name="confirmed" value="([^"]*)"`)
)

// folderMoveForm: the Move folder… dialog's form at where (a folder view)
// as alice's browser would send it: the space selected (the test fails
// where none is: a browser then sends the first), the path and the yes.
func folderMoveForm(d *linksDoors, where string) url.Values {
	d.t.Helper()
	body := d.do("alice", "GET", where, nil).Body.String()
	form := url.Values{}
	for field, re := range map[string]*regexp.Regexp{"space": folderMoveChosenRE, "path": folderMovePathRE, "confirmed": folderMoveConfirmRE} {
		if m := re.FindStringSubmatch(body); m != nil {
			form.Set(field, html.UnescapeString(m[1]))
		} else if field != "confirmed" {
			d.t.Fatalf("the dialog at %s has no %s: %.300s", where, field, body)
		}
	}
	return form
}

// A folder moved to a space's top (an empty path) comes back with its
// question about that space, and the form as the dialog then holds it,
// answered with Yes, moves the pages there and nowhere else.
func TestFolderMoveYesMovesToTheSpaceAskedAbout(t *testing.T) {
	d := linksDoorsWiki(t, place.SpaceStores, map[string]string{"dev/f/c": "# C\n"})
	storetest.GitOn(t, d.wk.Store)
	post := "/move-folder/" + d.rel("dev", "f")
	back := d.do("alice", "POST", post, url.Values{"space": {"ops"}, "path": {""}}).Header().Get("Location")
	if want := "/folder/" + d.rel("dev", "f") + "?move_to=ops"; back != want {
		t.Fatalf("the move to ops's top goes to %q, want asked at %s", back, want)
	}
	form := folderMoveForm(d, back)
	if form.Get("space") != "ops" || form.Get("path") != "" || !strings.HasPrefix(form.Get("confirmed"), "ops#") {
		t.Fatalf("the dialog holds %v, want the space ops, no path and the yes to it", form)
	}
	if w := d.do("alice", "POST", post, form); w.Code != http.StatusFound || w.Header().Get("Location") != "/folder/ops" {
		t.Errorf("the dialog's Yes goes to %d %q, want ops's folder", w.Code, w.Header().Get("Location"))
	}
	linksDoorsTexts(d, map[string]string{"ops/c": "# C\n", "dev/f/c": "", "main/c": "", "main/ops/c": ""})
}

// A yes to a move to one space moves nothing to another, nor to another
// path in the same one: the door asks again, about the new target.
func TestFolderMoveYesCountsForNoOtherTarget(t *testing.T) {
	d := linksDoorsWiki(t, place.SpaceStores, map[string]string{"dev/f/c": "# C\n"})
	storetest.GitOn(t, d.wk.Store)
	from := d.rel("dev", "f")
	yes := folderMoveForm(d, "/folder/"+from+"?move_to=ops").Get("confirmed")
	if yes == "" {
		t.Fatal("the move to ops's top asks nothing")
	}
	files := wikitest.DoorsFiles(t, d.wk)
	for _, c := range []struct{ space, path, asked string }{{"main", "ops", "main/ops"}, {"main", "f", "main/f"}, {"ops", "f", "ops/f"}} {
		w := d.do("alice", "POST", "/move-folder/"+from, url.Values{"space": {c.space}, "path": {c.path}, "confirmed": {yes}})
		if want := "/folder/" + from + "?move_to=" + quote(c.asked); w.Header().Get("Location") != want {
			t.Errorf("ops's yes sent to %s: %d %q, want asked again at %s", c.asked, w.Code, w.Header().Get("Location"), want)
		}
	}
	if changed, _ := spacedDoorsChanged(d.wk.Store.Cfg.Data, files, wikitest.DoorsFiles(t, d.wk), nil); len(changed) > 0 {
		t.Errorf("a yes to another target changed %v", changed)
	}
}

// folderMoveJournal: linksDoorsWiki with alice's private space journal,
// its pages those of journal, and a history.
func folderMoveJournal(t *testing.T, journal map[string]string) *linksDoors {
	t.Helper()
	pages := map[string]string{"dev/x": "# X\n"}
	for inner, text := range journal {
		pages["~/alice/journal/"+inner] = text
	}
	d := &linksDoors{t: t, l: place.SpaceStores, wk: wikitest.New(t, pages)}
	wikitest.OnSpaceStores(t, d.wk, "main", "dev", "ops", "~/alice/home", "~/alice/journal")
	wikitest.WithGroups(t, d.wk, nil, "alice:dev,ops", "bob", "carol:ops")
	wikitest.Set(t, &people.ReloadEvery, 0) // the spaces' files taken up at the next request
	gitDoorSpaceFile(t, d.wk, "~alice/journal", "title = Journal\n")
	storetest.GitOn(t, d.wk.Store)
	d.h = web(d.wk).NewHandler()
	return d
}

// The folder view of alice's own private space offers to move all of it:
// to the spaces she writes in but itself, her personal space chosen, whom
// no one new sees, under the space's name.
func TestFolderMoveOffersOnesOwnPrivateSpaceWhole(t *testing.T) {
	d := folderMoveJournal(t, map[string]string{"a": "# A\n"})
	const at = "/folder/~/alice/journal"
	if form := folderMoveForm(d, at); form.Get("space") != "~/alice/home" || form.Get("path") != "journal" {
		t.Errorf("the dialog opens with %v, want her personal space and the path journal", form)
	}
	body := d.do("alice", "GET", at, nil).Body.String()
	if !strings.Contains(body, `<option value="dev">`) || strings.Contains(body, `<option value="~/alice/journal"`) {
		t.Errorf("the dialog's spaces: want dev, not the space itself: %.300s", body)
	}
}

// folderMoveWhole: alice's move of all her journal to the top of the
// space to, asked and answered by the form her dialog holds; where the
// door goes on to.
func folderMoveWhole(d *linksDoors, to string) string {
	d.t.Helper()
	const post = "/move-folder/~/alice/journal"
	form := folderMoveForm(d, d.do("alice", "POST", post, url.Values{"space": {to}, "path": {""}}).Header().Get("Location"))
	return d.do("alice", "POST", post, form).Header().Get("Location")
}

// folderMoveStill, folderMoveHomeToo: the words of a space emptied, and of
// its home left in it.
const folderMoveStill, folderMoveHomeToo = "The private space the pages came from is still there", "its home page as Zonewiki wrote it"

// Once all of alice's private space moved to ops, the view the door goes
// on to says to her that the space is still there, with what stayed in
// it, its untouched home named where there is one. Its address says none
// of that, and opened by carol, who is in ops too, for another folder, in
// sharing mode or with a code of one's own it tells nothing.
func TestFolderMoveTellsItsMoverAloneOfTheEmptiedSpace(t *testing.T) {
	for name, home := range map[string]bool{"with its home": true, "without a home": false} {
		t.Run(name, func(t *testing.T) {
			d := folderMoveJournal(t, map[string]string{"a": "# A\n"})
			if home {
				folderMoveMakeHome(d)
			}
			where := folderMoveWhole(d, "ops")
			code, ok := strings.CutPrefix(where, "/folder/ops?said=")
			if !ok || len(code) != 16 {
				t.Fatalf("the move goes on to %q, want ops's folder with a code", where)
			}
			said := func(user, where string) string {
				return html.UnescapeString(d.do(user, "GET", where, nil).Body.String())
			}
			body := said("alice", where)
			for _, want := range []string{folderMoveStill, "its task lists, its history and any file no page shows", "Remove…", `data-said="said"`} {
				if !strings.Contains(body, want) {
					t.Errorf("alice isn't told %q", want)
				}
			}
			if strings.Contains(body, folderMoveHomeToo) != home {
				t.Errorf("the home said to have stayed: %v, want %v", !home, home)
			}
			if body := said("carol", where); !strings.Contains(body, "folder-pages") || strings.Contains(body, folderMoveStill) {
				t.Error("carol, who is in ops, is told of the space the pages came from (or doesn't see them)")
			}
			for _, other := range []string{"/folder/dev?said=" + code, "/folder/ops?said=space", "/folder/ops?said="} {
				if strings.Contains(said("alice", other), folderMoveStill) {
					t.Errorf("said at %s", other)
				}
			}
			cookies := http.Header{"Cookie": {gateSession(t, d.wk, "alice").String() + "; zone-sharing=1"}}
			if body := gatesDo(t, d.h, "GET", "localhost", where, cookies, nil).Body.String(); !strings.Contains(body, "folder-pages") || strings.Contains(body, folderMoveStill) {
				t.Error("said in sharing mode (or the folder isn't shown in it)")
			}
		})
	}
}

// folderMoveMakeHome: the journal's home, made as a first visit makes it.
func folderMoveMakeHome(d *linksDoors) {
	d.t.Helper()
	d.do("alice", "GET", "/folder/dev", nil) // takes up the space's file
	d.wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		if slug, err := d.wk.Pages.EnsurePrivateHome(ph, access.AsUser("alice"), "journal"); err != nil || slug == "" {
			d.t.Fatalf("the space's home: %q, %v", slug, err)
		}
	})
}

// On a SQLite wiki the whole private space moves by the same door: asked
// about dev's top, the dialog's Yes moves its pages there, its home stays,
// and alice alone is told so.
func TestOnSQLiteFolderMoveTakesAPrivateSpaceWhole(t *testing.T) {
	wk := pageReadsOnSQLite(t, map[string]string{"dev/x": "# X\n", "~/alice/journal/a": "# A\n"})
	wikitest.WithGroups(t, wk, nil, "alice:dev", "bob:dev")
	wikitest.Set(t, &people.ReloadEvery, 0)
	gitDoorSpaceFile(t, wk, "~alice/journal", "title = Journal\n")
	d := &linksDoors{t: t, l: place.SpaceStores, wk: wk, h: web(wk).NewHandler()}
	folderMoveMakeHome(d)
	where := folderMoveWhole(d, "dev")
	for slug, want := range map[string]bool{"dev/a": true, "~/alice/journal/a": false, "~/alice/journal/index": true, "main/a": false, "main/dev/a": false} {
		if _, err := wk.Access.PageStore().Stat(t.Context(), slug); (err == nil) != want {
			t.Errorf("%s there: %v, want %v", slug, err == nil, want)
		}
	}
	for who, want := range map[string]bool{"alice": true, "bob": false} {
		if body := html.UnescapeString(d.do(who, "GET", where, nil).Body.String()); strings.Contains(body, folderMoveHomeToo) != want {
			t.Errorf("%s is told of the space at %s: %v, want %v", who, where, !want, want)
		}
	}
}

// A move refused about a space she no longer writes in, or for no folder
// given, comes back saying why, the dialog holding what it opens with: a
// space is chosen, so the browser doesn't send the first, and no yes.
func TestFolderMoveRefusedKeepsASpaceChosen(t *testing.T) {
	d := folderMoveJournal(t, map[string]string{"a": "# A\n", "trips/b": "# B\n"})
	writes := func(ops string) { gitDoorSpaceFile(t, d.wk, "ops", "members = "+ops+"\n") }
	for folder, opens := range map[string]url.Values{
		"~/alice/journal":       {"space": {"~/alice/home"}, "path": {"journal"}},
		"~/alice/journal/trips": {"space": {"~/alice/journal"}, "path": {"trips"}},
	} {
		writes("alice, carol")
		post := "/move-folder/" + folder
		yes := folderMoveForm(d, d.do("alice", "POST", post, url.Values{"space": {"ops"}, "path": {""}}).Header().Get("Location"))
		writes("carol")
		for _, sent := range []url.Values{yes, {"space": {"main"}, "path": {""}}} {
			back := d.do("alice", "POST", post, sent).Header().Get("Location")
			if form := folderMoveForm(d, back); form.Encode() != opens.Encode() {
				t.Errorf("%s sent %v comes back at %s holding %v, want %v and no yes", folder, sent, back, form, opens)
			}
			if body := d.do("alice", "GET", back, nil).Body.String(); !strings.Contains(body, `class="rename-error"`) {
				t.Errorf("%s sent %v: the dialog at %s says no refusal", folder, sent, back)
			}
		}
	}
	linksDoorsTexts(d, map[string]string{"ops/a": "", "main/a": "", "main/ops/a": ""})
}

// A folder that is no space's own goes on with no code.
func TestFolderMoveOfAFolderSaysNoEmptiedSpace(t *testing.T) {
	d := folderMoveJournal(t, map[string]string{"trips/a": "# A\n"})
	w := d.do("alice", "POST", "/move-folder/~/alice/journal/trips", url.Values{"space": {"~/alice/journal"}, "path": {"tours"}})
	if got := w.Header().Get("Location"); got != "/folder/~/alice/journal/tours" {
		t.Errorf("a folder of the space moved goes on to %q", got)
	}
}

// The code follows the old copy's where the move has both to say.
func TestMoveSaidQueryFollowsTheOldCopys(t *testing.T) {
	const old = "?old_copy=left&old_at=a"
	for want, c := range map[string][2]string{"": {"", ""}, "?said=x": {"", "x"}, old: {old, ""}, old + "&said=x": {old, "x"}} {
		if got := withSaid(c[0], c[1]); got != want {
			t.Errorf("withSaid(%q, %q) = %q, want %q", c[0], c[1], got, want)
		}
	}
}

// An address that spells the target otherwise than a space offered (./ops)
// is asked about as ops, but the dialog can't hold it: it keeps what it
// opens with, her personal space, and no yes, which would be to another
// target than the form's.
func TestFolderMoveAskedOfASpelledTargetHoldsNoYes(t *testing.T) {
	d := folderMoveJournal(t, map[string]string{"a": "# A\n"})
	form := folderMoveForm(d, "/folder/~/alice/journal?move_to="+url.QueryEscape("./ops"))
	if want := (url.Values{"space": {"~/alice/home"}, "path": {"journal"}}); form.Encode() != want.Encode() {
		t.Errorf("the dialog asked of ./ops holds %v, want %v and no yes", form, want)
	}
}
