package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// landingSaidWiki: a wiki whose task writes land and then fail with
// fail, whose text names where on the server the old files are kept, as
// a take-back's does (gitstore's keptFolder); and that path.
func landingSaidWiki(t *testing.T, fail error) (*wiki.Wiki, string) {
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice")
	kept := filepath.Join(wk.Store.Cfg.Data, ".zone", "aside", "kept-7")
	land := wk.Access.TaskFiles.Land
	wk.Access.TaskFiles.Land = func(user string, message commitwords.Subject, in taskfiles.PartWords, tasks taskfiles.Touches, l storage.Landing) (storage.Landed, error) {
		d, err := land(user, message, in, tasks, l)
		if err == nil {
			err = fmt.Errorf("%w: disk full; taking back: denied; the old files set aside are kept in %s", fail, kept)
		}
		return d, err
	}
	return wk, kept
}

// A task write the store placed but took back only in part says "saved in
// part" through the task API and an assistant's tool, one placed and not
// committed "not committed to the history", and neither names the folder on
// the server the store's own error names.
func TestATaskWriteThatFailedAfterPlacingSaysWhatItSaved(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		fail error
		said string
	}{
		{storage.ErrTakeBack, savedInPart},
		{storage.ErrNotCommitted, savedNotCommitted},
		{fmt.Errorf("%w: %w", storage.ErrTakeBack, storage.ErrPutBack), putBackInPart},
	} {
		t.Run(c.said, func(t *testing.T) {
			wk, kept := landingSaidWiki(t, c.fail)
			mux := http.NewServeMux()
			web(wk).tasksRoutes(mux)
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, withUser(httptest.NewRequest("POST", "/api/tasks", strings.NewReader(`{"title": "Sow the beans"}`)), "alice"))
			var got map[string]string
			if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != http.StatusInternalServerError || got["error"] != c.said {
				t.Errorf("the API: %d %s", w.Code, w.Body)
			}
			_, err := web(wk).callMCPTool(withUser(httptest.NewRequest("POST", "/mcp", nil), "alice"), "create_task",
				jsonobj.Obj{"title": json.RawMessage(`"Plant the peas"`)})
			if err == nil || !strings.HasPrefix(err.Error(), c.said) || strings.Contains(c.said, "not committed") == (c.said == putBackInPart) {
				t.Errorf("the tool: %v", err)
			}
			for _, said := range []string{w.Body.String(), fmt.Sprint(err)} {
				if strings.Contains(said, kept) || strings.Contains(said, "kept-7") {
					t.Errorf("names the server's folder: %s", said)
				}
			}
		})
	}
}

// The settings dialog's and New list…'s writes, placed by the store and not
// finished, say so as every task write does, not that nothing was saved: a
// second try would then meet the list already there, or changed settings.
func TestATaskSettingOrNewListPlacedSaysWhatItSaved(t *testing.T) {
	t.Parallel()
	for route, body := range map[string]string{
		"/api/tasks/settings": `{"mine": true, "was": "view=Today", "set": {"view": "open"}}`,
		"/api/tasks/lists":    `{"name": "seeds"}`,
	} {
		for fail, want := range map[error]string{storage.ErrTakeBack: savedInPart, storage.ErrNotCommitted: savedNotCommitted} {
			wk, _ := landingSaidWiki(t, fail)
			mux := http.NewServeMux()
			web(wk).tasksRoutes(mux)
			w := httptest.NewRecorder()
			mux.ServeHTTP(w, withUser(httptest.NewRequest("POST", route, strings.NewReader(body)), "alice"))
			var got map[string]string
			if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != http.StatusInternalServerError || got["error"] != want {
				t.Errorf("%s: %d %s, want %q", route, w.Code, w.Body, want)
			}
		}
	}
}

