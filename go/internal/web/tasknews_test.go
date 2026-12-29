package web

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/place"
	"zonewiki/internal/render"
	"zonewiki/internal/shared"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/tasksyntax"
	"zonewiki/internal/wiki/wikitest"
)

// taskNewsWiki: a wiki of alice, bob and carol, and its task API's routes.
type taskNewsWiki struct {
	t   *testing.T
	sv  *Server
	mux *http.ServeMux
	now *time.Time
}

// ask: the answer to method and target with body, asked by who, a minute
// after what was asked before.
func (nw taskNewsWiki) ask(who, method, target, body string) string {
	nw.t.Helper()
	*nw.now = nw.now.Add(time.Minute)
	return nw.answer(withUser(httptest.NewRequest(method, target, strings.NewReader(body)), who))
}

func (nw taskNewsWiki) answer(r *http.Request) string {
	nw.t.Helper()
	w := httptest.NewRecorder()
	nw.mux.ServeHTTP(w, r)
	if w.Code >= 300 {
		nw.t.Fatalf("%s %s: %d %s", r.Method, r.URL, w.Code, w.Body)
	}
	return w.Body.String()
}

// task: a task alice made and commented on, with bob's comment after it, so
// it has news for her and none for him.
func (nw taskNewsWiki) task(title string) *access.Task {
	nw.t.Helper()
	var task *access.Task
	nw.sv.wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		task = wikitest.NewTask(ph, nw.t, nw.sv.wk, "alice", title, false, "description", "- [ ] milk")
	})
	nw.ask("alice", "POST", "/api/tasks/"+task.ID+"/comments", `{"text": "Mine"}`)
	nw.ask("bob", "POST", "/api/tasks/"+task.ID+"/comments", `{"text": "Is it\n  done?"}`)
	return nw.sv.wk.Access.TaskFiles.Find(task.ID)
}

// newsIn: the news the task id (without its space) has in answer, a task, a
// list of them, or either under "tasks"; the test fails when it isn't there.
func (nw taskNewsWiki) newsIn(answer, id string) *tasklogic.CardNews {
	nw.t.Helper()
	id = place.ParseTaskRef(id).ID
	type answered struct {
		ID   string
		News *tasklogic.CardNews
	}
	var one answered
	var under struct{ Tasks []answered }
	var list []answered
	_ = json.Unmarshal([]byte(answer), &one)
	_ = json.Unmarshal([]byte(answer), &under)
	_ = json.Unmarshal([]byte(answer), &list)
	for _, a := range append(append(list, under.Tasks...), one) {
		if place.ParseTaskRef(a.ID).ID == id {
			return a.News
		}
	}
	nw.t.Fatalf("no task %s in %s", id, answer)
	return nil
}

func newTaskNewsWiki(t *testing.T) taskNewsWiki {
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice", "bob", "carol")
	nw := taskNewsWiki{t, web(wk), http.NewServeMux(), wikitest.Clock(t, wk, time.Date(2026, 3, 12, 9, 0, 0, 0, time.UTC))}
	nw.sv.tasksRoutes(nw.mux)
	return nw
}

var bobsComment = tasklogic.CardNews{Kind: "comment", By: "bob", Said: "bob commented", CommentBy: "bob", Comment: "Is it done?"}

// expect: news is want (its minute and how long ago that was aside), nil for none.
func (nw taskNewsWiki) expect(where string, news, want *tasklogic.CardNews) {
	nw.t.Helper()
	if news == nil || want == nil {
		if news != want {
			nw.t.Errorf("%s: news %+v, want %+v", where, news, want)
		}
		return
	}
	got := *news
	if got.At == "" || got.Ago == "" {
		nw.t.Errorf("%s: news with no time: %+v", where, got)
	}
	if got.At, got.Ago = "", ""; got != *want {
		nw.t.Errorf("%s: news %+v, want %+v", where, got, *want)
	}
}

