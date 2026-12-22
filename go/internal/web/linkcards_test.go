package web

import (
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
	"zonewiki/internal/access"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/taskmodel"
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
	wk, do := brokenPastWeb(t)
	cardPages(t, wk, map[string]string{
		"f/plain": "# The plan\n\n- a list\n\nFirst\nwords.\n\n## Beds\n\nSoil.\n\n## Empty\n\n## The plan\n\nIts own.\n",
		"tldr":    "---\ntldr: In   short\n---\n# T\n\nFirst.\n\n## Beds\n\nSoil.\n\n## Empty\n",
		"bare":    "# Bare\n\n- a list\n",
		// The title line takes no id from a section of its name, as on the page.
		"twice": "# Beds\n\nFirst.\n\n## Beds\n\nSoil.\n",
	})
	for _, c := range []struct{ ask, keys, title, section, text string }{
		{"f/plain?card=1", "changed text title where", "The plan", "", "First words."},
		{"f/plain?card=1&section=beds", "changed section text title where", "The plan", "Beds", "Soil."},
		{"f/plain?card=1&section=empty", "changed section title where", "The plan", "Empty", ""},
		{"f/plain?card=1&section=nosuch", "changed text title where", "The plan", "", "First words."},
		{"tldr?card=1", "changed text title where", "T", "", "In short"},
		{"tldr?card=1&section=beds", "changed section text title where", "T", "Beds", "Soil."},
		{"tldr?card=1&section=empty", "changed section title where", "T", "Empty", ""},
		{"bare?card=1", "changed title where", "Bare", "", ""},
		{"twice?card=1&section=beds", "changed section text title where", "Beds", "Beds", "Soil."},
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

func TestCutText(t *testing.T) {
	word := strings.Repeat("ä", 9) + " "
	whole := strings.Repeat(word, 29) + strings.Repeat("ä", 10) // 300 characters
	for name, c := range map[string]struct{ text, want string }{
		"short":                    {" a \n b ", "a b"},
		"300 characters":           {whole, whole},
		"301, cut at a space":      {whole + "ä", strings.TrimSpace(strings.Repeat(word, 29)) + "…"},
		"a space at the 300th":     {strings.Repeat("ä", 299) + " x", strings.Repeat("ä", 299) + "…"},
		"a word of 301 characters": {strings.Repeat("ä", 301), strings.Repeat("ä", 299) + "…"},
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
	for _, ask := range []string{"", "&section=in-it"} {
		body := strings.ToLower(do("bob", "GET", "/api/page-preview/dev/refs?card=1"+ask, nil).Body.String())
		for _, word := range []string{task.ID[:8], "surprise", "tasks:", "list=", "uploads", "zeta"} {
			if strings.Contains(body, word) {
				t.Errorf("%s: %q in %s", ask, word, body)
			}
		}
	}
}

// A page's card is refused where the page is, as a page that isn't there:
// the same answer, byte for byte, to who doesn't see its space, to a visitor,
// (sent to sign in) and to who does in sharing mode for a page not for
// sharing.
func TestACardOfAPageNotSeenIsAsOfNone(t *testing.T) {
	wk, do := brokenPastWeb(t)
	wk.Store.Settings().NoshareFolder = []string{"dev/"}
	for _, user := range []string{"alice", "dana", "", "bob, sharing"} {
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
// read; in sharing mode also one in no list, one in a list not for sharing
// and any while the lists can't be read.
func TestATasksCardNotSeenIsAsOfNone(t *testing.T) {
	wk, do := brokenPastWeb(t)
	ph := sharedtest.HoldPages(t, wk.Shared)
	wikitest.MustList(ph, t, wk, "bob", "hush", false)
	hers := wikitest.NewTask(ph, t, wk, "alice", "Hers", true)
	team := wikitest.NewTask(ph, t, wk, "bob", "Team's", false)
	inbox := wikitest.NewTask(ph, t, wk, "bob", "In no list", false, "list", "")
	hush := wikitest.NewTask(ph, t, wk, "bob", "Hushed", false, "list", "hush")
	listTabsViewSet(t, wk, taskmodel.SharedOwner(), "hush", "", map[string]string{"noshare": "1"})
	const sharing = "bob, sharing"
	refused := func(user, id, why string) {
		t.Helper()
		got := do(user, "GET", "/api/tasks/"+id+"/card", nil)
		none := do(user, "GET", "/api/tasks/0123abcd-0000-4000-8000-000000000000/card", nil)
		if got.Code != http.StatusNotFound || nameUnreadAnswer(got) != nameUnreadAnswer(none) {
			t.Errorf("%q, %s: %d %s; of no task: %d %s", user, why, got.Code, got.Body, none.Code, none.Body)
		}
	}
	for _, task := range []*access.Task{team, inbox, hush} {
		cardGet(t, do, "bob", "/api/tasks/"+task.ID+"/card")
	}
	cardGet(t, do, sharing, "/api/tasks/"+team.ID+"/card")
	for _, user := range []string{"bob", "dana", sharing} {
		refused(user, hers.ID, "alice's")
		refused(user, team.ID[:8], "the start of an id")
	}
	refused(sharing, inbox.ID, "in no list")
	refused(sharing, hush.ID, "in a list not for sharing")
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