// A new list whose name is taken is refused in {"error": …}, as every 400
// of the task API is.
func TestANewListOfATakenNameIsRefusedInJSON(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice")
	mux := http.NewServeMux()
	web(wk).tasksRoutes(mux)
	var w *httptest.ResponseRecorder
	for range 2 {
		w = httptest.NewRecorder()
		mux.ServeHTTP(w, withUser(httptest.NewRequest("POST", "/api/tasks/lists", strings.NewReader(`{"name": "seeds"}`)), "alice"))
	}
	var got map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != http.StatusBadRequest || got["error"] != "There is a list #seeds already" {
		t.Errorf("%d %s", w.Code, w.Body)
	}
}

// A list made whose pin the user's own home refused, not made yet, is
// saved in part, in the task API's words and the form's: never the
// refusal of the pin alone, that nothing was written.
func TestANewListWhosePinIsRefusedIsSavedInPart(t *testing.T) {
	t.Parallel()
	wk, _ := wikitest.ProbeWiki(t)
	d := &heldBackWiki{t: t, wk: wk, h: web(wk).NewHandler(), cookie: gateSession(t, wk, "carol").String()}
	w := d.json("/api/tasks/lists", `{"name": "porch"}`)
	if _, made := wk.Tasks.TaskLists(access.AsUser("carol"))["porch"]; !made {
		t.Fatalf("no list: %d %s", w.Code, w.Body)
	}
	var got map[string]string
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != http.StatusInternalServerError || got["error"] != savedInPart {
		t.Errorf("%d %s, want %q", w.Code, w.Body, savedInPart)
	}
	_, err := web(wk).callMCPTool(withUser(httptest.NewRequest("POST", "/mcp", nil), "carol"), "create_task_list",
		jsonobj.Obj{"name": json.RawMessage(`"shed"`), "space": json.RawMessage(`"main"`)})
	if err != nil { // no pin to refuse: an assistant's list isn't pinned while none is
		t.Errorf("the tool: %v", err)
	}
	// New list…'s form says it too, never back to the dialog.
	w = d.form("/tasks/new-list", url.Values{"name": {"attic"}})
	if _, made := wk.Tasks.TaskLists(access.AsUser("carol"))["attic"]; !made || w.Code != http.StatusInternalServerError || strings.TrimSpace(w.Body.String()) != savedInPart {
		t.Errorf("the form: made %v, %d %s, want %q", made, w.Code, w.Body, savedInPart)
	}
}

// What was saved is said before why the rest wasn't, a refusal or a file
// that can't be read: either alone says that nothing was.
func TestTasksRouteSaysWhatWasSavedBeforeWhyTheRestWasNot(t *testing.T) {
	t.Parallel()
	for _, why := range []error{taskfiles.ErrCorrupt, tasksyntax.ErrEmbedChanged} {
		err := pagefiles.MadeInPart("made", pagefiles.WriteFailed("not saved", why))
		w := httptest.NewRecorder()
		tasksRoute(func(http.ResponseWriter, *http.Request) error { return err })(w, httptest.NewRequest("POST", "/api/tasks/lists", nil))
		if w.Code != http.StatusInternalServerError || !strings.Contains(w.Body.String(), "Saved in part") {
			t.Errorf("%v: %d %s", why, w.Code, w.Body)
		}
	}
}

// All tasks' settings, the shared lists' file unreadable: 503 whatever the
// dialog showed, never "changed meanwhile", and the file stays as it is.
func TestAllTasksSettingsOfAnUnreadRegistry(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice")
	wk.Store.Settings().Users["alice"].Role = people.RoleAdmin
	path := wk.Access.TaskFiles.ListsPath(taskmodel.SharedOwner())
	broken := "{nonsense"
	rel, err := filepath.Rel(wk.Store.Cfg.Data, path)
	if err != nil {
		t.Fatal(err)
	}
	wikitest.LandTexts(t, wk, "alice", "Break", map[string]*string{filepath.ToSlash(rel): &broken})
	mux := http.NewServeMux()
	web(wk).tasksRoutes(mux)
	for _, was := range []string{"", "view=open"} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, withUser(httptest.NewRequest("POST", "/api/tasks/settings", strings.NewReader(`{"all": true, "was": "`+was+`", "set": {"group": "day"}}`)), "alice"))
		if w.Code != http.StatusServiceUnavailable || suiteStoreText(t, wk, path) != broken {
			t.Errorf("was %q: %d %s", was, w.Code, w.Body)
		}
	}
}

