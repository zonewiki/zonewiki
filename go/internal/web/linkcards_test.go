package web

import (
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// cardGet: the answer of target, and its JSON with its keys, sorted.
func cardGet(t *testing.T, do func(user, method, target string, form url.Values) *httptest.ResponseRecorder, user, target string) (card map[string]any, keys string) {
	t.Helper()
	w := do(user, "GET", target, nil)
	if err := json.Unmarshal(w.Body.Bytes(), &card); w.Code != 200 || err != nil {
		t.Fatalf("%q, %s: %d %.300s", user, target, w.Code, w.Body)
	}
	return card, strings.Join(slices.Sorted(maps.Keys(card)), " ")
}

// cardPages lands pages of the space dev as bob's.
func cardPages(t *testing.T, wk *wiki.Wiki, pages map[string]string) {
	t.Helper()
	texts := map[string]*string{}
	for rel, text := range pages {
		texts["dev/"+rel+".md"] = &text
	}
	wikitest.LandTexts(t, wk, "bob", "Cards", texts)
}

func TestAPagesCard(t *testing.T) {
	t.Parallel()
	wk, do := brokenPastWeb(t)
	cardPages(t, wk, map[string]string{
		"f/plain": "# The plan\n\n- a list\n\nFirst\nwords.\n\n## Beds\n\nSoil.\n\n## Empty\n\n## The plan\n\nIts own.\n",
		"tldr":    "---\ntldr: In   short\n---\n# T\n\nFirst.\n\n## Beds\n\nSoil.\n\n## Empty\n",
		"bare":    "# Bare\n\n- a list\n",
		// The title line takes no id from a section of its name, as on the page.
		"twice": "# Beds\n\nFirst.\n\n## Beds\n\nSoil.\n",
	})
	for _, c := range []struct{ ask, keys, title, section, text string }{
		{"f/plain?card=1", "changed sign text title where", "The plan", "", "First words."},
		{"f/plain?card=1&section=beds", "changed section sign text title where", "The plan", "Beds", "Soil."},
		{"f/plain?card=1&section=empty", "changed section sign title where", "The plan", "Empty", ""},
		{"f/plain?card=1&section=nosuch", "changed sign text title where", "The plan", "", "First words."},
		{"tldr?card=1", "changed sign text title where", "T", "", "In short"},
		{"tldr?card=1&section=beds", "changed section sign text title where", "T", "Beds", "Soil."},
		{"tldr?card=1&section=empty", "changed section sign title where", "T", "Empty", ""},
		{"bare?card=1", "changed sign title where", "Bare", "", ""},
		{"twice?card=1&section=beds", "changed section sign text title where", "Beds", "Beds", "Soil."},
	} {
		card, keys := cardGet(t, do, "bob", "/api/page-preview/dev/"+c.ask)
		section, _ := card["section"].(string)
		text, _ := card["text"].(string)
		if keys != c.keys || card["title"] != c.title || section != c.section || text != c.text {
			t.Errorf("%s: %v", c.ask, card)
		}
	}
	card, _ := cardGet(t, do, "bob", "/api/page-preview/dev/f/plain?card=1")
	var where []string
	for _, w := range card["where"].([]any) {
		where = append(where, w.(string))
	}
	page := do("bob", "GET", "/page/dev/f/plain", nil).Body.String()
	if len(where) != 2 || where[1] != "F" || !strings.Contains(page, where[0]) {
		t.Errorf("where: %q", where)
	}
	if changed, _ := card["changed"].(string); changed == "" || !strings.Contains(page, changed) {
		t.Errorf("changed: %q, which the page doesn't say", changed)
	}
	if _, keys := cardGet(t, do, "bob", "/api/page-preview/dev/f/plain"); keys != "html title" {
		t.Errorf("without card=1: %s", keys)
	}
}

// A page's card has the sign of its space beside where it is, never read out
// of the title: a lock a shared space's title begins with stays text. The
// main space has none. A task's card names a list by its address, whose
// space is a name of Zonewiki's, not a title.
func TestACardsSignIsItsPlaces(t *testing.T) {
	idea := "# Idea\n"
	wk := wikitest.New(t, map[string]string{"main/f/x": idea, "dev/f/x": idea,
		layouttest.Private("bob", "journal", "trips/idea"): idea, layouttest.Own("bob", "idea"): idea})
	gitDoorSpaceFile(t, wk, "dev", "title = 🔒 Team\nmembers = bob:owns, alice:reads\n")
	gitDoorSpaceFile(t, wk, "~bob/journal", "title = 👥 Mine\n")
	wikitest.WithGroups(t, wk, nil, "alice", "bob") // the files taken up
	h := web(wk).NewHandler()
	do := func(user, method, target string, form url.Values) *httptest.ResponseRecorder {
		return gatesDo(t, h, method, "localhost:5000", target, http.Header{"Cookie": {gateSession(t, wk, user).String()}}, form)
	}
	for _, c := range []struct{ user, slug, sign, where string }{
		{"bob", "dev/f/x", "people", "🔒 Team|F"},
		{"alice", "dev/f/x", "people", "🔒 Team|F"},
		{"bob", layouttest.Private("bob", "journal", "trips/idea"), "private", "👥 Mine|Trips"},
		{"bob", layouttest.Own("bob", "idea"), "private", "Private"},
		{"bob", "main/f/x", "", "The main space|F"},
	} {
		card, _ := cardGet(t, do, c.user, "/api/page-preview/"+c.slug+"?card=1")
		var where []string
		for _, w := range card["where"].([]any) {
			where = append(where, w.(string))
		}
		sign, there := card["sign"].(string)
		if sign != c.sign || there != (c.sign != "") || strings.Join(where, "|") != c.where {
			t.Errorf("%s: sign %q in %v, want %q before %s", c.slug, sign, card, c.sign, c.where)
		}
	}
	task := wikitest.NewTask(sharedtest.HoldPages(t, wk.Shared), t, wk, "bob", "Milk", true)
	if card, _ := cardGet(t, do, "bob", "/api/tasks/"+task.ID+"/card"); card["list"] != "private/own" {
		t.Errorf("the task's list: %v", card)
	}
}

func TestCutText(t *testing.T) {
	t.Parallel()
	word := strings.Repeat("ä", 9) + " "
	whole := strings.Repeat(word, 29) + strings.Repeat("ä", 10) // 300 characters
	for name, c := range map[string]struct{ text, want string }{
		"short":                    {" a \n b ", "a b"},
		"300 characters":           {whole, whole},
		"301, cut at a space":      {whole + "ä", strings.TrimSpace(strings.Repeat(word, 29)) + "…"},
		"a space at the 300th":     {strings.Repeat("ä", 299) + " x", strings.Repeat("ä", 299) + "…"},
		"a word of 301 characters": {strings.Repeat("ä", 301), strings.Repeat("ä", 299) + "…"},
		"its last space at half":   {strings.Repeat("ä", 150) + " " + strings.Repeat("ä", 400), strings.Repeat("ä", 150) + "…"},
		"its last space before":    {strings.Repeat("ä", 149) + " " + strings.Repeat("ä", 400), strings.Repeat("ä", 149) + " " + strings.Repeat("ä", 149) + "…"},
	} {
		if got := cutText(c.text); got != c.want || utf8.RuneCountInString(got) > cardTextMax {
			t.Errorf("%s: %q (%d); want %q", name, got, utf8.RuneCountInString(got), c.want)
		}
	}
}

// A page's card says nothing of what its text points to: another user's
// task, a list, a file, an address, an image.
func TestAPagesCardBetraysNothingItsTextPointsTo(t *testing.T) {
	wk, do := brokenPastWeb(t)
	task := wikitest.NewTask(sharedtest.HoldPages(t, wk.Shared), t, wk, "alice", "Surprise party", true)
	refs := "[[task:" + task.ID[:8] + "]] [[tasks: list=zeta/surprise]] "
	cardPages(t, wk, map[string]string{
		"refs": "# Refs\n\n" + refs + "\n\nSee " + refs + "[the file](/uploads/zeta/surprise.pdf), ![surprise](/uploads/zeta/surprise.png)" +
			" ![surprise](https://surprise.example/a.png) at https://host.example/surprise and `[[task:code]]`.\n\n## In " + refs + "it\n\n" + refs + "Yes.\n",
	})
	card, _ := cardGet(t, do, "bob", "/api/page-preview/dev/refs?card=1")
	if card["text"] != "See the file, at host.example and [[task:code]]." {
		t.Errorf("the text: %q", card["text"])
	}
	const section = "&section=in-2-zonetasksplaceholder_2-it"
	if card, _ := cardGet(t, do, "bob", "/api/page-preview/dev/refs?card=1"+section); card["section"] != "In it" || card["text"] != "Yes." {
		t.Errorf("the section: %v", card)
	}
	for _, ask := range []string{"", section} {
		body := strings.ToLower(do("bob", "GET", "/api/page-preview/dev/refs?card=1"+ask, nil).Body.String())
		for _, word := range []string{task.ID[:8], "surprise", "tasks:", "list=", "uploads", "zeta", "placeholder", "\ue002"} {
			if strings.Contains(body, word) {
				t.Errorf("%s: %q in %s", ask, word, body)
			}
		}
	}
}

// Each heading of a drawn page has a card by the id it has there, one that
// holds an embed too, and the card says none of the embed.
func TestAPagesCardKnowsAHeadingByThePagesID(t *testing.T) {
	wk, do := brokenPastWeb(t)
	task := "[[task:" + wikitest.NewTask(sharedtest.HoldPages(t, wk.Shared), t, wk, "bob", "Milk", false).ID[:8] + "]]"
	cardPages(t, wk, map[string]string{"heads": "# Heads\n\nTop.\n\n" +
		"## In " + task + " it\n\nA.\n\n## In " + task + " it\n\nB.\n\n## " + task + "\n\nC.\n\n" +
		"## See [[tasks: list=team]] now\n\nD.\n\n## In it\n\n[[tasks: list=team]]\n\nE.\n\n### In it\n\nF.\n"})
	var got []string
	for _, m := range regexp.MustCompile(`<h[23] id="([^"]+)"`).FindAllStringSubmatch(do("bob", "GET", "/page/dev/heads", nil).Body.String(), -1) {
		card, _ := cardGet(t, do, "bob", "/api/page-preview/dev/heads?card=1&section="+url.QueryEscape(m[1]))
		section, _ := card["section"].(string)
		text, _ := card["text"].(string)
		got = append(got, m[1]+"|"+section+"|"+text)
	}
	want := []string{"in-0-it|In it|A.", "in-1-it|In it|B.", "2||C.", "see-zonetasksplaceholder_0-now|See now|D.", "in-it|In it|E.", "in-it-1|In it|F."}
	if !slices.Equal(got, want) {
		t.Errorf("%q; want %q", got, want)
	}
}

// A page's card is refused where the page is, as a page that isn't there:
// the same answer, byte for byte, to who doesn't see its space and to a
// visitor (sent to sign in).
func TestACardOfAPageNotSeenIsAsOfNone(t *testing.T) {
	t.Parallel()
	_, do := brokenPastWeb(t)
	for _, user := range []string{"alice", "dana", ""} {
		for _, ask := range []string{"?card=1", "?card=1&section=x"} {
			there, none := do(user, "GET", "/api/page-preview/dev/p"+ask, nil), do(user, "GET", "/api/page-preview/dev/nosuch"+ask, nil)
			want := http.StatusNotFound
			if user == "" {
				want = http.StatusFound
			}
			if there.Code != want || nameUnreadAnswer(there) != strings.ReplaceAll(nameUnreadAnswer(none), "nosuch", "p") {
				t.Errorf("%q, %s: %d %s; of no page: %d %s", user, ask, there.Code, there.Body, none.Code, none.Body)
			}
		}
	}
	if card, _ := cardGet(t, do, "bob", "/api/page-preview/dev/p?card=1"); card["text"] != "two" {
		t.Errorf("bob's: %v", card)
	}
}

// In sharing mode no page has a card, one for sharing neither, nor one that
// can't be read: each is answered as a page that isn't there. The search's
// preview of it stays.
func TestNoPageHasACardInSharingMode(t *testing.T) {
	t.Parallel()
	wk, do := brokenPastWeb(t)
	const sharing = "bob, sharing"
	none := nameUnreadAnswer(do(sharing, "GET", "/api/page-preview/dev/nosuch?card=1", nil))
	refused := func(why string) {
		t.Helper()
		for _, ask := range []string{"dev/p?card=1", "dev/p?card=1&section=x", "main/p?card=1"} {
			if w := do(sharing, "GET", "/api/page-preview/"+ask, nil); w.Code != http.StatusNotFound || nameUnreadAnswer(w) != none {
				t.Errorf("%s, %s: %d %s; of no page: %s", why, ask, w.Code, w.Body, none)
			}
		}
	}
	refused("for sharing")
	if _, keys := cardGet(t, do, sharing, "/api/page-preview/dev/p"); keys != "html title" {
		t.Errorf("the search's preview: %s", keys)
	}
	cardGet(t, do, "bob", "/api/page-preview/dev/p?card=1")
	wikitest.Unlisted(t, wk, "dev", "dev/p")
	refused("unreadable")
}

// A card is kept by no browser or proxy, nor is its refusal: the same
// address answers by who asks, and whether in sharing mode.
func TestACardIsNotKept(t *testing.T) {
	wk, do := brokenPastWeb(t)
	task := wikitest.NewTask(sharedtest.HoldPages(t, wk.Shared), t, wk, "bob", "Milk", false)
	for _, target := range []string{"/api/page-preview/dev/p?card=1", "/api/tasks/" + task.ID + "/card"} {
		for user, code := range map[string]int{"bob": http.StatusOK, "bob, sharing": http.StatusNotFound} {
			if w := do(user, "GET", target, nil); w.Code != code || w.Header().Get("Cache-Control") != "no-store" {
				t.Errorf("%s, %s: %d, Cache-Control %q", user, target, w.Code, w.Header().Get("Cache-Control"))
			}
		}
	}
	if w := do("bob", "GET", "/api/page-preview/dev/none?card=1", nil); w.Code != http.StatusNotFound || w.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("no such page: %d, Cache-Control %q", w.Code, w.Header().Get("Cache-Control"))
	}
	if w := do("bob", "GET", "/api/page-preview/dev/p", nil); w.Header().Get("Cache-Control") != "" {
		t.Errorf("the search's preview: Cache-Control %q", w.Header().Get("Cache-Control"))
	}
}

