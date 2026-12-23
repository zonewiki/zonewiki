package web

import (
	"html"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/wiki/wikitest"
)

// What Make a space says of its choices.
const (
	spaceTextOnlyMe  = "Private for good. Nobody can ever be added, and admins don't see it. To share something later, you move its pages."
	spaceTextOthers  = "You choose who is in it, now or later. Admins see that it exists."
	spaceTextRemoved = "Those of a removed user can only be deleted."
	spaceTextAlone   = "Only you are in it so far. Admins can see that it exists and can add people. For something private, choose Only me."
)

// spaceTextsPage: /spaces as user reads it, its escapes read.
func spaceTextsPage(t *testing.T, d *linksDoors, user string) string {
	t.Helper()
	w := d.do(user, "GET", "/spaces", nil)
	if w.Code != 200 {
		t.Fatalf("%s's Spaces: %d", user, w.Code)
	}
	return html.UnescapeString(w.Body.String())
}

// Make a space says of each choice what it is for good; in sharing mode,
// which offers With others alone, that one's words alone, none naming the
// choice that isn't there.
func TestMakeASpaceSaysWhatEachChoiceIs(t *testing.T) {
	d := folderMoveJournal(t, map[string]string{"a": "# A\n"})
	page := spaceTextsPage(t, d, "alice")
	for _, text := range []string{spaceTextOnlyMe, spaceTextOthers, spaceTextAlone, "Its name is its address for good"} {
		if !strings.Contains(page, text) {
			t.Errorf("Spaces doesn't say %q", text)
		}
	}
	sharing := http.Header{"Cookie": {gateSession(t, d.wk, "alice").String() + "; zone-sharing=1"}}
	page = html.UnescapeString(gatesDo(t, d.h, "GET", "localhost", "/spaces", sharing, nil).Body.String())
	if !strings.Contains(page, spaceTextOthers) || strings.Contains(page, spaceTextOnlyMe) || strings.Contains(page, "Only me") {
		t.Error("in sharing mode Make a space should say With others' words alone")
	}
}

// Manage… of a private space says how something in it is shared, leading to
// its folder, whose view offers Move folder…, and has no form that shares
// it; that of a made space none that makes it private.
func TestManageOffersNoSpaceTheOtherKind(t *testing.T) {
	d := folderMoveJournal(t, map[string]string{"a": "# A\n"})
	gitDoorSpaceFile(t, d.wk, "dev", "members = alice:owns\n")
	page := spaceTextsPage(t, d, "alice")
	if !strings.Contains(page, `/spaces/dev/end"`) {
		t.Error("Spaces has no Manage… of dev, a made space alice owns")
	}
	for _, want := range []string{`<a href="/folder/~/alice/journal">Journal's pages</a> and choose Move folder….`, "A task list goes with Make shared… in its ⋯ menu."} {
		if !strings.Contains(page, want) {
			t.Errorf("Manage… of the journal doesn't say %q", want)
		}
	}
	for _, gone := range []string{`/share"`, `/make-private"`, "Share…", "Make private…"} {
		if strings.Contains(page, gone) {
			t.Errorf("Spaces still has %q", gone)
		}
	}
	if view := d.do("alice", "GET", "/folder/~/alice/journal", nil); !strings.Contains(view.Body.String(), "Move folder…") {
		t.Errorf("the journal's folder (%d) offers no Move folder…", view.Code)
	}
}

// With no page in the private space its folder's view is a 404, so the
// sentence leads nowhere.
func TestManageLeadsToNoFolderWithoutAPage(t *testing.T) {
	d := folderMoveJournal(t, nil)
	if w := d.do("alice", "GET", "/folder/~/alice/journal", nil); w.Code != 404 {
		t.Fatalf("the empty journal's folder: %d, want 404", w.Code)
	}
	page := spaceTextsPage(t, d, "alice")
	if !strings.Contains(page, "open Journal's pages and choose Move folder….") || strings.Contains(page, "/folder/~/alice/journal") {
		t.Error("Manage… of the journal without a page should say the sentence without its link")
	}
}

// Just made with its file not taken up yet, a private space is said on
// Spaces (privateRoute), to its owner alone.
func TestSpacesSaysAPrivateSpaceWasMade(t *testing.T) {
	d := folderMoveJournal(t, map[string]string{"a": "# A\n"})
	for user, want := range map[string]bool{"alice": true, "bob": false} {
		body := d.do(user, "GET", "/spaces?done=private-made&private=journal", nil).Body.String()
		if strings.Contains(body, "Made the private space Journal.") != want {
			t.Errorf("%s is told that the journal was made: %v, want %v", user, !want, want)
		}
	}
}