// listsNotSavedSaid: what an assistant's tool says of a list op whose
// landing the store refused before anything was placed.
const listsNotSavedSaid = "the change of the lists is not saved (Zonewiki's log says why)."

// A list renamed by an assistant whose own landing fails on a full disk
// (the store's error names the temporary file's path on the server):
// nothing is written before the landing, so nothing is saved, and the
// tool says so in the settled words (listsLanded), never the store's
// text or the path.
func TestARenameTaskListOnAFullDiskSaysNoPath(t *testing.T) {
	wikitest.OnDiskOnly(t, "a full disk under a temporary file's sync")
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice")
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := wk.Tasks.CreateListOp(ph, access.Asker{Name: "alice"}, "shop", false, false, "", ""); err != nil {
			t.Fatal(err)
		}
	})
	sv := web(wk)
	call := func(tool string, args jsonobj.Obj) error {
		_, err := sv.callMCPTool(withUser(httptest.NewRequest("POST", "/mcp", nil), "alice"), tool, args)
		return err
	}
	if err := call("create_task", jsonobj.Obj{"title": json.RawMessage(`"Beans"`), "list": json.RawMessage(`"shop"`)}); err != nil {
		t.Fatal(err)
	}
	wikitest.FailingSync(t, func(path string) bool {
		return strings.Contains(path, "market") && strings.Contains(filepath.Base(path), ".tmp-")
	})
	err := call("rename_task_list", jsonobj.Obj{"list": json.RawMessage(`"shop"`), "new_name": json.RawMessage(`"market"`)})
	if err == nil || err.Error() != listsNotSavedSaid || strings.Contains(err.Error(), wk.Store.Cfg.Data) {
		t.Errorf("the tool: %v", err)
	}
}

// A page write by an assistant whose commit fails says the same words as
// a task write's, not git's or the store's text; and that strangers read the
// page, where a share link shows it.
func TestAPageWriteNotCommittedSaysTheTaskWritesWords(t *testing.T) {
	wikitest.OnDiskOnly(t, "git's commit failing")
	wk := wikitest.ImportOpWiki(t)
	call := func(tool string, args jsonobj.Obj) error {
		_, err := web(wk).callMCPTool(withUser(httptest.NewRequest("POST", "/mcp", nil), "alice"), tool, args)
		return err
	}
	wikitest.FailingGit(t, "commit")
	err := call("append_to_page", jsonobj.Obj{"slug": json.RawMessage(`"main/index"`), "content": json.RawMessage(`"More."`)})
	if err == nil || err.Error() != savedNotCommitted {
		t.Errorf("the tool: %v", err)
	}
	wk.Store.Cfg.ShareLinks = true
	wikitest.Share(t, wk, "alice", "main/new", 7)
	err = call("write_page", jsonobj.Obj{"slug": json.RawMessage(`"main/new"`), "content": json.RawMessage(`"# New"`)})
	if err == nil || err.Error() != savedNotCommitted+"\nStrangers with a link read this page." {
		t.Errorf("the tool, of a page open by link: %v", err)
	}
}

// A replacement that landed in one space and was refused in the next says
// that strangers read what landed, beside the refusal.
func TestAReplacementRefusedInPartSaysWhoReadsWhatLanded(t *testing.T) {
	wikitest.OnDiskOnly(t, "a page changed by hand")
	wk := wikitest.ImportOpWiki(t)
	wk.Store.Cfg.ShareLinks = true
	one := "# P\n\nfoo\n"
	for _, rel := range []string{"dev/p.md", "main/p.md"} {
		wikitest.LandTexts(t, wk, "alice", "Create", map[string]*string{rel: &one})
	}
	wikitest.Share(t, wk, "alice", "dev/p", 7)
	wikitest.AtNextCommit(wk, func() { // as dev lands
		if err := os.WriteFile(filepath.Join(wk.Store.Cfg.Data, "main", "p.md"), []byte("# P\n\nfoo by hand\n"), 0o644); err != nil {
			t.Error(err)
		}
	})
	_, err := web(wk).callMCPTool(withUser(httptest.NewRequest("POST", "/mcp", nil), "alice"), "replace_in_pages",
		jsonobj.Obj{"find": json.RawMessage(`"foo"`), "replace": json.RawMessage(`"bar"`), "dry_run": json.RawMessage(`false`)})
	if said := fmt.Sprint(err); !strings.HasPrefix(said, "Replaced in dev and committed there") || !strings.HasSuffix(said, "\nStrangers with a link read this page.") {
		t.Errorf("answered %s", said)
	}
}

