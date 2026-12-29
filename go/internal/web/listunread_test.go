package web

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/shared"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// listUnreadWeb: brokenPastWeb with a list team of the main space's, which
// a page of zeta embeds.
func listUnreadWeb(t *testing.T) (*wiki.Wiki, func(user, target string) *httptest.ResponseRecorder) {
	t.Helper()
	wk, do := brokenPastWeb(t)
	text := "# Q\n\n[[tasks: list=main/team]]\n"
	wikitest.LandTexts(t, wk, "bob", "Embed", map[string]*string{"zeta/q.md": &text})
	if w := do("bob", "POST", "/tasks/new-list", url.Values{"name": {"team"}}); w.Code != http.StatusFound {
		t.Fatalf("new-list: %d %s", w.Code, w.Body)
	}
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) { wikitest.NewTask(ph, t, wk, "bob", "Ship", false, "list", "dev/general") })
	return wk, func(user, target string) *httptest.ResponseRecorder { return do(user, "GET", target, nil) }
}

// Beside a space whose pages can't be listed a list opens, a line in the
// place of its Backlinks for who sees that space; a name no list has is a
// 404 for everyone.
func TestAListOpensBesideASpaceThatCantBeListedOnSQLiteToo(t *testing.T) {
	t.Parallel()
	wk, get := listUnreadWeb(t)
	if w := get("bob", "/tasks?list=team"); w.Code != 200 || !strings.Contains(w.Body.String(), `class="bl-count"`) || strings.Contains(w.Body.String(), linksUnreadLine) {
		t.Fatalf("all whole: %d %.300s", w.Code, w.Body)
	}
	for _, name := range []string{"nosuch", "dev/nosuch", "%00", "../x", strings.Repeat("a", 300)} {
		if w := get("bob", "/tasks?list="+name); w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), "There is no list") {
			t.Errorf("?list=%.20s: %d", name, w.Code)
		}
	}
	wikitest.Unlisted(t, wk, "dev", "dev/p")
	w := get("bob", "/tasks?list=team")
	if body := w.Body.String(); w.Code != 200 || strings.Count(body, linksUnreadLine) != 1 || strings.Contains(body, `class="bl-count"`) {
		t.Errorf("bob's list beside dev: %d, %d lines: %.300s", w.Code, strings.Count(body, linksUnreadLine), body)
	}
	if w := get("alice", "/tasks?list=team"); w.Code != 200 || !strings.Contains(w.Body.String(), `class="bl-count"`) || strings.Contains(w.Body.String(), linksUnreadLine) {
		t.Errorf("alice, who doesn't see dev: %d", w.Code)
	}
}

// While dev's lists can't be read a name no list has may be one of its: bob
// is told that a part couldn't be read, not that there is none, and alice,
// who doesn't see dev, that there is none.
func TestAListThatCantBeReadIsNotSaidToBeNoneOnSQLiteToo(t *testing.T) {
	t.Parallel()
	wk, get := listUnreadWeb(t)
	if w := get("bob", "/tasks?list=dev/general"); w.Code != 200 {
		t.Fatalf("dev whole: %d", w.Code)
	}
	wikitest.TasksUnread(t, wk, "dev", "lists.json")
	brokenPastRefused(t, get("bob", "/tasks?list=dev/general"))
	brokenPastRefused(t, get("bob", "/tasks?list=nosuch"))
	if w := get("bob", "/tasks?list=team"); w.Code != 200 {
		t.Errorf("bob's list beside dev: %d", w.Code)
	}
	if w := get("alice", "/tasks?list=dev/general"); w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), "There is no list") {
		t.Errorf("alice: %d %.300s", w.Code, w.Body)
	}
}

