package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/shared"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// followKeptWeb: alice follows the shared list team, with bob's tasks one
// and two in it; the space dev has the list devs.
func followKeptWeb(t *testing.T) (wk *wiki.Wiki, one, two string) {
	t.Helper()
	wk = wikitest.New(t, map[string]string{"main/a": "# A\n"})
	wikitest.WithGroups(t, wk, nil, "alice:dev", "bob:dev")
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := wk.Tasks.CreateListOp(ph, access.AsUser("alice"), "team", false, false, "", ""); err != nil {
			t.Fatal(err)
		}
		if _, err := wk.Tasks.CreateListOp(ph, access.AsUser("alice"), "devs", false, false, "dev", ""); err != nil {
			t.Fatal(err)
		}
	})
	if _, err := wk.Tasks.FollowListOp(access.AsUser("alice"), "team", true); err != nil {
		t.Fatal(err)
	}
	var ids [2]string
	for i, title := range []string{`"One"`, `"Two"`} {
		task, err := wk.Tasks.CreateTask(access.AsUser("bob"), jsonobj.Obj{"title": json.RawMessage(title), "list": json.RawMessage(`"team"`)}, "Add task")
		if err != nil {
			t.Fatal(err)
		}
		ids[i] = task.ID
	}
	return wk, ids[0], ids[1]
}

// followKeptAsk: alice's request, answered by the whole server.
func followKeptAsk(t *testing.T, wk *wiki.Wiki, method, target, contentType, body string) *httptest.ResponseRecorder {
	t.Helper()
	return sessionDo(web(wk).NewHandler(), gateSession(t, wk, "alice"), method, target, contentType, strings.NewReader(body))
}

// followKeptBreak: alice's watch file can't be read (a link that leads to
// itself), as at a start.
func followKeptBreak(t *testing.T, wk *wiki.Wiki) {
	t.Helper()
	path := wk.Shared.WatchPath("alice")
	if err := errors.Join(os.Remove(path), os.Symlink(path, path)); err != nil {
		t.Fatal(err)
	}
	wk.Shared.WatchStore.By = nil
}

// A batch whose second task is refused, or asks first (a move to another
// space), writes nothing: the first's follow and look are as they were.
func TestABatchNotMadeKeepsNoFollowAndNoLook(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		rest string
		code int
		said string
	}{
		"refused": {`"start_date": "garbage"`, http.StatusBadRequest, "Invalid date format"},
		"asks":    {`"list": "DEVS"`, http.StatusConflict, `"confirm"`},
	} {
		t.Run(name, func(t *testing.T) {
			wk, one, two := followKeptWeb(t)
			rest := c.rest
			for ref, l := range wk.Tasks.TaskLists(access.AsUser("alice")) {
				if l.Name == "devs" {
					rest = strings.ReplaceAll(rest, "DEVS", ref)
				}
			}
			batch := func(follow string) {
				w := followKeptAsk(t, wk, "POST", "/api/tasks/batch-update", "application/json",
					`{"tasks": [{"id": "`+one+`", "follow": `+follow+`}, {"id": "`+two+`", `+rest+`}]}`)
				if w.Code != c.code || !strings.Contains(w.Body.String(), c.said) {
					t.Fatalf("%d %s, want %d", w.Code, w.Body, c.code)
				}
			}
			batch("false")
			if got := wk.Shared.WatchesOf("alice").Unfollowed; len(got) != 0 {
				t.Errorf("unfollowed %v", got)
			}
			if _, err := wk.Tasks.FollowListOp(access.AsUser("alice"), "team", false); err != nil {
				t.Fatal(err)
			}
			batch("true")
			if _, err := os.Stat(wk.Tasks.SeenPath("alice")); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("a look was noted: %v", err)
			}
		})
	}
}

// An Unfollow that couldn't be kept is answered as that, never as done nor
// as the task's change failed, by each door: one task's write, a batch,
// an assistant's tool. The task's own change is saved.
func TestAnUnfollowNotKeptIsSaidByEachDoor(t *testing.T) {
	t.Parallel()
	wk, one, two := followKeptWeb(t)
	followKeptBreak(t, wk)
	said := func(door, body string) {
		if !strings.HasPrefix(body, "Whether you follow the task wasn't kept") || !strings.Contains(body, "Anything else you changed is saved") {
			t.Errorf("%s: %s", door, body)
		}
	}
	for target, body := range map[string]string{
		"/api/tasks/" + one:       `{"follow": false, "title": "Uno"}`,
		"/api/tasks/batch-update": `{"tasks": [{"id": "` + two + `", "follow": false, "title": "Due"}]}`,
	} {
		method := "PUT"
		if strings.HasSuffix(target, "batch-update") {
			method = "POST"
		}
		w := followKeptAsk(t, wk, method, target, "application/json", body)
		var got map[string]string
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != http.StatusInternalServerError {
			t.Errorf("%s: %d %s", target, w.Code, w.Body)
		}
		said(target, got["error"])
	}
	_, err := web(wk).callMCPTool(withUser(httptest.NewRequest("POST", "/mcp", nil), "alice"), "update_task",
		jsonobj.Obj{"id": json.RawMessage(`"` + one + `"`), "follow": json.RawMessage("false"), "title": json.RawMessage(`"Un"`)})
	if err == nil {
		t.Fatal("the tool says it is done")
	}
	said("update_task", err.Error())
	titles := followKeptAsk(t, wk, "GET", "/api/tasks?list=team", "", "").Body.String()
	if !strings.Contains(titles, `"Un"`) || !strings.Contains(titles, `"Due"`) {
		t.Errorf("the tasks' own changes are lost: %s", titles)
	}
}