// Every read that answers with tasks says what each has for who asks: what
// bob did is news to alice, none to bob, and to nobody in sharing mode.
func TestEveryReadOfTasksSaysTheAskersNews(t *testing.T) {
	nw := newTaskNewsWiki(t)
	open, closed := nw.task("Shop"), nw.task("Bake")
	nw.ask("bob", "PUT", "/api/tasks/"+closed.ID, `{"completed": true}`)
	bobsClose := tasklogic.CardNews{Kind: "closed", By: "bob", Said: "bob commented · bob closed it", CommentBy: "bob", Comment: "Is it done?"}
	for _, c := range []struct {
		target string
		id     string
		want   tasklogic.CardNews
	}{
		{"/api/tasks", open.ID, bobsComment},
		{"/api/tasks?with=order", open.ID, bobsComment},
		{"/api/tasks?list=team", open.ID, bobsComment},
		{"/api/tasks/closed", closed.ID, bobsClose},
		{"/api/tasks/closed?limit=5", closed.ID, bobsClose},
	} {
		nw.expect(c.target, nw.newsIn(nw.ask("alice", "GET", c.target, ""), c.id), &c.want)
		nw.expect(c.target+" as bob", nw.newsIn(nw.ask("bob", "GET", c.target, ""), c.id), nil)
		r := withUser(httptest.NewRequest("GET", c.target, nil), "alice")
		r.AddCookie(&http.Cookie{Name: sharingCookie, Value: "1"})
		nw.expect(c.target+" in sharing mode", nw.newsIn(nw.answer(r), c.id), nil)
	}
	// Updates: with the closed one.
	nw.expect("Updates", nw.newsIn(nw.ask("alice", "GET", "/api/tasks?updates=1", ""), open.ID), &bobsComment)
	nw.expect("Updates, closed", nw.newsIn(nw.ask("alice", "GET", "/api/tasks?updates=1", ""), closed.ID), &bobsClose)
	// The tasks a page brings along.
	brought := func(who string, sharing bool) *tasklogic.CardNews {
		_, data, _ := strings.Cut(nw.sv.tasksInitial(&shared.Req{User: access.AsUser(who), Sharing: sharing}, ""), ">")
		return nw.newsIn(strings.TrimSuffix(data, "</script>"), open.ID)
	}
	nw.expect("a page's tasks", brought("alice", false), &bobsComment)
	nw.expect("a page's tasks as bob", brought("bob", false), nil)
	nw.expect("a page's tasks in sharing mode", brought("alice", true), nil)
	// A file, which anyone may get, has nobody's.
	nw.expect("an export", nw.newsIn(nw.ask("alice", "GET", "/api/tasks/export", ""), open.ID), nil)
	// Who asks with no name, and a visitor.
	for _, who := range []string{"", "_visitor"} {
		b, err := json.Marshal(nw.sv.wk.Tasks.APITaskFor(access.AsUser(who), open))
		if err != nil {
			t.Fatal(err)
		}
		nw.expect("asked by "+who, nw.newsIn(string(b), open.ID), nil)
	}
}