// A page write by an assistant refused part way, nothing changed (a text
// not in git yet that couldn't be committed first), says what it left,
// not the commit's error, git's text (which may name a path on the server).
func TestAPageWriteRefusedPartWaySaysNoPath(t *testing.T) {
	wikitest.OnDiskOnly(t, "a page's text not in git yet, and git's commit failing")
	wk := wikitest.ImportOpWiki(t)
	if err := os.WriteFile(filepath.Join(wk.Store.Cfg.Data, "main", "index.md"), []byte("# Home\n\nOnly on disk.\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	wikitest.FailingGit(t, "commit")
	_, err := web(wk).callMCPTool(withUser(httptest.NewRequest("POST", "/mcp", nil), "alice"), "append_to_page",
		jsonobj.Obj{"slug": json.RawMessage(`"main/index"`), "content": json.RawMessage(`"More."`)})
	if err == nil || strings.Contains(err.Error(), "failing on purpose") || err.Error() == savedNotCommitted {
		t.Errorf("the tool: %v", err)
	}
}

// landingSaid reads every branch of a joined error: a WriteError of a
// change not made beside one placed and not committed still says what
// was saved; what a change not made wraps stays its own.
func TestLandingSaidReadsEveryBranchOfAJoinedError(t *testing.T) {
	t.Parallel()
	notMade := pagefiles.WriteFailed("nothing was changed", storage.ErrNotCommitted)
	for _, c := range []struct {
		err  error
		said string
	}{
		{errors.Join(notMade, storage.ErrNotCommitted), savedInPart}, // one change not made beside one placed
		{errors.Join(pagefiles.NotCommitted(errors.New("hook")), storage.ErrNotCommitted), savedNotCommitted},
		{errors.Join(notMade, fmt.Errorf("move: %w", storage.ErrTakeBack)), savedInPart},
		{errors.Join(pagefiles.NotCommitted(errors.New("hook")), storage.ErrTakeBack), savedInPart},
		{pagefiles.MadeInPart("the rest at the next start", storage.ErrNotCommitted), savedInPart},
		{errors.Join(notMade, errors.New("disk full")), ""},
		{notMade, ""},
	} {
		if said, ok := landingSaid(c.err); said != c.said || ok != (c.said != "") {
			t.Errorf("%v: %q %v, want %q", c.err, said, ok, c.said)
		}
	}
}

// An assistant's create_task whose task is placed and not committed is
// told which task it made, so a retry finds it rather than making it
// twice.
func TestASavedCreateTaskNamesTheTaskItMade(t *testing.T) {
	t.Parallel()
	wk, _ := landingSaidWiki(t, storage.ErrNotCommitted)
	_, err := web(wk).callMCPTool(withUser(httptest.NewRequest("POST", "/mcp", nil), "alice"), "create_task",
		jsonobj.Obj{"title": json.RawMessage(`"Plant the peas"`)})
	var id string
	for _, task := range wk.Access.TaskFiles.Open(access.Asker{Name: "alice"}) {
		if task.Title == "Plant the peas" {
			id = task.ID
		}
	}
	if id == "" || err == nil || !strings.HasPrefix(err.Error(), savedNotCommitted) || !strings.Contains(err.Error(), id) {
		t.Errorf("the tool's answer doesn't name the task made (%q): %v", id, err)
	}
}
