package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// unreadSpaceIDs: the ids unreadSpaceTasks' wiki has: mine a task of alice's
// in main with a file, dev one in dev with a file, draft an id alice
// uploaded a file for before the space broke, free one no task has, late
// one a file is sent for afterwards.
type unreadSpaceIDs struct{ mine, dev, draft, free, late string }

// unreadSpaceTasks: a wiki of alice, bob, who alone is in dev, and carol,
// an admin, with unreadSpaceIDs' tasks and files, all in the shared list
// team but dev's.
func unreadSpaceTasks(t *testing.T) (*wiki.Wiki, unreadSpaceIDs) {
	t.Helper()
	wk := wikitest.New(t, map[string]string{"main/m": "# M\n"})
	wikitest.WithGroups(t, wk, nil, "alice", "bob:dev", "carol")
	wk.Store.Settings().Users["carol"].Role = people.RoleAdmin
	storetest.GitOn(t, wk.Store, "dev")
	text := "# A\n"
	wikitest.LandTexts(t, wk, "bob", "Add dev's page", map[string]*string{"dev/a.md": &text})
	ids := unreadSpaceIDs{draft: "0a1b2c3d-0000-4000-8000-0000000000d1", free: "0a1b2c3d-0000-4000-8000-0000000000d2", late: "0a1b2c3d-0000-4000-8000-0000000000d3"}
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		ids.mine = wikitest.NewTask(ph, t, wk, "alice", "Water", false).ID
		ids.dev = wikitest.NewTask(ph, t, wk, "bob", "Ship", false, "list", "dev/general").ID
	})
	for id, who := range map[string]string{ids.mine: "alice", ids.dev: "bob", ids.draft: "alice"} {
		if code, _ := uploadHrefsPost(t, wk, who, "a.txt", "task", id, "new", "1"); code != http.StatusOK {
			t.Fatalf("%s's file for %s: %d", who, id, code)
		}
	}
	return wk, ids
}

// unreadSpaceAsk: what the task API, or for a GET the whole handler,
// answers who; an answer that names dev fails the test.
func unreadSpaceAsk(t *testing.T, wk *wiki.Wiki, who, method, target, body string) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	if method == http.MethodGet {
		w = team15aGet(t, wk, who, target)
	} else {
		mux := http.NewServeMux()
		web(wk).tasksRoutes(mux)
		mux.ServeHTTP(w, withUser(httptest.NewRequest(method, target, strings.NewReader(body)), who))
	}
	if strings.Contains(w.Body.String(), "dev") {
		t.Errorf("%s, %s %s names the space that can't be read: %s", who, method, target, w.Body)
	}
	return w
}

// unreadSpaceMake: who sends a new task in team with the id: the answer's
// code and the id it got.
func unreadSpaceMake(t *testing.T, wk *wiki.Wiki, who, id string) (int, string) {
	t.Helper()
	w := unreadSpaceAsk(t, wk, who, "POST", "/api/tasks", `{"title":"New","list":"team","id":"`+id+`"}`)
	var made struct{ ID string }
	_ = json.Unmarshal(w.Body.Bytes(), &made)
	return w.Code, place.ParseTaskRef(made.ID).ID
}

// unreadSpaceEach runs check on unreadSpaceTasks' wiki for each way dev's
// tasks can't be read: with its whole folder or its _tasks/ alone (in the
// SQLite store a damaged row of its task file; a page's takes nothing from
// the tasks).
func unreadSpaceEach(t *testing.T, check func(t *testing.T, wk *wiki.Wiki, ids unreadSpaceIDs)) {
	t.Helper()
	for name, unread := range map[string]func(t *testing.T, wk *wiki.Wiki){
		"its tasks": func(t *testing.T, wk *wiki.Wiki) { wikitest.TasksUnread(t, wk, "dev", "lists/general/tasks.json") },
		"its folder": func(t *testing.T, wk *wiki.Wiki) {
			wikitest.OnDiskOnly(t, "a space's folder that can't be read")
			wikitest.Unlisted(t, wk, "dev", "dev/a")
		},
	} {
		t.Run(name, func(t *testing.T) {
			wk, ids := unreadSpaceTasks(t)
			unread(t, wk)
			wk.Access.TaskFiles.ForgetParsed()
			check(t, wk, ids)
		})
	}
}