func TestATasksCard(t *testing.T) {
	wk, do := brokenPastWeb(t)
	wikitest.Clock(t, wk, time.Date(2026, 3, 4, 23, 30, 0, 0, time.UTC))
	ph := sharedtest.HoldPages(t, wk.Shared)
	other := wikitest.NewTask(ph, t, wk, "alice", "Surprise party", true)
	task := wikitest.NewTask(ph, t, wk, "bob", "Read *the* [[main/p|plan]]", false, "due_date", "2026-03-09", "start_date", "2026-03-04",
		"description", "- a list\n\nAsk [[task:"+other.ID[:8]+"]] [the shop](/uploads/main/secret.pdf) first.\n\nMore.\n")
	target := "/api/tasks/" + task.ID + "/card"
	card, keys := cardGet(t, do, "alice", target)
	if keys != "closed comments due list start state text title today" {
		t.Errorf("keys: %s", keys)
	}
	day := wk.Tasks.Today().Format("2006-01-02")
	for key, want := range map[string]any{"title": "Read *the* plan", "state": "open", "list": "team", "text": "Ask the shop first.",
		"due": "2026-03-09", "start": "2026-03-04", "closed": "", "today": day, "comments": 0.0} {
		if card[key] != want {
			t.Errorf("%s: %v; want %v", key, card[key], want)
		}
	}
	for _, c := range []struct{ change, state, closed string }{
		{`{"completed": true}`, "done", day}, {`{"completed": false}`, "open", ""}, {`{"wont_do": true}`, "wontdo", day},
	} {
		req := httptest.NewRequest("PUT", "/api/tasks/"+task.ID, strings.NewReader(c.change))
		req.Host = "localhost:5000"
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(gateSession(t, wk, "bob"))
		w := httptest.NewRecorder()
		web(wk).NewHandler().ServeHTTP(w, req)
		if w.Code != 200 {
			t.Fatalf("%s: %d %s", c.change, w.Code, w.Body)
		}
		if card, _ := cardGet(t, do, "alice", target); card["state"] != c.state || card["closed"] != c.closed {
			t.Errorf("%s: %v", c.change, card)
		}
	}
	if w := brokenPastJSON(t, wk, "bob", "/api/tasks/"+task.ID+"/comments", `{"text": "Hush"}`); w.Code != 201 {
		t.Fatalf("a comment: %d %s", w.Code, w.Body)
	}
	if card, _ := cardGet(t, do, "alice", target); card["comments"] != 1.0 {
		t.Errorf("with a comment: %v", card)
	}
}