// A name with its space asks that space alone: while dev's lists can't be
// read bob is told so of a name in dev, and of one in main, zeta or a space
// that isn't there that there is none. To alice, who sees zeta and not dev,
// a name in dev answers as one in a space that isn't there, zeta's lists
// unread too. The same of a page's embeds, a plain name in its page's space:
// one that may be a list has the line of the task lists in its place, and no
// button to make it; alice's page is as it was with all read.
func TestANameInAnotherSpaceIsNoneBesideUnreadListsOnSQLiteToo(t *testing.T) {
	t.Parallel()
	wk, get := listUnreadWeb(t)
	none := func(user, name string) string {
		t.Helper()
		w := get(user, "/tasks?list="+name)
		if w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), "There is no list") {
			t.Errorf("%s, ?list=%s: %d %.300s", user, name, w.Code, w.Body)
		}
		return strings.ReplaceAll(w.Body.String(), name, "NAME")
	}
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) { wikitest.NewTask(ph, t, wk, "bob", "Sow", false, "list", "zeta/general") })
	text := "# E\n"
	names := []string{"dev/general", "dev/nosuch", "nosuch", "main/nosuch", "xyz/nosuch"}
	for _, name := range names {
		text += "\n[[tasks: list=" + name + "]]\n"
	}
	wikitest.LandTexts(t, wk, "bob", "Embeds", map[string]*string{"zeta/e.md": &text})
	page := func(user string) string {
		t.Helper()
		w := get(user, "/page/zeta/e")
		if w.Code != http.StatusOK {
			t.Fatalf("%s's page: %d", user, w.Code)
		}
		return regexp.MustCompile(`nonce="[^"]*"`).ReplaceAllString(w.Body.String(), "")
	}
	embeds := func(user string, unread ...string) {
		t.Helper()
		said := strings.Split(page(user), `<div class="tasks-no-list"`)[1:]
		if len(said) != len(names) {
			t.Fatalf("%s: %d embeds without a list, not %d", user, len(said), len(names))
		}
		for i, name := range names {
			said, _, _ := strings.Cut(said[i], "</div>")
			may := slices.Contains(unread, name)
			if strings.Contains(said, "Some tasks couldn’t be read just now, so some may be missing here.") != may ||
				strings.Contains(said, "There is no list <code>#"+name+"</code>") == may || may && strings.Contains(said, "<form") {
				t.Errorf("%s, the embed of %s, unread %v: %s", user, name, may, said)
			}
		}
	}
	whole := page("alice")
	wikitest.TasksUnread(t, wk, "dev", "lists.json")
	embeds("bob", "dev/general", "dev/nosuch")
	embeds("alice")
	if page("alice") != whole {
		t.Error("alice's page is another one beside dev's unread lists")
	}
	for _, name := range []string{"main/nosuch", "zeta/nosuch", "xyz/nosuch", "private/nosuch", "private/xyz/nosuch"} {
		none("bob", name)
	}
	brokenPastRefused(t, get("bob", "/tasks?list=dev/nosuch"))
	if unseen, nowhere := none("alice", "dev/general"), none("alice", "xyz/general"); unseen != nowhere {
		t.Error("dev, its lists unread, is told from no space")
	}
	wikitest.TasksUnread(t, wk, "zeta", "lists.json")
	embeds("alice", "nosuch")
	brokenPastRefused(t, get("alice", "/tasks?list=zeta/nosuch"))
	brokenPastRefused(t, get("alice", "/tasks?list=nosuch"))
	if unseen, nowhere := none("alice", "dev/general"), none("alice", "xyz/general"); unseen != nowhere {
		t.Error("beside zeta's unread lists dev is told from no space")
	}
}

// A write to a list (its settings, its tabs, one's own, its rename) while
// its space's lists can't be read is a 503 to who sees the space, be there
// a list of that name or none, and a name of a readable space no list; to
// alice, who doesn't see dev, a name in it answers as before, as one in a
// space that isn't there, her own spaces' lists unread too.
func TestAWriteToAListThatCantBeReadIsNotRefusedAsNoneOnSQLiteToo(t *testing.T) {
	t.Parallel()
	wk, _ := listUnreadWeb(t)
	h := web(wk).NewHandler()
	bodies := map[string]string{
		"settings": `{"list": "LIST", "set": {"group": "day"}}`,
		"tabs":     `{"list": "LIST", "was_tabs": [], "tabs": [{"name": "Mine", "open": "1"}]}`,
		"own tabs": `{"list": "LIST", "own": true, "was_tabs": [], "tabs": [{"name": "Mine", "filter": "#x"}]}`,
	}
	ask := func(user, what, list string) string {
		t.Helper()
		var w *httptest.ResponseRecorder
		if body, ok := bodies[what]; ok {
			w = brokenPastJSON(t, wk, user, "/api/tasks/settings", strings.ReplaceAll(body, "LIST", list))
		} else {
			w = gatesDo(t, h, "POST", "localhost:5000", "/tasks/rename-list", http.Header{"Cookie": {gateSession(t, wk, user).String()}},
				url.Values{"list": {list}, "new_name": {"other"}})
		}
		return fmt.Sprintf("%d %s", w.Code, strings.ReplaceAll(w.Body.String(), list, "NAME"))
	}
	whats := []string{"settings", "tabs", "own tabs", "rename"}
	none := map[string]string{}
	for _, what := range whats {
		none[what] = ask("alice", what, "xyz/general")
		if !strings.HasPrefix(none[what], "404 ") {
			t.Fatalf("%s of no list: %s", what, none[what])
		}
	}
	expect := func(user string, unread bool, lists ...string) {
		t.Helper()
		for _, what := range whats {
			for _, list := range lists {
				got := ask(user, what, list)
				if unread && (!strings.HasPrefix(got, "503 ") || !strings.Contains(got, taskfiles.ErrCorrupt.Error())) || !unread && got != none[what] {
					t.Errorf("%s, %s of %s: %s", user, what, list, got)
				}
			}
		}
	}
	expect("alice", false, "dev/general", "dev/nosuch")
	wikitest.TasksUnread(t, wk, "dev", "lists.json")
	expect("bob", true, "dev/general", "dev/nosuch")
	expect("bob", false, "nosuch", "main/nosuch", "xyz/general")
	expect("alice", false, "dev/general", "dev/nosuch")
	wikitest.TasksUnread(t, wk, "main", "lists.json")
	expect("bob", true, "team", "main/nosuch")
	expect("alice", false, "dev/general", "dev/nosuch", "xyz/general", "private/bob/x")
}