// While dev's tasks can't be read, who isn't in dev, an admin too, still
// makes tasks in the browser: under an id that can't be proved free (a new
// one, and dev's task's) the task gets the server's own, one a file was
// uploaded for keeps its id for its uploader alone. Bob, who is in dev, is
// refused or gets another id too (SQLite's listing leaves the damaged
// row's list out of his write), and nothing is written over dev's list. No
// answer names dev.
func TestNewTasksAreMadePastASpaceWhoseTasksCantBeRead(t *testing.T) {
	t.Parallel()
	unreadSpaceEach(t, func(t *testing.T, wk *wiki.Wiki, ids unreadSpaceIDs) {
		for _, who := range []string{"carol", "alice"} { // carol asks for alice's draft first
			for _, id := range []string{ids.free, ids.dev} {
				if code, got := unreadSpaceMake(t, wk, who, id); code != http.StatusCreated || got == "" || got == id {
					t.Errorf("%s, a task of an id not proved free: %d %q", who, code, got)
				}
			}
			if code, _ := unreadSpaceMake(t, wk, who, ids.mine); code != http.StatusBadRequest {
				t.Errorf("%s, the id of a task that is read: %d", who, code)
			}
			code, got := unreadSpaceMake(t, wk, who, ids.draft)
			if code != http.StatusCreated || (got == ids.draft) != (who == "alice") {
				t.Errorf("%s, the id alice uploaded a file for: %d %q", who, code, got)
			}
		}
		if w := unreadSpaceAsk(t, wk, "carol", "GET", "/_tasks/files/"+ids.draft+"/_assets/a.txt", ""); w.Code != http.StatusOK {
			t.Errorf("the draft's file, its task made: %d", w.Code)
		}
		if code, got := unreadSpaceMake(t, wk, "bob", ids.free); code != http.StatusServiceUnavailable && (code != http.StatusCreated || got == ids.free) {
			t.Errorf("bob, who is in dev: %d %q", code, got)
		}
		w := httptest.NewRecorder()
		mux := http.NewServeMux()
		web(wk).tasksRoutes(mux)
		mux.ServeHTTP(w, withUser(httptest.NewRequest("POST", "/api/tasks", strings.NewReader(`{"title":"Over","list":"dev/general"}`)), "bob"))
		if w.Code < http.StatusBadRequest {
			t.Errorf("a task written into dev's list, which can't be read: %d %s", w.Code, w.Body)
		}
	})
}

// While dev's tasks can't be read, the files of the tasks that can be are
// opened and added to by who sees the task: by its name with its space for
// bob, who is in dev, as another of the id may be there. Refused stay a file
// for a new task, dev's own files and an import, in words that name no space.
func TestTaskFilesOpenPastASpaceWhoseTasksCantBeRead(t *testing.T) {
	t.Parallel()
	unreadSpaceEach(t, func(t *testing.T, wk *wiki.Wiki, ids unreadSpaceIDs) {
		for _, who := range []string{"alice", "bob", "carol"} {
			for id, want := range map[string]int{ids.mine: http.StatusOK, ids.dev: http.StatusNotFound} {
				if w := unreadSpaceAsk(t, wk, who, "GET", "/_tasks/files/"+id+"/_assets/a.txt", ""); w.Code != want {
					t.Errorf("%s, the file of %s: %d, want %d", who, id, w.Code, want)
				}
			}
			uploads := map[string]int{ids.mine: http.StatusOK, ids.dev: http.StatusNotFound, ids.late: http.StatusNotFound}
			if who == "bob" {
				uploads = map[string]int{ids.mine: http.StatusConflict, ids.dev: http.StatusConflict, ids.late: http.StatusConflict}
				if code, _ := uploadHrefsPost(t, wk, who, "named.txt", "task", ids.mine+"@main"); code != http.StatusOK {
					t.Errorf("bob, a file for main's task by its name: %d", code)
				}
			}
			for id, want := range uploads {
				if code, _ := uploadHrefsPost(t, wk, who, who+".txt", "task", id, "new", "1"); code != want {
					t.Errorf("%s, a file more for %s: %d, want %d", who, id, code, want)
				}
			}
			file := `{"file":{"zone_tasks":1,"tasks":[{"id":"` + ids.free + `","title":"Back","created_at":"2026-01-01T00:00:00Z"}]},"list":"team"}`
			if w := unreadSpaceAsk(t, wk, who, "POST", "/api/tasks/import", file); w.Code != http.StatusServiceUnavailable {
				t.Errorf("%s, an import: %d %s", who, w.Code, w.Body)
			}
		}
		// alice's id claimed before stays hers, one refused a file is claimed by no one.
		for id, kept := range map[string]bool{ids.draft: true, ids.late: false} {
			if code, got := unreadSpaceMake(t, wk, "alice", id); code != http.StatusCreated || (got == id) != kept {
				t.Errorf("alice, a new task of %s: %d %q, want it kept %v", id, code, got, kept)
			}
		}
	})
}

