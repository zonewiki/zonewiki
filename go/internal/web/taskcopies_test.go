package web

import (
	"cmp"
	"encoding/json"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/modetest"
	"zonewiki/internal/place"
	"zonewiki/internal/render"
	"zonewiki/internal/shared"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

const taskCopyID = "0a1b2c3d-0000-4000-8000-0000000000f1"

// taskCopies: a wiki with alice's task of the id in garden, and one of her
// own, in ~/alice/home; both open, with a comment and a box to tick.
func taskCopies(t *testing.T) *wiki.Wiki {
	t.Helper()
	wk := gardenWiki(t)
	storetest.GitOn(t, wk.Store, "garden")
	for _, o := range taskCopyOwners {
		suiteByHand(t, wk, wk.Access.TaskFiles.OpenPath(o), `[{"id":"`+taskCopyID+`","title":"T","created_by":"alice","created_at":"2026-01-01T00:00:00Z","description":"- [ ] one\n",
			"comments":[{"id":"c1","at":"2026-01-01T10:00","by":"alice","text":"Hi"}]}]`)
	}
	return wk
}

var taskCopyOwners = map[string]access.Owner{"garden": taskmodel.SpaceOwner("garden"), "~/alice/home": taskmodel.UserOwner("alice")}

func taskCopyAsk(wk *wiki.Wiki, method, target, body string) *httptest.ResponseRecorder {
	mux, w := http.NewServeMux(), httptest.NewRecorder()
	web(wk).tasksRoutes(mux)
	mux.ServeHTTP(w, withUser(httptest.NewRequest(method, target, strings.NewReader(body)), "alice"))
	return w
}

// taskCopyText: the tasks of the space, open and closed, as its files hold them.
func taskCopyText(t *testing.T, wk *wiki.Wiki, space string) string {
	t.Helper()
	open, closed, err := wk.Access.TaskFiles.OwnerTasksStrict(taskCopyOwners[space])
	if err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	for _, x := range append(open, closed...) {
		b, err := x.JSON(true)
		if err != nil {
			t.Fatal(err)
		}
		out.Write(b)
	}
	return out.String()
}

// Every route that takes a task's id takes a copy's name, its space's slashes
// in the path escaped, writes that copy alone and answers it by that name; the
// name of a space there is none of is answered as an id no task has, and
// writes nothing.
func TestEachTaskRouteTakesTheCopyNamed(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ method, path, body string }{
		"change":         {"PUT", "/ID", `{"title":"New"}`},
		"complete":       {"PUT", "/ID", `{"completed":true}`},
		"comment":        {"POST", "/ID/comments", `{"text":"More"}`},
		"edit comment":   {"PUT", "/ID/comments/c1", `{"text":"More"}`},
		"delete comment": {"DELETE", "/ID/comments/c1", ""},
		"delete":         {"DELETE", "/ID", ""},
		"toggle check":   {"POST", "/ID/toggle-check", `{"key":"` + render.TaskLineKeys("- [ ] one\n", false, t.Logf)[0] + `","on":true}`},
		"batch delete":   {"POST", "/batch-delete", `{"ids":["ID"]}`},
		"batch complete": {"POST", "/batch-complete", `{"ids":["ID"]}`},
		"batch tag":      {"POST", "/batch-tag", `{"ids":["ID"],"add":["new"]}`},
		"batch update":   {"POST", "/batch-update", `{"tasks":[{"id":"ID","title":"New"}]}`},
		"reorder":        {"POST", "/reorder", `{"moves":[{"id":"ID"}]}`},
	} {
		for space, other := range map[string]string{"garden": "~/alice/home", "~/alice/home": "garden"} {
			t.Run(name+" in "+space, func(t *testing.T) {
				t.Parallel()
				wk := taskCopies(t)
				ask := func(id string) *httptest.ResponseRecorder {
					return taskCopyAsk(wk, c.method, "/api/tasks"+strings.ReplaceAll(c.path, "ID", url.PathEscape(id)), strings.ReplaceAll(c.body, "ID", id))
				}
				named, kept := taskCopyText(t, wk, space), taskCopyText(t, wk, other)
				none, nowhere := ask("0a1b2c3d-0000-4000-8000-0000000000ff"), ask(taskCopyID+"@nowhere")
				if none.Code != nowhere.Code || none.Body.String() != nowhere.Body.String() {
					t.Errorf("a space there is none of: %d %s, no task: %d %s", nowhere.Code, nowhere.Body, none.Code, none.Body)
				}
				if taskCopyText(t, wk, space) != named || taskCopyText(t, wk, other) != kept {
					t.Error("one of those wrote")
				}
				w := ask(taskCopyID + "@" + space)
				if w.Code >= http.StatusBadRequest {
					t.Fatalf("%d %s", w.Code, w.Body)
				}
				if w.Body.Len() > 0 && !strings.Contains(w.Body.String(), `"id":"`+taskCopyID+"@"+space+`"`) {
					t.Errorf("answered %s", w.Body)
				}
				if taskCopyText(t, wk, space) == named {
					t.Error("the copy named is as it was")
				}
				if got := taskCopyText(t, wk, other); got != kept {
					t.Errorf("the other copy is %s, was %s", got, kept)
				}
			})
		}
	}
}