// A made space whose people are the user alone says so, by a group of one
// too; one with another in it, by a group as well, names them, and the main
// space and a space of someone else's never say it.
func TestASpaceOfOneSaysOnlyYouSoFar(t *testing.T) {
	d := folderMoveJournal(t, map[string]string{"a": "# A\n"})
	wikitest.WithGroups(t, d.wk, nil, "alice:solo,pair", "bob", "carol:pair")
	for name, members := range map[string]string{"dev": "alice:owns", "ops": "alice:owns, @pair", "shed": "@solo:owns", "hers": "carol:owns"} {
		gitDoorSpaceFile(t, d.wk, name, "members = "+members+"\n")
	}
	page := spaceTextsPage(t, d, "alice")
	for name, want := range map[string]bool{"dev": true, "ops": false, "shed": true, "main": false} {
		_, row, found := strings.Cut(page, `<li data-space="`+name+`">`)
		row, _, _ = strings.Cut(row, "<details")
		if !found || strings.Contains(row, "only you so far") != want {
			t.Errorf("%s (listed: %v) says only you so far: %v, want %v: %s", name, found, !want, want, row)
		}
	}
	if strings.Contains(page, `data-space="hers"`) {
		t.Error("carol's space is on alice's Spaces")
	}
}

// A space whose file says ended = private is closed for good: its row says
// so, with Delete for good…, no Reopen… and no way into its past; its name stays taken.
func TestASpaceClosedForGoodSaysSoAndLeadsNowhere(t *testing.T) {
	d := folderMoveJournal(t, map[string]string{"a": "# A\n"})
	gitDoorSpaceFile(t, d.wk, "dev", "title = Dev\nmembers = alice:owns\nended = private\n")
	_, closed, _ := strings.Cut(spaceTextsPage(t, d, "alice"), `<h2 id="closed-spaces">`)
	_, row, found := strings.Cut(closed, `<li data-space="dev">`)
	row, _, _ = strings.Cut(row, "</li>")
	if !found || !strings.Contains(row, "closed for good") || strings.Contains(row, "<a ") || strings.Contains(row, "Reopen…") || !strings.Contains(row, "Delete for good…") {
		t.Errorf("the closed space's row (there: %v): %s", found, row)
	}
	if w := d.do("alice", "POST", "/spaces/dev/restore", url.Values{}); w.Code != 409 && w.Code != 403 {
		t.Errorf("reopening it: %d, want refused", w.Code)
	}
	if w := d.do("alice", "POST", "/spaces", url.Values{"for": {"others"}, "name": {"dev"}}); w.Code != 409 {
		t.Errorf("a new space of its name: %d, want 409", w.Code)
	}
}

// A private space's file as the {space} or the {user} of another route of
// Delete for good is no space; by its own route it is asked about. So is a
// removed user's home.
func TestDeleteForGoodTakesAPrivateSpaceByItsOwnRouteAlone(t *testing.T) {
	d := folderMoveJournal(t, map[string]string{"a": "# A\n"})
	gitDoorSpaceFile(t, d.wk, "~alice/journal", "title = Journal\nended = yes\n")
	mine := "# Mine\n"
	wikitest.LandTexts(t, d.wk, "alice", "Create", map[string]*string{"~/alice/home/mine.md": &mine})
	asks := func(user string, routes map[string]int) {
		t.Helper()
		for target, want := range routes {
			if w := d.do(user, "POST", target, url.Values{}); w.Code != want {
				t.Errorf("%s by %s: %d, want %d", target, user, w.Code, want)
			}
		}
	}
	if page := spaceTextsPage(t, d, "alice"); strings.Contains(page, spaceTextRemoved) { // the file taken up
		t.Error("Closed speaks of a removed user where there is none")
	}
	asks("alice", map[string]int{
		"/spaces/private/alice/journal/delete":   200,
		"/spaces/~alice%2Fjournal/delete":        404,
		"/spaces/private/alice%2Fjournal/delete": 404,
	})
	users := d.wk.Store.Settings().Users
	delete(users, "alice")
	users["bob"].Role = people.RoleAdmin
	if page := spaceTextsPage(t, d, "bob"); !strings.Contains(page, spaceTextRemoved) {
		t.Error("Closed doesn't say what goes for a removed user's")
	}
	asks("bob", map[string]int{
		"/spaces/private/alice/delete": 200,
		"/spaces/~alice/delete":        404,
		"/spaces/%7Ealice/delete":      404,
	})
}