// Every write that answers with tasks says what each has for its writer
// then: bob's comment is still news to alice where what she did is no look
// at the task, and none once it is.
func TestEveryWriteOfTasksSaysTheWritersNews(t *testing.T) {
	nw := newTaskNewsWiki(t)
	milk := render.TaskLineKeys("- [ ] milk", false, t.Logf)[0]
	for _, c := range []struct {
		name, method, target, body string // ID, MINE: the task's id, alice's comment's
		still                      bool
	}{
		{"a tag", "PUT", "/api/tasks/ID", `{"tags": ["x"]}`, true},
		{"read", "PUT", "/api/tasks/ID", `{"seen": true}`, false},
		{"a checkbox", "POST", "/api/tasks/ID/toggle-check", `{"key": "` + milk + `", "on": true}`, false},
		{"her comment", "POST", "/api/tasks/ID/comments", `{"text": "Yes"}`, false},
		{"her old comment changed", "PUT", "/api/tasks/ID/comments/MINE", `{"text": "Mine!"}`, true},
		{"her old comment deleted", "DELETE", "/api/tasks/ID/comments/MINE", "", true},
		{"a batch's tags", "POST", "/api/tasks/batch-tag", `{"ids": ["ID"], "add": ["x"]}`, true},
		{"a batch's fields", "POST", "/api/tasks/batch-update", `{"tasks": [{"id": "ID", "tags": ["y"]}]}`, true},
		{"a batch closed", "POST", "/api/tasks/batch-complete", `{"ids": ["ID"]}`, false},
	} {
		task := nw.task(c.name)
		fill := strings.NewReplacer("ID", task.ID, "MINE", task.Comments[0].ID)
		var want *tasklogic.CardNews
		if c.still {
			want = &bobsComment
		}
		nw.expect(c.name, nw.newsIn(nw.ask("alice", c.method, fill.Replace(c.target), fill.Replace(c.body)), task.ID), want)
	}

	// Read, and unread again.
	task := nw.task("Unread")
	nw.ask("alice", "PUT", "/api/tasks/"+task.ID, `{"seen": true}`)
	nw.expect("unread", nw.newsIn(nw.ask("alice", "PUT", "/api/tasks/"+task.ID, `{"seen": false}`), task.ID), &bobsComment)

	// Reopened by bob in a batch: news to alice, none in his answer.
	nw.ask("bob", "PUT", "/api/tasks/"+task.ID, `{"completed": true}`)
	nw.expect("a batch reopened", nw.newsIn(nw.ask("bob", "POST", "/api/tasks/batch-complete", `{"ids": ["`+task.ID+`"], "completed": false}`), task.ID), nil)

	// Made for bob: news to him, not in her answer.
	var made struct{ ID string }
	answer := nw.ask("alice", "POST", "/api/tasks", `{"title": "For bob", "list": "team", "assignee": "bob"}`)
	if err := json.Unmarshal([]byte(answer), &made); err != nil {
		t.Fatal(err)
	}
	nw.expect("made", nw.newsIn(answer, made.ID), nil)
	nw.expect("given", nw.newsIn(nw.ask("bob", "GET", "/api/tasks", ""), made.ID), &tasklogic.CardNews{Kind: "given", By: "alice", Said: "alice gave it to you"})
}

// An imported task has its news worked out anew, none here, as no other
// name comes in with it: the "news" sent with it isn't kept, nor is one a
// task's file has told.
func TestNewsIsNoFieldOfATask(t *testing.T) {
	nw := newTaskNewsWiki(t)
	task := nw.task("Back")
	var sent []map[string]any
	if err := json.Unmarshal([]byte(nw.ask("alice", "GET", "/api/tasks", "")), &sent); err != nil || len(sent) != 1 {
		t.Fatal(err, sent)
	}
	sent[0]["news"] = map[string]string{"kind": "mention", "by": "mallory", "at": "2026-01-01T00:00", "said": "x"}
	snap, err := json.Marshal(map[string]any{"file": sent})
	if err != nil {
		t.Fatal(err)
	}
	nw.ask("alice", "DELETE", "/api/tasks/"+task.ID, "")
	nw.ask("alice", "POST", "/api/tasks/import", string(snap))
	nw.expect("imported", nw.newsIn(nw.ask("alice", "GET", "/api/tasks", ""), task.ID), nil)
	kept := nw.sv.wk.Access.TaskFiles.Find(task.ID)
	if _, has := kept.Extra["news"]; has {
		t.Error("the news sent back is in the task's file")
	}
	kept.Extra = map[string]json.RawMessage{"news": json.RawMessage(`{"kind": "mention", "by": "mallory"}`)}
	b, err := json.Marshal(nw.sv.wk.Tasks.APITaskFor(access.AsUser("bob"), kept))
	if err != nil || strings.Contains(string(b), "mallory") {
		t.Errorf("a file's own news is told: %v %s", err, b)
	}
}