// A claim of a new task's id ends as any task of that id is written,
// whoever writes it: made from an import and moved into dev, imported
// there by another, or brought back by an undo from Changes. While dev's
// tasks can't be read then, alice, who had claimed the id and isn't in dev,
// gets another id for her new task, never that of dev's.
func TestAClaimEndsWithATaskOfItsIdWrittenAnyWay(t *testing.T) {
	t.Parallel()
	const id = "0a1b2c3d-0000-4000-8000-0000000000e1"
	do := func(t *testing.T, wk *wiki.Wiki, who, method, target, body string) string {
		t.Helper()
		mux := http.NewServeMux()
		web(wk).tasksRoutes(mux)
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, withUser(httptest.NewRequest(method, target, strings.NewReader(body)), who))
		return w.Body.String()
	}
	claim := func(t *testing.T, wk *wiki.Wiki, id string) {
		t.Helper()
		if _, err := wk.Shared.TaskUploadPlace(access.AsUser("alice"), id, true); err != nil {
			t.Fatal("alice doesn't claim the id")
		}
	}
	for name, write := range map[string]func(t *testing.T, wk *wiki.Wiki) string{
		"imported and moved": func(t *testing.T, wk *wiki.Wiki) string {
			wikitest.WithGroups(t, wk, nil, "alice:dev", "bob:dev", "carol")
			if code, _ := uploadHrefsPost(t, wk, "alice", "a.txt", "task", id, "new", "1"); code != http.StatusOK {
				t.Fatalf("alice's file: %d", code)
			}
			do(t, wk, "alice", "POST", "/api/tasks/import", `{"file":{"zone_tasks":1,"tasks":[{"id":"`+id+`","title":"Planted","private":true,"created_at":"2026-01-01T00:00:00Z"}]}}`)
			var asked struct{ Confirm string }
			_ = json.Unmarshal([]byte(do(t, wk, "alice", "PUT", "/api/tasks/"+id, `{"list":"dev/general"}`)), &asked)
			do(t, wk, "alice", "PUT", "/api/tasks/"+id, `{"list":"dev/general","confirm":"`+asked.Confirm+`"}`)
			wikitest.WithGroups(t, wk, nil, "alice", "bob:dev", "carol")
			return id
		},
		"imported by another": func(t *testing.T, wk *wiki.Wiki) string {
			claim(t, wk, id)
			do(t, wk, "bob", "POST", "/api/tasks/import", `{"file":[{"id":"`+id+`","title":"Plan"}],"list":"dev/general"}`)
			return id
		},
		"undone from Changes": func(t *testing.T, wk *wiki.Wiki) string {
			var made string
			wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
				made = wikitest.NewTask(ph, t, wk, "bob", "Plan", false, "list", "dev/general").ID
			})
			do(t, wk, "bob", "DELETE", "/api/tasks/"+made, "")
			claim(t, wk, made)
			entries, err := wk.Content.WikiChanges(access.AsUser("bob"), wiki.ChangesOf{}, 1)
			if err != nil || len(entries) == 0 {
				t.Fatal(entries, err)
			}
			w := postForm(underPagesLock(web(wk), web(wk).undoChangesRoute), "bob", "/changes/undo", "main/p", url.Values{"sha": {entries[0].Sha.String()}})
			if w.Code != http.StatusSeeOther {
				t.Fatalf("the undo: %d %s", w.Code, w.Body)
			}
			return made
		},
	} {
		t.Run(name, func(t *testing.T) {
			wk, _ := unreadSpaceTasks(t)
			x := write(t, wk)
			if task := wk.Access.TaskFiles.Find(x); task == nil || task.Owner != taskmodel.SpaceOwner("dev") {
				t.Fatalf("no task of the id in dev: %+v", task)
			}
			wikitest.TasksUnread(t, wk, "dev", "lists/general/tasks.json")
			wk.Access.TaskFiles.ForgetParsed()
			if code, got := unreadSpaceMake(t, wk, "alice", x); code != http.StatusCreated || got == x {
				t.Errorf("alice's new task with the id of dev's: %d %q", code, got)
			}
		})
	}
}

// An upload refused for its name, or as no file at all, claims no id of a
// new task.
func TestARefusedUploadClaimsNoId(t *testing.T) {
	t.Parallel()
	wk, _ := unreadSpaceTasks(t)
	const id = "0a1b2c3d-0000-4000-8000-0000000000e2"
	if code, _ := uploadHrefsPost(t, wk, "alice", "a.txt", "task", id, "new", "1", "filename", ".git"); code != http.StatusBadRequest {
		t.Errorf("a file named .git: %d", code)
	}
	if _, err := wk.Shared.TaskUploadPlace(access.AsUser("bob"), id, true); err != nil {
		t.Error("the id is alice's after a refused upload")
	}
}