// Every task the asker isn't shown is answered as one that isn't there, byte
// for byte: another user's, the start of an id, one whose file can't be
// read; in sharing mode every task, also while the lists can't be read.
func TestATasksCardNotSeenIsAsOfNone(t *testing.T) {
	wk, do := brokenPastWeb(t)
	ph := sharedtest.HoldPages(t, wk.Shared)
	hers := wikitest.NewTask(ph, t, wk, "alice", "Hers", true)
	team := wikitest.NewTask(ph, t, wk, "bob", "Team's", false)
	inbox := wikitest.NewTask(ph, t, wk, "bob", "In no list", false, "list", "")
	const sharing = "bob, sharing"
	refused := func(user, id, why string) {
		t.Helper()
		got := do(user, "GET", "/api/tasks/"+id+"/card", nil)
		none := do(user, "GET", "/api/tasks/0123abcd-0000-4000-8000-000000000000/card", nil)
		if got.Code != http.StatusNotFound || nameUnreadAnswer(got) != nameUnreadAnswer(none) {
			t.Errorf("%q, %s: %d %s; of no task: %d %s", user, why, got.Code, got.Body, none.Code, none.Body)
		}
	}
	for _, task := range []*access.Task{team, inbox} {
		cardGet(t, do, "bob", "/api/tasks/"+task.ID+"/card")
		refused(sharing, task.ID, "his own to see")
	}
	for _, user := range []string{"bob", "dana", sharing} {
		refused(user, hers.ID, "alice's")
		refused(user, team.ID[:8], "the start of an id")
	}
	if w := do("", "GET", "/api/tasks/"+team.ID+"/card", nil); w.Code != http.StatusFound || strings.Contains(w.Body.String(), "Team") {
		t.Errorf("a visitor: %d %s", w.Code, w.Body)
	}
	broken := "{"
	wikitest.ByHand(t, wk, "main/_tasks/lists.json", &broken)
	cardGet(t, do, "bob", "/api/tasks/"+team.ID+"/card")
	refused(sharing, team.ID, "the lists unreadable")
	wikitest.TasksUnread(t, wk, "main", "lists/team/tasks.json")
	refused("bob", team.ID, "its file unreadable")
}