// A list's follow and a page's watch that couldn't be kept are a 500, and
// an assistant's tool error, that nothing was changed.
func TestAWatchNotKeptIsSaid(t *testing.T) {
	t.Parallel()
	wk, _, _ := followKeptWeb(t)
	followKeptBreak(t, wk)
	for target, form := range map[string]url.Values{
		"/tasks/follow-list": {"list": {"team"}, "follow": {"0"}},
		"/watch":             {"page": {"main/a"}},
	} {
		w := followKeptAsk(t, wk, "POST", target, "application/x-www-form-urlencoded", form.Encode())
		if w.Code != http.StatusInternalServerError || strings.TrimSpace(w.Body.String()) != wiki.MsgNothingChanged.With().String() {
			t.Errorf("%s: %d %s", target, w.Code, w.Body)
		}
	}
	for _, slug := range []string{"#team", "main/a"} {
		_, err := web(wk).callMCPTool(withUser(httptest.NewRequest("POST", "/mcp", nil), "alice"), "watch_page",
			jsonobj.Obj{"slug": json.RawMessage(`"` + slug + `"`), "watch": json.RawMessage("true")})
		if err == nil || !strings.HasPrefix(err.Error(), "nothing was changed: ") {
			t.Errorf("watch_page %s: %v", slug, err)
		}
	}
}

// Mark read and Mark unread on Updates whose watch file can't be read, or
// can't be written, aren't answered as done, and leave the news as it was.
func TestAMarkOnUpdatesNotKeptIsSaid(t *testing.T) {
	t.Parallel()
	for how, stop := range map[string]func(t *testing.T, wk *wiki.Wiki){
		"unread": followKeptBreak,
		"unwritten": func(t *testing.T, wk *wiki.Wiki) { // a folder in the file's place
			path := wk.Shared.WatchPath("alice")
			if err := errors.Join(os.Remove(path), os.MkdirAll(path+"/x", 0o755)); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(how, func(t *testing.T) {
			wk, _, _ := followKeptWeb(t)
			now := fmt.Sprintf(`"at": %d`, wk.Shared.Now().Unix())
			if err := os.WriteFile(wk.Shared.WatchPath("alice"), []byte(`{"watch": {}, "mentions": {"main/a": {`+now+`, "by": "bob"}},
				"read": {`+now+`, "mentions": {"main/b": {`+now+`, "by": "bob"}}},
				"asks": {"garden/carol": {`+now+`}, "garden/dan": {`+now+`, "read": true}}}`), 0o600); err != nil {
				t.Fatal(err)
			}
			wk.Shared.WatchStore.By = nil // read as at a start
			if w := wk.Shared.WatchesOf("alice"); len(w.Mentions) != 1 || len(w.Asks) != 2 || w.Read == nil {
				t.Fatalf("not read: %+v", w)
			}
			stop(t, wk)
			before := wk.Shared.WatchesOf("alice")
			for _, c := range []struct{ target, form string }{
				{"/updates/read", "mention=main/a&ask=garden/carol&watched=main/a"}, {"/updates/read", "mention=main/a"}, {"/updates/read", "ask=garden/carol"},
				{"/updates/unread", "mention=main/b"}, {"/updates/unread", "ask=garden/dan"},
			} {
				w := followKeptAsk(t, wk, "POST", c.target, "application/x-www-form-urlencoded", c.form)
				if w.Code != http.StatusInternalServerError || !strings.HasPrefix(w.Body.String(), "Not saved: what you marked wasn't all kept") /* js/pagewrite.js shows a 500 that begins so */ {
					t.Errorf("%s %s: %d %s", c.target, c.form, w.Code, w.Body)
				}
			}
			if got := wk.Shared.WatchesOf("alice"); !reflect.DeepEqual(got, before) {
				t.Errorf("it counts: %+v, was %+v", got, before)
			}
		})
	}
	// The watched pages' news, by its own route and by Updates', and the guides'.
	wk, _, _ := followKeptWeb(t)
	followKeptBreak(t, wk)
	for _, c := range []struct{ target, form string }{{"/watch/read", ""}, {"/updates/read", "watched=main/a"}, {"/updates/unread", "watched=main/a"},
		{"/updates/read", "guide=0@main/wiki-guide"}, {"/updates/unread", "guide=0@main/wiki-guide"}} {
		if w := followKeptAsk(t, wk, "POST", c.target, "application/x-www-form-urlencoded", c.form); w.Code != http.StatusInternalServerError {
			t.Errorf("%s %s: %d %s", c.target, c.form, w.Code, w.Body)
		}
	}
}