// Pin, Follow and a task's writes (a new task, one or several changed, an
// import into the list and one of tasks that name it, an assistant's) that
// name a list of a space whose lists can't be read are refused as its
// settings are, by who sees the space, nothing written; to alice, who
// doesn't, each answers word for word as before.
func TestEachWriteNamingAListThatCantBeReadOnSQLiteToo(t *testing.T) {
	t.Parallel()
	wk, _ := listUnreadWeb(t)
	h := web(wk).NewHandler()
	ids := map[string][2]string{}
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		for _, user := range []string{"alice", "bob"} {
			ids[user] = [2]string{wikitest.NewTask(ph, t, wk, user, "One", true).ID, wikitest.NewTask(ph, t, wk, user, "Two", true).ID}
		}
	})
	form := func(target string, more url.Values) func(user, list string) string {
		return func(user, list string) string {
			more.Set("list", list)
			w := gatesDo(t, h, "POST", "localhost:5000", target, http.Header{"Cookie": {gateSession(t, wk, user).String()}}, more)
			return fmt.Sprintf("%d %s", w.Code, w.Body)
		}
	}
	post := func(target, body string) func(user, list string) string {
		return func(user, list string) string {
			w := brokenPastJSON(t, wk, user, target, strings.NewReplacer("LIST", list, "ONE", ids[user][0], "TWO", ids[user][1]).Replace(body))
			return fmt.Sprintf("%d %s", w.Code, w.Body)
		}
	}
	tool := func(name, arg, before string) func(user, list string) string {
		return func(user, list string) string {
			args := jsonobj.Obj{arg: json.RawMessage(`"` + before + list + `"`)}
			if name == "create_task" {
				args["title"] = json.RawMessage(`"Tool"`)
			}
			_, err := web(wk).callMCPTool(withUser(httptest.NewRequest("POST", "/mcp", nil), user), name, args)
			return fmt.Sprint(err)
		}
	}
	doors := map[string]func(user, list string) string{
		"pin":         form("/tasks/pin-list", url.Values{"pin": {"1"}}),
		"unassigned":  form("/tasks/mine-unassigned", url.Values{"show": {"1"}}),
		"follow":      form("/tasks/follow-list", url.Values{"follow": {"1"}}),
		"new task":    post("/api/tasks", `{"title": "New", "list": "LIST"}`),
		"batch":       post("/api/tasks/batch-update", `{"tasks": [{"id": "ONE", "title": "Changed"}, {"id": "TWO", "list": "LIST"}]}`),
		"import":      post("/api/tasks/import", `{"list": "LIST", "file": [{"title": "Brought"}]}`),
		"create_task": tool("create_task", "list", ""),
		"watch_page":  tool("watch_page", "slug", "#"),
	}
	titles := func(user string) string {
		var out []string
		for _, id := range ids[user] {
			out = append(out, wk.Tasks.TasksByID(access.AsUser(user), []string{id})[id].Title)
		}
		return fmt.Sprint(out, len(wk.Access.TaskFiles.Open(access.AsUser(user))))
	}
	before := map[string]string{}
	for door, ask := range doors {
		for _, list := range []string{"dev/nosuch", "xyz/nosuch"} {
			before[door+list] = ask("alice", list)
		}
	}
	had := titles("bob")
	wikitest.TasksUnread(t, wk, "dev", "lists.json")
	for door, ask := range doors {
		want := "503 "
		if strings.Contains(door, "_") {
			want = "The tasks' storage can't be read right now; try again"
		}
		if got := ask("bob", "dev/nosuch"); !strings.HasPrefix(got, want) {
			t.Errorf("bob, %s: %s", door, got)
		}
		for _, list := range []string{"dev/nosuch", "xyz/nosuch"} {
			if got := ask("alice", list); got != before[door+list] {
				t.Errorf("alice, %s of %s: %s, before %s", door, list, got, before[door+list])
			}
		}
	}
	if suiteOnSQLite { // on git nothing of dev's folder can be read, its tasks neither
		if got := titles("bob"); got != had {
			t.Errorf("written: %s, before %s", got, had)
		}
	}
}

// A task of the user's own imported by its own list, whose lists can't be
// read, is refused, never put in the Inbox as one whose list is gone.
func TestAnImportNamingAListThatCantBeReadIsRefusedOnSQLiteToo(t *testing.T) {
	t.Parallel()
	wk, _ := listUnreadWeb(t)
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := wk.Tasks.CreateListOp(ph, access.AsUser("bob"), "seeds", true, false, "", ""); err != nil {
			t.Fatal(err)
		}
	})
	broken := "{nonsense"
	wikitest.LandTexts(t, wk, "bob", "Break", map[string]*string{"~/bob/home/_tasks/lists.json": &broken})
	w := brokenPastJSON(t, wk, "bob", "/api/tasks/import", `{"file": [{"title": "Brought", "list": "private/seeds", "private": true}]}`)
	if w.Code != http.StatusServiceUnavailable {
		t.Errorf("%d %s", w.Code, w.Body)
	}
}
