package web

import (
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"zonewiki/internal/modetest"
	"zonewiki/internal/people"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/wiki/wikitest"
)

// What New space says of its choices.
const (
	spaceTextOnlyMe  = "Private for good: nobody can be added, and admins don't see it."
	spaceTextOthers  = "Admins see that it exists and can add people."
	spaceTextRemoved = "Those of a removed user can only be deleted."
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

// New space says of each choice what it is for good; in sharing mode,
// which offers With others alone, that one's words alone, none naming the
// choice that isn't there.
func TestMakeASpaceSaysWhatEachChoiceIs(t *testing.T) {
	t.Parallel()
	d := folderMoveJournal(t, map[string]string{"a": "# A\n"})
	page := spaceTextsPage(t, d, "alice")
	for _, text := range []string{spaceTextOnlyMe, spaceTextOthers, "Name, its address for good"} {
		if !strings.Contains(page, text) {
			t.Errorf("Spaces doesn't say %q", text)
		}
	}
	sharing := http.Header{"Cookie": {gateSession(t, d.wk, "alice").String() + "; zone-sharing=1"}}
	page = html.UnescapeString(gatesDo(t, d.h, "GET", "localhost", "/spaces", sharing, nil).Body.String())
	if !strings.Contains(page, spaceTextOthers) || strings.Contains(page, spaceTextOnlyMe) || strings.Contains(page, "Only me") {
		t.Error("in sharing mode New space should say With others' words alone")
	}
}

// Manage… of a private space says how something in it is shared, leading to
// its folder, whose view offers Move folder…, and has no form that shares
// it; that of a made space none that makes it private.
func TestManageOffersNoSpaceTheOtherKind(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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

// spaceRowTexts: the words of a space's row on page, as one reads them
// folded, and what unfolds in it (Manage…, Leave…, the number of people).
func spaceRowTexts(t *testing.T, page, name string) (row, unfolds string) {
	t.Helper()
	_, li, found := strings.Cut(page, `<li data-space="`+name+`">`)
	li, _, ended := strings.Cut(li, "\n  </li>")
	if !found || !ended {
		t.Fatalf("no row of %s", name)
	}
	words := func(s string) string {
		s = strings.Join(strings.Fields(regexp.MustCompile(`<[^>]*>`).ReplaceAllString(s, " ")), " ")
		return strings.ReplaceAll(s, " ,", ",")
	}
	folded := regexp.MustCompile(`(?s)</summary>.*?</details>`)
	return words(folded.ReplaceAllString(li, "")), words(strings.Join(folded.FindAllString(li, -1), " "))
}

// A row is short, for everyone alike; what it said before unfolds in it:
// the people for all who are in the space or manage it, the member list for
// a plain member, whose row has no Manage…, the count of pages for an admin
// alone. Someone outside the space reads none of it.
func TestASpacesRowIsShortAndUnfoldsWhoIsInIt(t *testing.T) {
	t.Parallel()
	d := folderMoveJournal(t, map[string]string{"a": "# A\n"})
	wikitest.WithGroups(t, d.wk, nil, "alice", "bob", "carol", "dana")
	d.wk.Store.Settings().Users["dana"].Role = people.RoleAdmin
	gitDoorSpaceFile(t, d.wk, "dev", "title = The shed\nmembers = alice:owns, bob:reads\n")
	for _, c := range []struct{ who, row, unfolds, never string }{
		{"alice", "The shed 2 people · you own it Manage…", "alice, bob · address: dev", "page"},
		{"bob", "The shed 2 people · you read in it Leave…", "alice, bob · member list: alice:owns, bob:reads · address: dev", "page"},
		{"dana", "The shed 2 people Manage…", "alice, bob · 1 page · address: dev", "member list:"},
	} {
		row, unfolds := spaceRowTexts(t, spaceTextsPage(t, d, c.who), "dev")
		if strings.TrimSpace(strings.TrimPrefix(row, "👥")) != c.row {
			t.Errorf("%s's row: %q, want %q", c.who, row, c.row)
		}
		facts, _, _ := strings.Cut(unfolds, " Leave")
		if !strings.HasPrefix(facts, c.unfolds) || strings.Contains(facts, " "+c.never) {
			t.Errorf("%s's row unfolds %q, want it to begin %q, without %q", c.who, facts, c.unfolds, c.never)
		}
	}
	if page := spaceTextsPage(t, d, "carol"); strings.Contains(page, "The shed") || strings.Contains(page, `"dev"`) {
		t.Error("carol, outside dev, reads of it")
	}
}

// That a space is listed is in its row, for its owner, a member and an
// admin outside it alike; where listing is off no row says it.
func TestAListedSpacesRowSaysSo(t *testing.T) {
	t.Parallel()
	d := folderMoveJournal(t, map[string]string{"a": "# A\n"})
	wikitest.WithGroups(t, d.wk, nil, "alice", "bob", "dana")
	d.wk.Store.Settings().Users["dana"].Role = people.RoleAdmin
	gitDoorSpaceFile(t, d.wk, "dev", "members = alice:owns, bob:reads\nlisted = yes\n")
	gitDoorSpaceFile(t, d.wk, "ops", "members = alice:owns, bob:reads\n")
	for _, on := range []bool{true, false} {
		d.wk.Store.Settings().ListedSpaces = on
		for who, says := range map[string]string{"alice": "you own it", "bob": "you read in it", "dana": "2 people"} {
			page := spaceTextsPage(t, d, who)
			if row, _ := spaceRowTexts(t, page, "dev"); !strings.Contains(row, says) || strings.Contains(row, says+" · listed") != on {
				t.Errorf("listing on: %v, %s's row of a listed space: %q", on, who, row)
			}
			if row, _ := spaceRowTexts(t, page, "ops"); strings.Contains(row, "listed") {
				t.Errorf("%s's row of a space not listed: %q", who, row)
			}
		}
	}
}

// A new space refused is said on the page also where the asker may make
// none any more, so that there is no form to say it in.
func TestARefusedSpaceIsSaidWithoutItsForm(t *testing.T) {
	t.Parallel()
	wk, _ := wikitest.ConfigWiki(t, "[user alice]\npassword = "+people.HashPassword("p")+"\nrole = viewer\n")
	w := httptest.NewRecorder()
	web(wk).showSpaces(w, withUser(httptest.NewRequest("POST", "/spaces", nil), "alice"), http.StatusForbidden, "", "not made", nil)
	page := w.Body.String()
	if strings.Contains(page, "settings-new") || strings.Count(page, `role="alert">not made<`) != 1 {
		t.Errorf("a viewer's page says the refusal %d times", strings.Count(page, "not made"))
	}
}

// More people than are named stay a number where they unfold too.
func TestMoreThanEightPeopleAreNotNamed(t *testing.T) {
	t.Parallel()
	d := folderMoveJournal(t, map[string]string{"a": "# A\n"})
	names := strings.Fields("alice bob u1 u2 u3 u4 u5 u6 u7")
	wikitest.WithGroups(t, d.wk, nil, names...)
	gitDoorSpaceFile(t, d.wk, "dev", "members = alice:owns, everyone:reads\n")
	for _, who := range []string{"alice", "bob"} {
		row, unfolds := spaceRowTexts(t, spaceTextsPage(t, d, who), "dev")
		if !strings.Contains(row, "9 people") || strings.Contains(unfolds, "u1") {
			t.Errorf("%s's row of nine: %q, unfolding %q", who, row, unfolds)
		}
	}
}

// What is wrong with a space is in the row itself, nothing to open first,
// for a plain member as for who manages it.
func TestASpacesWarningsStayInItsRow(t *testing.T) {
	t.Parallel()
	d := folderMoveJournal(t, map[string]string{"a": "# A\n"})
	wikitest.WithGroups(t, d.wk, nil, "alice", "bob", "dana")
	d.wk.Store.Settings().Users["dana"].Role = people.RoleAdmin
	gitDoorSpaceFile(t, d.wk, "dev", "members = bob:writes, ghost:owns\n")
	for _, who := range []string{"bob", "dana"} {
		row, _ := spaceRowTexts(t, spaceTextsPage(t, d, who), "dev")
		for _, want := range []string{"without an owner", "naming no one: ghost"} {
			if !strings.Contains(row, want) {
				t.Errorf("%s's row doesn't say %q: %q", who, want, row)
			}
		}
	}
}

// Two spaces of one title, in any case, have their names beside it, a
// private one as well; one alone of its title has it where it unfolds.
func TestSpacesOfOneTitleShowTheirNames(t *testing.T) {
	t.Parallel()
	d := folderMoveJournal(t, map[string]string{"a": "# A\n"})
	gitDoorSpaceFile(t, d.wk, "dev", "title = JOURNAL\nmembers = alice:owns\n")
	gitDoorSpaceFile(t, d.wk, "ops", "title = Ops room\nmembers = alice:owns\n")
	page := spaceTextsPage(t, d, "alice")
	for name, want := range map[string]bool{"dev": true, "ops": false} {
		if row, _ := spaceRowTexts(t, page, name); strings.Contains(row, "("+name+")") != want {
			t.Errorf("%s's row shows its name: %v, want %v: %q", name, !want, want, row)
		}
	}
	if !strings.Contains(page, `Journal</a> <span class="user-you">(journal)</span>`) {
		t.Error("the private Journal's name isn't beside its title")
	}
}

// A title that is refused, here for its lock, stays in its field, in
// Manage… left open, with the reason above; the space keeps the one it had.
// Another space's field has its own.
func TestARefusedTitleStaysInItsField(t *testing.T) {
	t.Parallel()
	d := folderMoveJournal(t, map[string]string{"a": "# A\n"})
	gitDoorSpaceFile(t, d.wk, "dev", "title = Developers\nmembers = alice:owns\n")
	gitDoorSpaceFile(t, d.wk, "ops", "title = Operations\nmembers = alice:owns\n")
	const typed = "\U0001F512 Team"
	w := d.do("alice", "POST", "/spaces/dev/title", url.Values{"title": {typed}})
	page := html.UnescapeString(w.Body.String())
	if w.Code != 400 || !strings.Contains(page, "can't contain a lock sign") {
		t.Errorf("refused: %d", w.Code)
	}
	row := func(name string) string {
		_, rest, _ := strings.Cut(page, `data-space="`+name+`"`)
		got, _, _ := strings.Cut(rest, "\n  </li>")
		return got
	}
	if dev := row("dev"); !strings.Contains(dev, `name="title" value="`+typed+`"`) || !strings.Contains(dev, `space-manage" open>`) || !strings.Contains(dev, "Developers") {
		t.Errorf("dev's row: %s", dev)
	}
	if ops := row("ops"); !strings.Contains(ops, `name="title" value="Operations"`) || strings.Contains(ops, `space-manage" open>`) {
		t.Errorf("ops' row: %s", ops)
	}
	w = d.do("alice", "POST", "/spaces", url.Values{"name": {"shed"}, "title": {typed}})
	if page = html.UnescapeString(w.Body.String()); w.Code != 400 || !strings.Contains(page, `name="title" value="`+typed+`"`) {
		t.Errorf("New space refused: %d", w.Code)
	}
}

// Why a change of a space is refused is told without the server's path to
// the file that can't be read, which the log has: the settings file's here,
// asked whom an entry names, told to an admin.
func TestSpacesSaysAnUnreadableFileWithoutThePath(t *testing.T) {
	wk := wikitest.New(t, nil)
	wikitest.WithGroups(t, wk, nil, "alice:dev", "bob")
	wk.Store.Settings().Users["alice"].Role = people.RoleAdmin
	d := &linksDoors{t: t, wk: wk, h: web(wk).NewHandler()}
	config := wk.Store.StatePath("config")
	if err := os.WriteFile(config, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	modetest.Unreadable(t, config)
	var w *httptest.ResponseRecorder
	log := plaintest.StderrOf(t, func() {
		w = d.do("alice", "POST", "/spaces", url.Values{"name": {"shed"}, "title": {"Shed"}, "members": {"alice:owns, bob:writes"}, "who": {"others"}})
	})
	page := html.UnescapeString(w.Body.String())
	if w.Code != http.StatusConflict || !strings.Contains(page, ".zone/config") || !strings.Contains(page, "permission denied") || strings.Contains(page, wk.Store.Cfg.Data) {
		at := strings.Index(page, "permission denied")
		t.Errorf("answered %d: %q", w.Code, page[max(0, at-200):max(0, at)])
	}
	if !strings.Contains(log, config) {
		t.Errorf("the log says %q", log)
	}
}