// The lists give both copies by their names, also when one is closed, and My
// tasks' order the id once, and the reads by a name give that copy. A delete by the bare id is
// refused with both names.
func TestTheTaskListsNameTheCopies(t *testing.T) {
	t.Parallel()
	wk := taskCopies(t)
	order := ""
	ids := func(target string) string {
		t.Helper()
		w := taskCopyAsk(wk, "GET", target, "")
		var got struct {
			Tasks []struct{ ID string }
			Order []string
		}
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatalf("%s: %d %s", target, w.Code, w.Body)
		}
		order = strings.Join(got.Order, " ")
		said := map[string]bool{}
		for _, x := range got.Tasks {
			said[x.ID] = true
		}
		out := ""
		for _, space := range []string{"garden", "~/alice/home"} {
			if said[taskCopyID+"@"+space] {
				out += space + " "
			}
		}
		if len(said) != strings.Count(out, " ") {
			t.Errorf("%s: %s", target, w.Body)
		}
		return out
	}
	rank := `{"mine":true,"moves":[{"id":"` + taskCopyID + `@~/alice/home","after":null,"before":null}]}`
	if w := taskCopyAsk(wk, "POST", "/api/tasks/reorder", rank); w.Code != http.StatusNoContent {
		t.Fatalf("ranked: %d %s", w.Code, w.Body)
	}
	if got := ids("/api/tasks?with=order"); got != "garden ~/alice/home " {
		t.Errorf("open: %q", got)
	}
	if order != taskCopyID {
		t.Errorf("the order of My tasks: %q", order)
	}
	for _, w := range []*httptest.ResponseRecorder{taskCopyAsk(wk, "DELETE", "/api/tasks/"+taskCopyID, ""), taskCopyAsk(wk, "POST", "/api/tasks/batch-delete", `{"ids":["`+taskCopyID+`"]}`)} {
		if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), taskCopyID+"@garden") || !strings.Contains(w.Body.String(), taskCopyID+"@~/alice/home") {
			t.Errorf("a delete by the bare id: %d %s", w.Code, w.Body)
		}
	}
	if w := taskCopyAsk(wk, "PUT", "/api/tasks/"+url.PathEscape(taskCopyID+"@~/alice/home"), `{"completed":true}`); w.Code != http.StatusOK {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	if got := ids("/api/tasks?with=order"); got != "garden " {
		t.Errorf("open, one closed: %q", got)
	}
	if got := ids("/api/tasks/closed?limit=1&task=" + url.QueryEscape(taskCopyID+"@~/alice/home")); got != "~/alice/home " {
		t.Errorf("closed: %q", got)
	}
	if w := taskCopyAsk(wk, "PUT", "/api/tasks/"+taskCopyID+"@garden", `{"completed":true}`); w.Code != http.StatusOK {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	for _, space := range []string{"garden", "~/alice/home"} {
		if got := ids("/api/tasks/closed?limit=1&task=" + url.QueryEscape(taskCopyID+"@"+space)); !strings.Contains(got, space) {
			t.Errorf("%s's, both closed: %q", space, got)
		}
	}
	if w := taskCopyAsk(wk, "GET", "/api/tasks/"+url.PathEscape(taskCopyID+"@~/alice/home")+"/card", ""); w.Code != http.StatusOK {
		t.Errorf("the card: %d %s", w.Code, w.Body)
	}
	if w := taskCopyAsk(wk, "GET", "/api/tasks/"+taskCopyID+"@nowhere/card", ""); w.Code != http.StatusNotFound {
		t.Errorf("no card: %d %s", w.Code, w.Body)
	}
}

// While a file of a space of alice's can't be read, her tasks in the others are
// listed, made, changed and deleted as ever; a copy named in that space isn't gone.
func TestTheTasksGoOnBesideAnUnreadArchive(t *testing.T) {
	t.Parallel()
	wk := gardenWiki(t)
	storetest.GitOn(t, wk.Store, "garden")
	task := func(id string) string {
		return `{"id":"` + id + `","title":"T","created_by":"alice","created_at":"2026-01-01T00:00:00Z"}`
	}
	const second = "0a1b2c3d-0000-4000-8000-0000000000f2"
	suiteByHand(t, wk, wk.Access.TaskFiles.OpenPath(taskCopyOwners["~/alice/home"]), "["+task(taskCopyID)+","+task(second)+"]")
	suiteByHand(t, wk, filepath.Join(filepath.Dir(wk.Access.TaskFiles.OpenPath(taskCopyOwners["garden"])), "closed-2020-01.json"), "not json")
	for _, c := range []struct {
		method, path, body string
		code               int
		says               string
	}{
		{"GET", "?with=order", "", http.StatusOK, `"id":"` + taskCopyID + `@~/alice/home"`},
		{"POST", "/reorder", `{"mine":true,"moves":[{"id":"` + second + `","after":null,"before":null}]}`, http.StatusNoContent, ""},
		{"GET", "?with=order", "", http.StatusOK, `"order":["` + second + `"`},
		{"GET", "/closed?limit=5", "", http.StatusOK, `"total":0`},
		{"PUT", "/" + taskCopyID, `{"title":"New"}`, http.StatusOK, `"id":"` + taskCopyID + `@~/alice/home"`},
		{"PUT", "/" + url.PathEscape(taskCopyID+"@~/alice/home"), `{"title":"Newer"}`, http.StatusOK, `"title":"Newer"`},
		{"PUT", "/" + taskCopyID + "@garden", `{"title":"New"}`, http.StatusServiceUnavailable, ""},
		{"POST", "", `{"title":"Made"}`, http.StatusCreated, `@~/alice/home"`},
		{"DELETE", "/" + taskCopyID, "", http.StatusNoContent, ""},
		{"DELETE", "/" + url.PathEscape(second+"@~/alice/home"), "", http.StatusNoContent, ""},
	} {
		if w := taskCopyAsk(wk, c.method, "/api/tasks"+c.path, c.body); w.Code != c.code || !strings.Contains(w.Body.String(), c.says) {
			t.Errorf("%s %s: %d %s", c.method, c.path, w.Code, w.Body)
		}
	}
	if left := taskCopyText(t, wk, "~/alice/home"); strings.Contains(left, `"T"`) || !strings.Contains(left, "Made") {
		t.Errorf("left: %s", left)
	}
}

// A page's linked tasks, at its end and at a heading, name the copy they show,
// where they lead and which dialog they open; so do the chip of one shown
// inline and a search result, by the bare id once there is one copy. Of two copies that link to a page
// that shows one of them inline, the other is still listed.
func TestAPagesLinkedTasksNameTheCopy(t *testing.T) {
	t.Parallel()
	wk := taskCopies(t)
	rq := &shared.Req{User: access.AsUser("alice")}
	var tasks []wiki.TaskLink
	for _, space := range []string{"garden", "~/alice/home"} {
		tasks = append(tasks, wiki.TaskLink{ID: taskCopyID, Title: "T", Owner: taskCopyOwners[space], Section: "A", Anchor: "a"})
	}
	links := web(wk).linkSections(rq, nil, tasks)[0].Links
	chip := web(wk).sectionTaskChips(rq, tasks)["a"]
	for i, space := range []string{"garden", "~/alice/home"} {
		name := taskCopyID + "@" + space
		if l := links[i]; l.Task != name || !strings.Contains(l.Href, "task="+url.QueryEscape(name)+"&") {
			t.Errorf("%s at the end: %+v", space, l)
		}
		if !strings.Contains(chip, `data-task="`+name+`"`) || !strings.Contains(chip, "task="+url.QueryEscape(name)+"&amp;") {
			t.Errorf("%s at the heading: %s", space, chip)
		}
	}
	sharing := &shared.Req{User: rq.User, Sharing: true}
	if l, chip := web(wk).linkSections(sharing, nil, tasks)[0].Links[0], web(wk).sectionTaskChips(sharing, tasks)["a"]; l.Task != "" || chip == "" || strings.Contains(chip, "data-task") {
		t.Errorf("in sharing mode the tasks still open on the page: %+v, %s", l, chip)
	}
	for _, o := range taskCopyOwners {
		suiteByHand(t, wk, wk.Access.TaskFiles.OpenPath(o), `[{"id":"`+taskCopyID+`","title":"[home](/page/main/index)","created_by":"alice","created_at":"2026-01-01T00:00:00Z"}]`)
	}
	ref := "[[task:" + taskCopyID[:8] + "]]"
	shown := wk.Tasks.ResolveTaskRefs(rq.User, []string{taskCopyID[:8]})[taskCopyID[:8]]
	linksCopy(t, wk, rq, place.TaskRefText(taskCopyID, shown.Owner))
	if all := web(wk).pageLinkedTasks(rq, "main/index", "# Home\n", nil); len(all) != 2 || shown == nil {
		t.Fatalf("without %s: %+v, shown %+v", ref, all, shown)
	}
	if left := web(wk).pageLinkedTasks(rq, "main/index", "# Home\n\n"+ref+"\n", nil); len(left) != 1 || left[0].Owner == shown.Owner {
		t.Errorf("beside %s of %s: %+v, want the other copy alone", ref, shown.Owner, left)
	}
	suiteByHand(t, wk, wk.Access.TaskFiles.OpenPath(taskCopyOwners["~/alice/home"]), "[]")
	linksCopy(t, wk, rq, taskCopyID)
}

// linksCopy: a page's chip of the task taskCopyID and a search's result link it
// by name to rq's user, the search each copy by its own.
func linksCopy(t *testing.T, wk *wiki.Wiki, rq *shared.Req, name string) {
	t.Helper()
	want := "task=" + url.QueryEscape(name) + "&"
	masked, refs := web(wk).maskTaskRefs("[[task:" + taskCopyID[:8] + "]]")
	if chip := web(wk).injectTaskRefs(rq, masked, refs); !strings.Contains(chip, html.EscapeString(want)) {
		t.Errorf("%s's chip: %s, want %s", rq.User.Name, chip, want)
	}
	var found []string
	for _, r := range web(wk).doSearch(rq, "home", nil, 10, false) {
		if href, _ := r["href"].(string); r["type"] == "task" {
			found = append(found, href)
		}
	}
	if !slices.ContainsFunc(found, func(href string) bool { return strings.Contains(href, want) }) || len(slices.Compact(found)) != len(found) {
		t.Errorf("%s's search: %q, want one with %s", rq.User.Name, found, want)
	}
}

// Two spaces' tasks of one id keep a file of one name each. An upload goes to
// the folder of the task it names, by the id alone to none where its sender
// sees both. Each reader is served their own at the one address the tasks'
// texts have, and what a browser kept of the other's, whoever read it there
// before, is never confirmed to them, though theirs is the older file.
func TestEachReaderGetsTheFileOfTheTaskTheySee(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	wikitest.WithGroups(t, wk, nil, "alice:dev,ops", "bob:dev", "carol:ops")
	rel := func(space, name string) string {
		return layouttest.TaskUpload(layouttest.Space(space), taskCopyID, name)
	}
	for _, space := range []string{"dev", "ops"} {
		suiteByHand(t, wk, wk.Access.TaskFiles.OpenPath(taskmodel.SpaceOwner(space)), `[{"id":"`+taskCopyID+`","title":"T","created_at":"2026-01-01T00:00:00Z"}]`)
		suiteByHand(t, wk, filepath.Join(wk.Store.Cfg.Data, rel(space, "scan.txt")), space+"'s scan")
	}
	get := func(who, at string, header http.Header) *httptest.ResponseRecorder {
		r, w := withUser(httptest.NewRequest("GET", at, nil), who), httptest.NewRecorder()
		for k, v := range header {
			r.Header[k] = v
		}
		web(wk).serveUpload(w, r)
		return w
	}
	const byID = "/uploads/_tasks/" + taskCopyID
	if code, said := uploadClaimAsk(wk, "alice", taskCopyID); code != http.StatusConflict || !strings.Contains(said, taskCopyID+"@dev, "+taskCopyID+"@ops") {
		t.Errorf("alice's upload by the id alone: %d %s", code, said)
	}
	if code, at := uploadHrefsPost(t, wk, "alice", "ops.txt", "task", taskCopyID+"@ops"); code != http.StatusOK || at != "/_tasks/files/"+taskCopyID+"/_assets/ops.txt" {
		t.Errorf("alice's upload to ops's: %d %s", code, at)
	}
	for at, want := range map[[2]string]string{
		{"bob", byID + "/ops.txt"}: "", {"bob", byID + "@ops/ops.txt"}: "", {"bob", byID + "@ops/scan.txt"}: "", {"carol", byID + "@ops/ops.txt"}: "bytes of ops.txt",
		{"carol", byID + "/ops.txt"}: "bytes of ops.txt", {"alice", byID + "/ops.txt"}: "bytes of ops.txt", {"alice", byID + "@dev/ops.txt"}: "",
		{"alice", byID + "/late.txt"}: "", {"bob", byID + "/scan.txt"}: "dev's scan", {"alice", byID + "@ops/scan.txt"}: "ops's scan", {"carol", byID + "@dev/scan.txt"}: "",
	} {
		if w := get(at[0], at[1], nil); w.Code != map[bool]int{true: 200, false: 404}[want != ""] || want != "" && w.Body.String() != want {
			t.Errorf("%s gets %s: %d %q, want %q", at[0], at[1], w.Code, w.Body, want)
		}
	}
	if !storetest.KeptWhole() {
		// Of one size and one time: only the folder tells the two files apart.
		old := time.Now().Add(-2 * time.Hour)
		for _, space := range []string{"dev", "ops"} {
			if err := os.Chtimes(filepath.Join(wk.Store.Cfg.Data, rel(space, "scan.txt")), old, old); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, at := range []string{byID + "/scan.txt", "/_tasks/files/" + taskCopyID + "/_assets/scan.txt"} {
		first := get("bob", at, nil)
		tag := first.Header().Get("ETag")
		if tag == "" || first.Header().Get("Last-Modified") != "" {
			t.Errorf("%s: the ETag %q, Last-Modified %q", at, tag, first.Header().Get("Last-Modified"))
		}
		since := time.Now().Add(time.Hour).UTC().Format(http.TimeFormat)
		for _, kept := range []http.Header{{"If-Modified-Since": {since}}, {"If-None-Match": {tag}, "If-Modified-Since": {since}}} {
			if w := get("carol", at, kept); w.Code != http.StatusOK || w.Body.String() != "ops's scan" {
				t.Errorf("%s: carol, whose browser kept dev's file: %d %q", at, w.Code, w.Body)
			}
		}
		if w := get("bob", at, http.Header{"If-None-Match": {tag}}); w.Code != http.StatusNotModified {
			t.Errorf("%s: bob, who has this very file: %d", at, w.Code)
		}
	}
}

// The notes of a task its reader calls by its copy's name show that copy's
// files: an address by the id alone, in markdown as in raw HTML, names the copy
// there, where it has the file. Any other target stays as it was written, and
// so does every one in the texts of a task called by its id.
func TestACopysNotesShowItsOwnFiles(t *testing.T) {
	t.Parallel()
	wk := taskCopies(t)
	for space, names := range map[string][]string{"garden": {"scan.png"}, "~/alice/home": {"scan.png", "home.png"}} {
		for _, name := range names {
			suiteByHand(t, wk, filepath.Join(filepath.Dir(wk.Access.TaskFiles.OpenPath(taskCopyOwners[space])), "files", taskCopyID, "_assets", name), "png")
		}
	}
	const older, byID = "/_tasks/files/" + taskCopyID + "/_assets/", "/uploads/_tasks/" + taskCopyID
	render := func(id, text string) string {
		t.Helper()
		body, err := json.Marshal(map[string][]string{"notes": {text}, "note_tasks": {id}})
		if err != nil {
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		web(wk).apiRenderNotes(w, withUser(httptest.NewRequest("POST", "http://wiki.example/api/render-notes", strings.NewReader(string(body))), "alice"))
		var got struct{ Notes []string }
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || len(got.Notes) != 1 {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
		return got.Notes[0]
	}
	for _, c := range []struct{ space, target, want string }{ // want "": as written
		{"garden", older + "scan.png", byID + "%40garden/scan.png"},
		{"~/alice/home", older + "scan.png?v=1#top", byID + "%40~/alice/home/scan.png?v=1#top"},
		{"~/alice/home", byID + "/home.png", byID + "%40~/alice/home/home.png"},
		{"garden", "http://wiki.example" + older + "scan.png", byID + "%40garden/scan.png"},
		{"garden", older + "home.png", ""},
		{"garden", older + "none.png", ""},
		{"garden", "https://other.example" + older + "scan.png", ""},
		{"garden", "/_tasks/files/0a1b2c3d-0000-4000-8000-0000000000f2/_assets/scan.png", ""},
		{"garden", byID + "@~/alice/home/scan.png", ""},
		{"garden", "/_assets/scan.png", ""},
	} {
		want := cmp.Or(c.want, c.target)
		if got := render(taskCopyID+"@"+c.space, "[l]("+c.target+")\n"); !strings.Contains(got, `href="`+want+`"`) {
			t.Errorf("%s's link to %s: want %s in\n%s", c.space, c.target, want, got)
		}
		if got := render(taskCopyID+"@"+c.space, `<img src="`+c.target+`">`+"\n"); !strings.Contains(c.target, "other.example") && !strings.Contains(got, `src="`+want+`"`) {
			t.Errorf("%s's raw image %s: want %s in\n%s", c.space, c.target, want, got)
		}
	}
	text := "![s](" + older + "scan.png) [r](_assets/scan.png)\n\n<img src='" + older + "scan.png'>\n"
	rq := &shared.Req{User: access.AsUser("alice")}
	from := place.FromOwner(taskCopyOwners["garden"])
	if got := web(wk).renderNotes(rq, []noteText{{text, from, ""}, {text, from, taskCopyID}}, false); got[0] != got[1] || strings.Contains(got[1], "/uploads/") {
		t.Errorf("a task called by its id:\n%s\nof no task:\n%s", got[1], got[0])
	}
	if !storetest.KeptWhole() {
		modetest.Unreadable(t, filepath.Join(filepath.Dir(wk.Access.TaskFiles.OpenPath(taskCopyOwners["garden"])), "files", taskCopyID, "_assets"))
		if got := render(taskCopyID+"@garden", "[l]("+older+"scan.png)"); !strings.Contains(got, byID+"%40garden/scan.png") {
			t.Errorf("where garden's files can't be looked at the link opens the other's:\n%s", got)
		}
	}
}