// In sharing mode nothing says that a task has news, a number included: the
// filter's is:updated and the scope of Updates hold no task, and the counts
// have none; the filter's other words stay the user's. Outside it each says
// what bob did.
func TestNoFilterOrCountTellsNewsInSharingMode(t *testing.T) {
	nw := newTaskNewsWiki(t)
	*nw.now = time.Date(2025, 11, 3, 9, 0, 0, 0, time.UTC)
	nw.ask("bob", "PUT", "/api/tasks/"+nw.task("Last year's").ID, `{"completed": true}`)
	*nw.now = time.Date(2026, 3, 12, 9, 0, 0, 0, time.UTC)
	open, closed := nw.task("Shop"), nw.task("Bake")
	nw.ask("alice", "PUT", "/api/tasks/"+closed.ID, `{"assignee": "alice"}`)
	nw.ask("bob", "PUT", "/api/tasks/"+closed.ID, `{"completed": true}`)
	// The titles of an answer's tasks, and its numbers and years.
	said := func(answer string) string {
		var tasks []struct{ Title string }
		var under struct {
			Tasks        []struct{ Title string }
			Total, Count int
			New, Updates int
			Years        []string
		}
		if json.Unmarshal([]byte(answer), &tasks) != nil {
			if err := json.Unmarshal([]byte(answer), &under); err != nil {
				t.Fatal(err, answer)
			}
			tasks = under.Tasks
		}
		var titles []string
		for _, task := range tasks {
			titles = append(titles, task.Title)
		}
		slices.Sort(titles)
		return fmt.Sprint(titles, under.Total, under.Count, under.New, under.Updates, under.Years)
	}
	for _, c := range []struct{ target, want, sharing string }{
		{"/api/tasks?updates=1", "[Bake Shop] 0 0 0 0 []", "[] 0 0 0 0 []"},
		{"/api/tasks?list=%7Cupdates", "[Bake Shop] 0 0 0 0 []", "[] 0 0 0 0 []"},
		{"/api/tasks?lists=%7Cupdates", "[Bake Shop] 0 0 0 0 []", "[] 0 0 0 0 []"},
		{"/api/tasks/closed?limit=5&q=is:updated", "[Bake] 1 0 0 0 []", "[] 0 0 0 0 []"},
		{"/api/tasks/closed?limit=5&q=is:updated+@me", "[Bake] 1 0 0 0 []", "[] 0 0 0 0 []"},
		{"/api/tasks/closed?limit=5&q=@me", "[Bake] 1 0 0 0 []", "[Bake] 1 0 0 0 []"},
		{"/api/tasks/closed?limit=5&updates=1", "[Bake] 1 0 0 0 []", "[] 0 0 0 0 []"},
		{"/api/tasks/closed-years?updates=1", "[] 0 0 0 0 [2026 2025]", "[] 0 0 0 0 [2026]"},
		{"/api/tasks/closed-count?updates=1", "[] 0 1 0 0 []", "[] 0 0 0 0 []"},
		{"/api/tasks/export?updates=1", "[Bake Last year's Shop] 0 0 0 0 []", "[] 0 0 0 0 []"},
		{"/api/tasks/due-count", "[] 0 0 2 2 []", "[] 0 0 0 0 []"},
		{"/api/tasks/due-count?places=1", "[] 0 0 2 2 []", "[] 0 0 0 0 []"},
	} {
		// In sharing mode first: what is kept of it is the same for both.
		r := withUser(httptest.NewRequest("GET", c.target, nil), "alice")
		r.AddCookie(&http.Cookie{Name: sharingCookie, Value: "1"})
		if got := said(nw.answer(r)); got != c.sharing {
			t.Errorf("%s in sharing mode: %s, want %s", c.target, got, c.sharing)
		}
		if got := said(nw.ask("alice", "GET", c.target, "")); got != c.want {
			t.Errorf("%s: %s, want %s", c.target, got, c.want)
		}
	}
	// The tasks a page brings along, for Updates' scope written in an embed.
	for sharing, want := range map[bool]string{false: "[Bake Shop] 0 0 0 0 []", true: "[] 0 0 0 0 []"} {
		_, data, _ := strings.Cut(nw.sv.tasksInitial(&shared.Req{User: access.AsUser("alice"), Sharing: sharing}, tasksyntax.UpdatesScope), ">")
		if got := said(strings.TrimSuffix(data, "</script>")); got != want {
			t.Errorf("a page's tasks, sharing mode %v: %s, want %s", sharing, got, want)
		}
	}
	nw.expect("Shop, afterwards", nw.newsIn(nw.ask("alice", "GET", "/api/tasks", ""), open.ID), &bobsComment)
}