// A task view's reads say in a header whether they left something out that
// the user sees, and a page's own tasks beside them ("part"): each by the
// files it reads, so a file of closed tasks isn't told with the open ones;
// only to bob, who is in dev, and no longer once the file can be read again,
// though it is the same file as before. An export, a backup, is refused
// instead, but one of a list whose lists and every task could be read;
// alice's and carol's is the one of a whole wiki.
func TestTaskViewsSayThatTheyLackTasks(t *testing.T) {
	t.Parallel()
	wikitest.OnDiskOnly(t, "a file of a space's tasks that can't be read")
	open := []string{"/api/tasks", "/api/tasks?with=order&list=mine", "/api/tasks?list=team"}
	news := []string{"/api/tasks?updates=1"}
	closed := []string{"/api/tasks/closed", "/api/tasks/closed?limit=5", "/api/tasks/closed?limit=5&list=team", "/api/tasks/closed-years", "/api/tasks/closed-count?list=team"}
	scoped := closed[1:] // read by their list, so by the lists too
	exports := []string{"", "?list=dev/general", "?list=dev/nosuch", "?list=nosuch", "?lists=team|dev/general", "?list=mine", "?tag=x", "?assignee=none", "?list=team"}
	exportedAt := regexp.MustCompile(`"exported_at": ?"[^"]*"`)
	for file, told := range map[string][]string{
		"lists/general/tasks.json":  slices.Concat(open, news),
		"lists/general/closed.json": slices.Concat(news, closed),
		"lists.json":                slices.Concat(open, news, scoped),
	} {
		t.Run(file, func(t *testing.T) {
			wk, ids := unreadSpaceTasks(t)
			if file == "lists/general/closed.json" {
				done := httptest.NewRecorder()
				mux := http.NewServeMux()
				web(wk).tasksRoutes(mux)
				mux.ServeHTTP(done, withUser(httptest.NewRequest("PUT", "/api/tasks/"+ids.dev, strings.NewReader(`{"completed":true}`)), "bob"))
				if done.Code != http.StatusOK {
					t.Fatalf("closing dev's task: %d %s", done.Code, done.Body)
				}
			}
			path := filepath.Join(wk.Access.TaskFiles.Dir(taskmodel.SpaceOwner("dev")), filepath.FromSlash(file))
			export := func(who, query string) *httptest.ResponseRecorder {
				return team15aGet(t, wk, who, "/api/tasks/export"+query)
			}
			whole := map[string]string{}
			for _, who := range []string{"alice", "bob", "carol"} {
				for _, query := range exports {
					whole[who+query] = exportedAt.ReplaceAllString(export(who, query).Body.String(), "")
				}
			}
			if !strings.Contains(whole["bob?list=dev/general"], ids.dev) || strings.Contains(whole["alice"], ids.dev) {
				t.Fatalf("exports of a whole wiki: %s, %s", whole["bob?list=dev/general"], whole["alice"])
			}
			check := func(when string, unread bool) {
				t.Helper()
				for _, who := range []string{"alice", "bob", "carol"} {
					for _, target := range slices.Concat(open, news, closed) {
						want := unread && who == "bob" && slices.Contains(told, target)
						if w := team15aGet(t, wk, who, target); w.Code != http.StatusOK || (w.Header().Get("Zone-Tasks-Part") == "1") != want {
							t.Errorf("%s, %s, %s: %d, told %q, want %v", when, who, target, w.Code, w.Header().Get("Zone-Tasks-Part"), want)
						}
					}
					for _, query := range exports {
						w := export(who, query)
						if unread && who == "bob" && (file != "lists.json" || query != "?list=team") {
							brokenPastRefused(t, w)
							if w.Header().Get("Content-Disposition") != "" {
								t.Errorf("%s, export%s: a refusal as a file", when, query)
							}
						} else if got := exportedAt.ReplaceAllString(w.Body.String(), ""); w.Code != http.StatusOK || got != whole[who+query] {
							t.Errorf("%s, %s, export%s: %d %.300s", when, who, query, w.Code, got)
						}
					}
					for page, as := range map[string]string{"/tasks": open[0], "/tasks?list=team": open[2], "/updates": news[0]} {
						want := unread && who == "bob" && slices.Contains(told, as)
						if body := team15aGet(t, wk, who, page).Body.String(); strings.Contains(body, `"part":true`) != want {
							t.Errorf("%s, %s, %s: told %v, want %v", when, who, page, !want, want)
						} else if page == "/updates" && want && !strings.Contains(body, `id="updates-clear" hidden`) {
							t.Errorf("%s: bob is told that he is all caught up", when)
						}
					}
				}
			}
			if err := os.Chmod(path, 0); err != nil {
				t.Fatal(err)
			}
			wk.Access.TaskFiles.ForgetParsed()
			check("unread", true)
			if err := os.Chmod(path, 0o600); err != nil {
				t.Fatal(err)
			}
			check("read again", false)
		})
	}
}
