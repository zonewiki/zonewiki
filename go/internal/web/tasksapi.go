// The tasks API: the /api/tasks routes. Each reads its request and answers.
// The writes of one task (create, change, comment, tag, delete) are in
// tasks.go, which the MCP tools share, and so are moves in the manual order
// (tasklogic.PlaceTasks); the routes that write several at once and have no tool
// (batch complete, batch update, import, restore, a comment's edit) put
// theirs together here from the same parts (ChangeTaskFields, CompleteTask,
// KeepDone, UncompleteTask …).

package web

import (
	"encoding/json"
	"errors"
	"io"
	"maps"
	"mime"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/asker"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasks"
	"zonewiki/internal/tasksyntax"
	"zonewiki/internal/wiki"
)

// tasksRoute answers a task list API request: a refusal as {"error": …} (400,
// 403 for a viewer's change to a shared task, 409 for a text someone else
// changed meanwhile), a move to another space that asks first as 409
// {"error": the question, "confirm": the yes to send back with the same
// write} (shared.AskError.Yes),
// 404, or 503 when a task list file is unreadable (the client retries), in
// ErrCorrupt's own words as MCP says it: what wraps it (a path, by %w or
// errors.Join) goes to the log, never to the client; a write the store
// placed and couldn't finish a 500 {"error": landingSaid's words}.
func tasksRoute(h func(w http.ResponseWriter, r *http.Request) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		err := h(w, r)
		rf, refused := refusal.RefusalOf(err)
		ask := (*shared.AskError)(nil)
		switch {
		case err == nil:
		case errors.As(err, &ask):
			writeJSON(w, http.StatusConflict, map[string]string{"error": ask.Text(), "confirm": ask.Yes()})
		case errors.Is(err, taskfiles.ErrCorrupt):
			if err != taskfiles.ErrCorrupt {
				oplog.Logf("%s %s: %v", r.Method, r.URL.Path, err)
			}
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": taskfiles.ErrCorrupt.Error()})
		case refused && (rf.Kind == refusal.RefusedInvalid || rf.Kind == refusal.RefusedReadOnly || rf.Kind == refusal.RefusedConflict):
			// tasks.js shows the error (a viewer's: MsgReadOnly).
			writeJSON(w, refusalStatus(rf.Kind), map[string]string{"error": rf.Text()})
		case refused:
			http.Error(w, rf.Text(), refusalStatus(rf.Kind))
		default:
			oplog.Logf("%s %s: %v", r.Method, r.URL.Path, err)
			if said, ok := landingSaid(err); ok {
				writeJSON(w, http.StatusInternalServerError, map[string]string{"error": said})
				return
			}
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		}
	}
}

// What a write (a task's or a page's) says whose files the store placed,
// but not all of them for good, or not in the history (landingSaid).
const (
	savedInPart       = "Saved in part, not committed: check it (Zonewiki's log says what failed)."
	savedNotCommitted = "Saved, but not committed to the history (Zonewiki's log says why)."
)

// landingSaid: what the task API and the MCP tools tell of a write, a
// task's or a page's, that failed after the store placed its files: taken
// back in part (storage.ErrTakeBack: a task in two files at worst), or
// placed and not committed (storage.ErrNotCommitted, or a WriteError of a
// change made whose commit failed: pagefiles.WrittenAnyway); ok false for
// any other error, a WriteError of a change not made among them, whatever
// it wraps. Every branch of a joined error is read: a change not made
// beside one placed and not committed is "in part", and "in part" wins
// over "not committed". Fixed words: the store's or git's own text may name where
// on the server a file is (the log has it).
func landingSaid(err error) (said string, ok bool) {
	inPart, notCommitted, notMade := false, false, false
	var walk func(err error)
	walk = func(err error) {
		we, isWrite := err.(*pagefiles.WriteError)
		switch {
		case err == nil:
			return
		case isWrite && !pagefiles.WrittenAnyway(we):
			notMade = true
			return // nothing of it saved: what it wraps is its own (WriteError.Said)
		case err == storage.ErrTakeBack:
			inPart = true
		case err == storage.ErrNotCommitted, isWrite:
			notCommitted = true
		}
		switch u := err.(type) {
		case interface{ Unwrap() []error }:
			for _, e := range u.Unwrap() {
				walk(e)
			}
		case interface{ Unwrap() error }:
			walk(u.Unwrap())
		}
	}
	walk(err)
	switch {
	case inPart, notCommitted && notMade: // a change not made beside one placed: saved in part
		return savedInPart, true
	case notCommitted:
		return savedNotCommitted, true
	}
	return "", false
}

// apiNewList: a list made where the page stays (New list… in the dialog
// that moves tasks to a list, js/taskselect.js, and in the List field):
// {name, for} makes it in the space for names as New list…'s For does
// ("", "group:<space>", "private"; private: true for "private"; any
// other is refused as a space one isn't in, newListPlace) as
// the New list… dialog of /tasks does (CreateListOp) and answers the list
// as the task app knows its lists (listChoice: its address, name and
// space), and that it is pinned. It is pinned as every new list is, last
// (a pin is a pill of the switcher and nothing else). A refusal is
// {"error": …}.
func (sv *Server) apiNewList(w http.ResponseWriter, r *http.Request) {
	user := userOf(r)
	name, place, err := newListFields(r)
	var ref string
	const pin = true
	private, group, _ := newListPlace(place)
	if err == nil {
		ref, err = sv.wk.Tasks.CreateListOp(user, name, private, pin, group, "")
	}
	rf, refused := refusal.RefusalOf(err)
	switch {
	case err == nil:
		made := listChoice{Ref: ref, Private: private}
		if l, ok := sv.wk.Tasks.TaskLists(user)[ref]; ok {
			made = sv.listChoiceOf(user, l, "")
		}
		writeJSON(w, http.StatusCreated, struct {
			listChoice
			Pinned bool `json:"pinned"`
		}{made, pin})
	case refused:
		writeJSON(w, refusalStatus(rf.Kind), map[string]string{"error": rf.Text()})
	default:
		// Written, but not committed (NotCommitted), or a registry unreadable.
		oplog.Logf("%s %s: %v", r.Method, r.URL.Path, err)
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "The list couldn't be made (Zonewiki's log says why)"})
	}
}

// newListFields: the name and the space (for, as New list…'s For names it)
// of apiNewList's body; private: true is for "private", and refused beside
// a for that names another space.
func newListFields(r *http.Request) (name, place string, err error) {
	data, err := jsonObject(r)
	if err != nil {
		return "", "", err
	}
	if data.Has("name") {
		if name, err = tasklogic.AsStr(data["name"], "name"); err != nil {
			return "", "", err
		}
	}
	if data.Has("for") {
		if place, err = tasklogic.AsStr(data["for"], "for"); err != nil {
			return "", "", err
		}
	}
	private, err := tasklogic.BoolField(data, "private")
	switch {
	case private && data.Has("for") && strings.TrimSpace(place) != "private":
		return "", "", refusal.Refuse(wiki.MsgListForAndPrivate)
	case private:
		place = "private"
	}
	return strings.TrimSpace(name), place, err
}

// jsonObject is the request's JSON body, which must be an object (any
// content type: text/plain bodies too).
func jsonObject(r *http.Request) (jsonobj.Obj, error) {
	body, err := io.ReadAll(r.Body)
	if tooLarge(err) {
		return nil, refusal.RefuseAs(refusal.RefusedTooLarge, wiki.MsgTaskBodyTooLarge, bodyMax>>20)
	}
	o, ok := jsonobj.Parse(body)
	if !ok {
		return nil, refusal.Refuse(wiki.MsgTaskBodyNotObject)
	}
	return o, nil
}

// tasksRoutes registers the task API's routes, each handler a method of
// *Server (those that serve no other route follow it, in the order of their
// routes).
func (sv *Server) tasksRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/tasks", tasksRoute(sv.apiListTasks))
	// A hidden task app, for a page without one that wants its edit modal
	// (js/actions.js openDefaultTask: c t, the New task button).
	mux.HandleFunc("GET /api/tasks/headless", sv.apiHeadless)
	mux.HandleFunc("GET /api/tasks/assignable", tasksRoute(sv.apiAssignable))
	mux.HandleFunc("POST /api/tasks/settings", sv.writesPages(sv.tasksSettingsRoute))
	mux.HandleFunc("POST /api/tasks/lists", sv.writesPages(sv.apiNewList))
	mux.HandleFunc("GET /api/tasks/closed", tasksRoute(sv.apiClosed))
	mux.HandleFunc("GET /api/tasks/closed-years", tasksRoute(sv.apiClosedYears))
	mux.HandleFunc("GET /api/tasks/closed-count", tasksRoute(sv.apiClosedCount))
	mux.HandleFunc("GET /api/tasks/due-count", sv.apiDueCount)
	mux.HandleFunc("POST /api/tasks", tasksRoute(sv.apiCreateTask))
	mux.HandleFunc("PUT /api/tasks/{id}", tasksRoute(sv.apiUpdateTask))
	mux.HandleFunc("POST /api/tasks/{id}/toggle-check", tasksRoute(sv.apiToggleCheck))
	mux.HandleFunc("POST /api/tasks/{id}/comments", tasksRoute(sv.apiAddComment))
	mux.HandleFunc("PUT /api/tasks/{id}/comments/{cid}", tasksRoute(sv.apiEditComment))
	mux.HandleFunc("DELETE /api/tasks/{id}/comments/{cid}", tasksRoute(sv.apiDeleteComment))
	mux.HandleFunc("DELETE /api/tasks/{id}", tasksRoute(sv.apiDeleteTask))
	mux.HandleFunc("POST /api/tasks/batch-delete", tasksRoute(sv.apiBatchDelete))
	// Restore and import can put tasks into a space: under PagesMu, as an
	// upload is, so none lands in a space as it ends (spaceEndRoute).
	mux.HandleFunc("POST /api/tasks/restore", sv.writesPages(tasksRoute(sv.apiRestore)))
	mux.HandleFunc("GET /api/tasks/export", tasksRoute(sv.apiExport))
	mux.HandleFunc("POST /api/tasks/import", sv.writesPages(tasksRoute(sv.apiImport)))
	mux.HandleFunc("POST /api/tasks/batch-complete", tasksRoute(sv.apiBatchComplete))
	mux.HandleFunc("POST /api/tasks/reorder", tasksRoute(sv.apiReorder))
	mux.HandleFunc("POST /api/tasks/batch-tag", tasksRoute(sv.apiBatchTag))
	mux.HandleFunc("POST /api/tasks/batch-update", tasksRoute(sv.apiBatchUpdate))
}

// heldScopes: the scopes of the lists a page holds, as its requests name
// them (?held=a,b: js/chrome.js pageScopes); none: every task.
func heldScopes(r *http.Request) []string {
	var out []string
	for _, s := range strings.Split(r.URL.Query().Get("held"), ",") {
		if s = tasksyntax.CleanList(s); s != "" {
			out = append(out, s)
		}
	}
	return out
}

// queryScope: the scope a request names: ?mine=1 My tasks (MineScope),
// ?updates=1 Updates (UpdatesScope), ?list= one list (by its ref), ?lists=
// several ("|" between), as ScopeFilter takes them; "" for every task.
func queryScope(r *http.Request) string {
	if tasksyntax.IsTrue(r.URL.Query().Get("mine")) {
		return tasksyntax.MineScope
	}
	if tasksyntax.IsTrue(r.URL.Query().Get("updates")) {
		return tasksyntax.UpdatesScope
	}
	if s := strings.TrimSpace(r.URL.Query().Get("lists")); s != "" {
		return strings.ToLower(s)
	}
	return tasksyntax.CleanList(r.URL.Query().Get("list"))
}

// apiListTasks answers GET /api/tasks: the tasks the user sees, as a
// task list asks for them.
func (sv *Server) apiListTasks(w http.ResponseWriter, r *http.Request) error {
	// Zone-Tasks: the word of the tasks the page holds (TasksWord of ?held=, read
	// before them: a write in between only shows as one more change).
	w.Header().Set("Zone-Tasks", sv.wk.Tasks.TasksWord(userOf(r), heldScopes(r)...))
	// ?list=, ?lists=, ?mine=1, ?updates=1: the tasks a view of that
	// scope shows (queryScope), which is what a task list asks for;
	// without, all. Updates' are open and closed (ViewTasks).
	user := userOf(r)
	tasks := sv.wk.Access.TaskFiles.Open(user)
	if scope := queryScope(r); scope != "" {
		tasks = sv.wk.Tasks.ViewTasks(user, tasks, sv.wk.Tasks.TaskLists(user), func() []*access.Task { return sv.wk.Tasks.RecentUpdates(user) }, scope)
	}
	// ?with=order: {tasks, order}, with the user's own order of My tasks
	// (MineOrder), which that view lays over the lists' order.
	if r.URL.Query().Get("with") == "order" {
		writeJSON(w, http.StatusOK, map[string]any{"tasks": sv.wk.Tasks.APITasks(tasks), "order": sv.wk.Tasks.MineOrder(user)})
		return nil
	}
	writeJSON(w, http.StatusOK, sv.wk.Tasks.APITasks(tasks))
	return nil
}

// apiHeadless answers GET /api/tasks/headless: the page of a hidden task app.
func (sv *Server) apiHeadless(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	rq := sv.newReq(r)
	_, _ = io.WriteString(w, sv.buildTasksEmbed(rq, wiki.TasksParams{}, 0, true, "", "", ""))
}

// apiAssignable: who a task can be assigned to, and who asks ("me"): for
// the browser's completion and its @me. No names in sharing mode.
func (sv *Server) apiAssignable(w http.ResponseWriter, r *http.Request) error {
	writeJSON(w, http.StatusOK, sv.assignablePeople(r))
	return nil
}

// apiClosed answers GET /api/tasks/closed: the closed tasks of a year
// (?year=: yearArg).
func (sv *Server) apiClosed(w http.ResponseWriter, r *http.Request) error {
	year, err := sv.yearArg(r)
	if err != nil {
		return err
	}
	// ?limit=N: the Closed view's page: {tasks, total}: of the year's
	// closed tasks of the scope the request names (?list=, ?mine=1:
	// queryScope) that the filter field's words take (?q=: taskFilter),
	// the latest closed first, the first N (more when ?task=<id> is
	// further down: a link to that task), and how many there are. The
	// view shows a page; a year of a team's closed tasks is far more
	// than it shows. Without limit: every closed task of the year the
	// user sees.
	q := r.URL.Query()
	if q.Get("limit") == "" {
		writeJSON(w, http.StatusOK, sv.wk.Tasks.APITasks(sv.wk.Access.TaskFiles.ClosedInYear(userOf(r), year)))
		return nil
	}
	limit, err := strconv.Atoi(q.Get("limit"))
	if err != nil || limit < 1 {
		return refusal.Refuse(wiki.MsgTaskLimitInvalid)
	}
	user := userOf(r)
	in, filter := sv.wk.Tasks.ScopeFilter(user, queryScope(r), sv.wk.Tasks.TaskLists(user)), sv.wk.Tasks.ParseTaskFilter(q.Get("q"), taskmodel.SharedOwner)
	page, total := sv.wk.Access.TaskFiles.ClosedPage(user, year, func(t *access.Task) bool { return in(t) && filter.Matches(sv.wk.Content.Tasks, t, user) },
		min(limit, closedPageMax), q.Get("task"))
	writeJSON(w, http.StatusOK, map[string]any{"tasks": sv.wk.Tasks.APITasks(page), "total": total})
	return nil
}

// apiClosedYears answers GET /api/tasks/closed-years: the years that have
// closed tasks of the scope the request names.
func (sv *Server) apiClosedYears(w http.ResponseWriter, r *http.Request) error {
	writeJSON(w, http.StatusOK, map[string]any{"years": sv.wk.Tasks.ClosedYearsIn(userOf(r), queryScope(r))})
	return nil
}

// apiClosedCount answers GET /api/tasks/closed-count: how many tasks of the
// scope the request names were closed this year.
func (sv *Server) apiClosedCount(w http.ResponseWriter, r *http.Request) error {
	in := sv.wk.Tasks.ScopeFilter(userOf(r), queryScope(r), sv.wk.Tasks.TaskLists(userOf(r)))
	n := sv.wk.Access.TaskFiles.CountClosedInYear(userOf(r), sv.wk.Access.TaskFiles.CurrentYear(), in)
	writeJSON(w, http.StatusOK, map[string]int{"count": n})
	return nil
}

// apiDueCount answers GET /api/tasks/due-count, which every page asks once
// a minute: the user's task counts, and whether the tasks it holds changed.
func (sv *Server) apiDueCount(w http.ResponseWriter, r *http.Request) {
	// ?places=1: also each place's counts, for the list switcher.
	// Zone-Tasks: a word that changes with every write to the lists the
	// page holds (?held=: TasksWord). A page knows the word of the tasks it holds
	// (GET /api/tasks answers it too, and the tasks a page brings along
	// have it), asks here every minute, and loads its lists again when
	// the word is another one: someone else changed a task there
	// (js/chrome.js). A write to a list the page doesn't show, or to
	// another user's own tasks, leaves the word as it is.
	w.Header().Set("Zone-Tasks", sv.wk.Tasks.TasksWord(userOf(r), heldScopes(r)...))
	// watched: how many watched pages have news for the user (news's watch.go),
	// which the menu's button and its Watched pages show; asked with the
	// tasks' counts, so a page asks once a minute, not twice.
	rq := sv.newReq(r)
	if r.URL.Query().Get("places") == "" {
		writeJSON(w, http.StatusOK, struct {
			wiki.TaskCounts
			Watched int `json:"watched,omitempty"`
			Updates int `json:"updates,omitempty"`
		}{sv.taskCounts(rq), sv.wk.News.WatchCount(rq), sv.updatesCount(rq)})
		return
	}
	c := sv.taskCounts(rq)
	out := map[string]any{"count": c.Count, "overdue": c.Overdue, "today": c.Today, "focus": c.Focus, "places": sv.placeCounts(rq)}
	if c.New > 0 {
		out["new"] = c.New
	}
	// updates: what is new for the user, of every kind: the top bar's bell.
	if n := sv.updatesCount(rq); n > 0 {
		out["updates"] = n
	}
	if n := sv.wk.News.WatchCount(rq); n > 0 {
		out["watched"] = n
	}
	writeJSON(w, http.StatusOK, out)
}

// apiCreateTask answers POST /api/tasks: a new task (CreateTask).
func (sv *Server) apiCreateTask(w http.ResponseWriter, r *http.Request) error {
	data, err := jsonObject(r)
	if err != nil {
		return err
	}
	t, err := sv.wk.Tasks.CreateTask(userOf(r), data, commitwords.TaskCreated.Say())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, tasks.APITask{Task: t, Cn: sv.wk.Content.Tasks})
	return nil
}

// apiUpdateTask answers PUT /api/tasks/{id}: a change of a task's fields
// (UpdateTask).
func (sv *Server) apiUpdateTask(w http.ResponseWriter, r *http.Request) error {
	data, err := jsonObject(r)
	if err != nil {
		return err
	}
	t, err := sv.wk.Tasks.UpdateTask(userOf(r), r.PathValue("id"), data, "")
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, tasks.APITask{Task: t, Cn: sv.wk.Content.Tasks})
	return nil
}

// apiToggleCheck answers POST /api/tasks/{id}/toggle-check: ticks or
// unticks the checkbox {idx} of the task's notes (ToggleNoteCheck).
func (sv *Server) apiToggleCheck(w http.ResponseWriter, r *http.Request) error {
	data, err := jsonObject(r)
	if err != nil {
		return err
	}
	idx, err := tasklogic.AsInt(data["idx"], "idx")
	if err != nil {
		return err
	}
	if idx < 0 {
		return refusal.Refuse(wiki.MsgTaskIdxNegative)
	}
	t, err := sv.wk.Tasks.ToggleNoteCheck(userOf(r), r.PathValue("id"), idx)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, tasks.APITask{Task: t, Cn: sv.wk.Content.Tasks})
	return nil
}

// apiAddComment answers POST /api/tasks/{id}/comments: a comment {text}
// added to the task (AddComment).
func (sv *Server) apiAddComment(w http.ResponseWriter, r *http.Request) error {
	data, err := jsonObject(r)
	if err != nil {
		return err
	}
	text, err := tasklogic.AsStr(data["text"], "text")
	if err != nil {
		return err
	}
	t, err := sv.wk.Tasks.AddComment(userOf(r), r.PathValue("id"), text, commitwords.TaskCommented.Say())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusCreated, tasks.APITask{Task: t, Cn: sv.wk.Content.Tasks})
	return nil
}

// apiDeleteTask answers DELETE /api/tasks/{id} (DeleteTask).
func (sv *Server) apiDeleteTask(w http.ResponseWriter, r *http.Request) error {
	if err := sv.wk.Tasks.DeleteTask(userOf(r), r.PathValue("id"), commitwords.TaskDeleted.Say()); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// apiBatchTag answers POST /api/tasks/batch-tag: tags {add, remove} for
// the tasks {ids} (TagTasks).
func (sv *Server) apiBatchTag(w http.ResponseWriter, r *http.Request) error {
	data, err := jsonObject(r)
	if err != nil {
		return err
	}
	ids, err := tasklogic.IDList(data)
	if err != nil {
		return err
	}
	var tags [2][]string
	for i, k := range []string{"add", "remove"} {
		if _, ok := tasklogic.ListField(data, k); !ok {
			return refusal.Refuse(wiki.MsgTaskTagChangesNotLists)
		}
		if data.Has(k) {
			if tags[i], err = tasklogic.AsStrList(data[k], k); err != nil {
				return err
			}
		}
	}
	tasks, err := sv.wk.Tasks.TagTasks(userOf(r), ids, tags[0], tags[1], commitwords.TasksTagged.Say())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, sv.wk.Tasks.APITasks(tasks))
	return nil
}

var yearArgRE = regexp.MustCompile(`^\d{4}$`)

// yearArg: ?year=YYYY (a year of the Closed view), default this year.
// closedPageMax: the most closed tasks the Closed view is answered at once.
const closedPageMax = 2000

func (sv *Server) yearArg(r *http.Request) (string, error) {
	year := r.URL.Query().Get("year")
	if year == "" {
		year = sv.wk.Access.TaskFiles.CurrentYear()
	}
	if !yearArgRE.MatchString(year) {
		return "", refusal.Refuse(wiki.MsgTaskYearInvalid)
	}
	return year, nil
}

func (sv *Server) apiEditComment(w http.ResponseWriter, r *http.Request) error {
	data, err := jsonObject(r)
	if err != nil {
		return err
	}
	text, err := tasklogic.AsStr(data["text"], "text")
	if err != nil {
		return err
	}
	if text, err = tasklogic.CommentText(text); err != nil {
		return err
	}
	sv.wk.Access.TaskFiles.Lock()
	defer sv.wk.Access.TaskFiles.Unlock()
	active, closed, t, err := sv.wk.Tasks.FindForWriteLocked(userOf(r), r.PathValue("id"))
	if err != nil {
		return err
	}
	i, err := tasklogic.TaskComment(t, r.PathValue("cid"))
	if err != nil {
		return err
	}
	if !sv.wk.Tasks.MayChangeComment(userOf(r), t, t.Comments[i], false) {
		return tasks.ErrNotYourComment
	}
	sv.wk.Tasks.RememberBy(t) // the undo sends the old text back
	t.Comments[i].Text = text
	if err := sv.wk.Access.TaskFiles.WriteBothLocked(userOf(r), active, closed, commitwords.TaskCommentEdited.Say()); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, tasks.APITask{Task: t, Cn: sv.wk.Content.Tasks})
	return nil
}

func (sv *Server) apiDeleteComment(w http.ResponseWriter, r *http.Request) error {
	sv.wk.Access.TaskFiles.Lock()
	defer sv.wk.Access.TaskFiles.Unlock()
	active, closed, t, err := sv.wk.Tasks.FindForWriteLocked(userOf(r), r.PathValue("id"))
	if err != nil {
		return err
	}
	i, err := tasklogic.TaskComment(t, r.PathValue("cid"))
	if err != nil {
		return err
	}
	if !sv.wk.Tasks.MayChangeComment(userOf(r), t, t.Comments[i], true) {
		return tasks.ErrNotYourComment
	}
	sv.wk.Tasks.RememberBy(t) // the undo sends it back
	t.Comments = slices.Delete(t.Comments, i, i+1)
	if err := sv.wk.Access.TaskFiles.WriteBothLocked(userOf(r), active, closed, commitwords.TaskCommentDeleted.Say()); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, tasks.APITask{Task: t, Cn: sv.wk.Content.Tasks})
	return nil
}

func (sv *Server) apiBatchDelete(w http.ResponseWriter, r *http.Request) error {
	data, err := jsonObject(r)
	if err != nil {
		return err
	}
	ids, err := tasklogic.IDList(data)
	if err != nil {
		return err
	}
	if len(ids) == 0 {
		return refusal.Refuse(wiki.MsgTaskBadRequest)
	}
	sv.wk.Access.TaskFiles.Lock()
	defer sv.wk.Access.TaskFiles.Unlock()
	if err := sv.wk.Tasks.DeleteTasksLocked(userOf(r), tasklogic.IDSet(ids), commitwords.TasksDeleted.Say()); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// readWithIDsLocked: what a restore or an import reads under the task
// files' lock: the tasks user sees, for a write, and every owner's ids
// (IDsLocked: ids stay unique across the files; refused while a file of
// any owner can't be read).
func (sv *Server) readWithIDsLocked(user asker.Asker) (active, closed []*access.Task, ids map[string]bool, err error) {
	if active, closed, err = sv.wk.Access.TaskFiles.ReadForWriteLocked(user); err != nil {
		return nil, nil, nil, err
	}
	if ids, err = sv.wk.Access.TaskFiles.IDsLocked(); err != nil {
		return nil, nil, nil, err
	}
	return active, closed, ids, nil
}

// apiRestore re-inserts task snapshots (undo after delete), their ids and
// dates kept, each where PlaceSnapshot puts it (its list, else its
// place's general); ids that exist already are skipped.
func (sv *Server) apiRestore(w http.ResponseWriter, r *http.Request) error {
	data, err := jsonObject(r)
	if err != nil {
		return err
	}
	snaps, ok := jsonobj.As[[]json.RawMessage](data["tasks"])
	if !ok || len(snaps) == 0 {
		return refusal.Refuse(wiki.MsgTaskBadRequest)
	}
	sv.wk.Access.TaskFiles.Lock()
	defer sv.wk.Access.TaskFiles.Unlock()
	user := userOf(r)
	active, closed, existing, err := sv.readWithIDsLocked(user)
	if err != nil {
		return err
	}
	restored := []*access.Task{}
	lists, generals := sv.wk.Tasks.TaskLists(user), map[access.Owner]bool{}
	for _, s := range snaps {
		snap, ok := jsonobj.As[jsonobj.Obj](s)
		if !ok {
			continue
		}
		t := sv.wk.Tasks.SanitizeSnapshot(snap)
		if t == nil {
			continue
		}
		known := sv.wk.Tasks.CheckArrived(user.Name, t)
		toGeneral := sv.wk.Tasks.PlaceSnapshot(user, t, snap, lists)
		// Where it would go is asked before its id: who may not put a task
		// there is told the same whether a task of that id is there or not.
		if err := sv.wk.Access.MayPutAt(user, t.Owner); err != nil {
			return err
		}
		// Nor one whose id has files in another space's folder: a stranger's
		// leftover, a dialog's not saved, which it would take up.
		if existing[strings.ToLower(t.ID)] || sv.wk.Tasks.TaskFolderElsewhere(t.ID, t.Owner) {
			continue
		}
		if toGeneral {
			generals[t.Owner] = true
		}
		// Its assignee as any write takes one: one of its list's members,
		// unless it comes back as Zonewiki had it (the undo of a delete).
		if !known && !t.Private() && sv.wk.Tasks.AssigneeGone(t) {
			t.Assignee = ""
		}
		existing[strings.ToLower(t.ID)] = true
		if !t.IsOpen() {
			closed = append(closed, t)
		} else {
			active = append(active, t)
		}
		restored = append(restored, t)
	}
	if len(restored) > 0 {
		also, err := sv.ensureGenerals(generals)
		if err != nil {
			return err
		}
		if err := sv.wk.Access.TaskFiles.WriteBothLocked(user, active, closed, commitwords.TasksRestored.Say(), also...); err != nil {
			return err
		}
	}
	writeJSON(w, http.StatusCreated, sv.wk.Tasks.APITasks(restored))
	return nil
}

// importMax: the most tasks one import takes.
const importMax = 10000

// importIDRE: an id an imported task may keep (a UUID, as Zonewiki makes them).
var importIDRE = regexp.MustCompile(`^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$`)

// apiExport: the tasks a view shows (?list=, ?lists= or ?mine=1, ?tag=, ?assignee=, as an embed's params;
// none: every task the user sees), open and closed of every year,
// as a file to save: {zone_tasks: 1, list, tag, exported_at, tasks}, each
// task as the API shows it (with the list it is in). apiImport reads it back.
func (sv *Server) apiExport(w http.ResponseWriter, r *http.Request) error {
	list, tag := queryScope(r), strings.TrimSpace(r.URL.Query().Get("tag"))
	lists := sv.wk.Tasks.TaskLists(userOf(r))
	assignee := r.URL.Query().Get("assignee")
	// As a reader: what the user sees (a task of a list for some lying in
	// another folder too), without the write lock, so an export of a
	// team's years holds up no write while it reads.
	active, closed, err := sv.wk.Access.TaskFiles.ReadAllStrict(userOf(r))
	if err != nil {
		return err
	}
	tasks := []*access.Task{}
	in := sv.wk.Tasks.ScopeFilter(userOf(r), list, lists)
	for _, t := range slices.Concat(active, closed) {
		if in(t) && tasksyntax.TagParamMatches(t, tag) && sv.wk.Tasks.AssigneeParamMatches(t, assignee, userOf(r)) {
			tasks = append(tasks, t)
		}
	}
	name := strings.NewReplacer("/", "-", "|", "-").Replace(tasklogic.FirstNonEmpty(list, "all"))
	if list == tasksyntax.MineScope {
		list, name = "", "my-tasks" // no one list's
	}
	// The list's name is the request's: as a quoted, escaped parameter, so
	// a " in it can't end the file name and add one of its own.
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment",
		map[string]string{"filename": "zone-tasks-" + name + "-" + tasksyntax.IsoDay(sv.wk.Tasks.Today()) + ".json"}))
	writeJSON(w, http.StatusOK, map[string]any{"zone_tasks": 1, "list": list, "tag": tag, "exported_at": sv.wk.Tasks.Timestamp(), "tasks": sv.wk.Tasks.APITasks(tasks)})
	return nil
}

// apiImport adds an export's tasks: {file, list, tag, new, also}. file is
// what apiExport wrote (or a bare list of tasks); list is the list imported
// into (its ref), where the tasks go, and tag and new the params of that
// view, whose tags they get as a new task there would (NewTaskTags).
// Without list (All tasks, a tag's view) a task goes where its own list
// says, as an undo's does (PlaceSnapshot). A task exported private stays
// private wherever it is imported: into a shared list it goes to the user's
// list "private" instead. A task keeps its id, and one whose id is here
// already is skipped, so the same file imported twice adds nothing. also:
// more tags for them, the user's own for this import. Answers {added,
// skipped, ids}: ids, the added tasks', for the notice's Undo
// (batch-delete).
func (sv *Server) apiImport(w http.ResponseWriter, r *http.Request) error {
	data, err := jsonObject(r)
	if err != nil {
		return err
	}
	user := userOf(r)
	if err := sv.wk.Access.MayWriteTasks(user); err != nil {
		return err
	}
	snaps, add, err := importAsked(data)
	if err != nil {
		return err
	}
	sv.wk.Access.TaskFiles.Lock()
	defer sv.wk.Access.TaskFiles.Unlock()
	list, _ := jsonobj.As[string](data["list"])
	to, err := sv.importTargetOf(user, list)
	if err != nil {
		return err
	}
	plan, err := sv.planImport(user, snaps, add, to)
	if err != nil {
		return err
	}
	ids := plan.ids
	sv.wk.Tasks.NoteBrought(user.Name, ids) // the undo deletes them again (mayDeleteTask)
	if len(ids) > 0 {
		also, err := sv.ensureGenerals(plan.generals)
		if err != nil {
			return err
		}
		if err := sv.wk.Access.TaskFiles.WriteBothLocked(user, plan.active, plan.closed, commitwords.TasksImported.Say(strconv.Itoa(len(ids))), also...); err != nil {
			return err
		}
	}
	out := map[string]any{"added": len(ids), "skipped": plan.skipped, "ids": ids}
	if plan.unassigned > 0 {
		out["unassigned"] = plan.unassigned
	}
	writeJSON(w, http.StatusOK, out)
	return nil
}

// ensureGenerals: the lists "general" of the places owners (the main
// space's, a space's) made where there is none, under the task files' lock,
// which the caller holds: where a restore's or an import's tasks whose list
// is gone go (PlaceSnapshot), each its space's owners' (EnsureGeneralLocked),
// not the one who brings them. The registries written.
func (sv *Server) ensureGenerals(owners map[access.Owner]bool) ([]string, error) {
	var paths []string
	for _, o := range slices.Sorted(maps.Keys(owners)) {
		path, err := sv.wk.Tasks.EnsureGeneralLocked(o)
		if err != nil {
			return nil, err
		}
		paths = append(paths, path)
	}
	return tasksyntax.NonEmpty(paths), nil
}

// notExport: the refusal of a file that isn't one of tasks exported from
// Zonewiki, or holds a task that can't be read.
func notExport() error { return refusal.Refuse(wiki.MsgTaskNotExport) }

// importAsked: what an import asks, before any lock: the tasks of its file
// (an export's, or a bare list), at most importMax, and the tags they get
// (new, else those of tag as a new task in that view gets them, and also,
// the user's own for this import).
func importAsked(data jsonobj.Obj) (snaps []json.RawMessage, add []string, err error) {
	snaps, ok := jsonobj.As[[]json.RawMessage](data["file"])
	if !ok {
		file, isObj := jsonobj.As[jsonobj.Obj](data["file"])
		if snaps, ok = jsonobj.As[[]json.RawMessage](file["tasks"]); !isObj || !ok {
			return nil, nil, notExport()
		}
	}
	if len(snaps) > importMax {
		return nil, nil, refusal.Refuse(wiki.MsgTaskImportTooMany, importMax)
	}
	str := func(k string) string { s, _ := jsonobj.As[string](data[k]); return s }
	add = taskmodel.CleanTags(strings.Split(str("new"), ","))
	if len(add) == 0 {
		add = tasksyntax.NewTaskTags(tasksyntax.ParseTasksParams("tag=" + strings.Join(strings.Fields(str("tag")), "")))
	}
	// also: tags of the user's own for this import, to find its tasks by.
	add = taskmodel.CleanTags(append(add, strings.Split(str("also"), ",")...))
	return snaps, add, nil
}

// importTarget: where an import's tasks go: into the list shown (list),
// into the Inbox (inbox), or, with neither, each where its own list says
// (lists: those the user sees).
type importTarget struct {
	list  *wiki.ListInfo
	inbox bool
	lists map[string]wiki.ListInfo
}

// importTargetOf: where the tasks of user's import into the list ref (""
// none) go, under the task files' lock, which the caller holds: refused
// when ref is no list user may write.
func (sv *Server) importTargetOf(user asker.Asker, ref string) (importTarget, error) {
	to := importTarget{lists: sv.wk.Tasks.TaskLists(user)}
	to.inbox = tasksyntax.IsInbox(ref, to.lists)
	if to.inbox && sv.wk.Access.PrivateFolder(user) == "" {
		// The Inbox is a signed-in user's own: there is no shared one.
		return importTarget{}, refusal.Refuse(wiki.MsgTaskNoInbox)
	}
	if ref := tasksyntax.CleanList(ref); ref != "" && !to.inbox {
		l, ok := tasksyntax.ResolveList(ref, to.lists)
		if !ok || !sv.wk.Access.CanSeeList(user, l) {
			return importTarget{}, refusal.Refuse(wiki.MsgNoList, ref)
		}
		if err := sv.wk.Access.MayWriteTasksAt(user, sv.wk.Access.OwnerPlace(l.Owner)); err != nil {
			return importTarget{}, err
		}
		to.list = &l
	}
	return to, nil
}

// taskImport: what an import will add, worked out under the task files'
// lock and not yet written (planImport): the open and closed tasks user
// writes, the imported ones among them; the added tasks' ids, in the
// file's order; how many were skipped (their id is here already) and how
// many lost their assignee; and the places whose list general takes some
// (PlaceSnapshot), which the write makes where there is none.
type taskImport struct {
	active, closed      []*access.Task
	ids                 []string
	skipped, unassigned int
	generals            map[access.Owner]bool
}

// planImport: the tasks of snaps as user's import adds them to, with the
// tags add, each placed as to says (placeImported), read under the task
// files' lock, which the caller holds until it is written. A task keeps its
// id unless it is no UUID; one whose id is here already is skipped. It
// writes no file; refused when a task can't be read.
func (sv *Server) planImport(user asker.Asker, snaps []json.RawMessage, add []string, to importTarget) (*taskImport, error) {
	active, closed, existing, err := sv.readWithIDsLocked(user)
	if err != nil {
		return nil, err
	}
	plan := &taskImport{ids: []string{}, generals: map[access.Owner]bool{}}
	for _, s := range snaps {
		snap, _ := jsonobj.As[jsonobj.Obj](s)
		t := sv.wk.Tasks.SanitizeSnapshot(snap)
		if t == nil {
			return nil, notExport()
		}
		// Assigned to someone who can't be given tasks here (another
		// wiki's user): imported as no one's, and said so.
		who, _ := jsonobj.As[string](snap["assignee"])
		lost := taskmodel.CleanAssignee(who) != "" && t.Assignee == ""
		if id, _ := jsonobj.As[string](snap["id"]); !importIDRE.MatchString(id) {
			t.ID = tasklogic.UUID4()
		}
		// An admin's import keeps the file's names and series (a wiki
		// moved, a backup put back); anyone else's only their own.
		known := sv.wk.Tasks.KnownTask(t)
		if !sv.wk.Access.AdminWrites(user) {
			sv.wk.Tasks.CheckArrived(user.Name, t)
		}
		toGeneral := sv.placeImported(user, t, snap, to)
		// Where it would go is asked before its id: who may not put a task
		// there is told the same whether a task of that id is there or not.
		if err := sv.wk.Access.MayPutAt(user, t.Owner); err != nil {
			return nil, err
		}
		if existing[strings.ToLower(t.ID)] || sv.wk.Tasks.TaskFolderElsewhere(t.ID, t.Owner) {
			plan.skipped++ // here already, or its id's files are another space's (TaskFolderElsewhere)
			continue
		}
		existing[strings.ToLower(t.ID)] = true
		t.Tags = tasksyntax.Retag(t.Tags, add, nil)
		if toGeneral {
			plan.generals[t.Owner] = true
		}
		// Its assignee as any write takes one: one of its list's members,
		// unless it comes back as Zonewiki had it.
		if !known && !t.Private() && sv.wk.Tasks.AssigneeGone(t) {
			t.Assignee, lost = "", true
		}
		if lost {
			plan.unassigned++
		}
		if t.IsOpen() {
			active = append(active, t)
		} else {
			closed = append(closed, t)
		}
		plan.ids = append(plan.ids, t.ID)
	}
	plan.active, plan.closed = active, closed
	return plan, nil
}

// placeImported: the list and owner of the imported task t (snap, as the
// file has it) as to says. Into the Inbox: the importer's own (one with no
// private folder has none: importTargetOf refuses it). Into no list: where its own list
// says (PlaceSnapshot); true when that is its place's general. A task exported private
// stays private, wherever it is imported: into a shared list it goes to the
// importer's Inbox instead.
func (sv *Server) placeImported(user asker.Asker, t *access.Task, snap jsonobj.Obj, to importTarget) (general bool) {
	into := to.list
	switch private := jsonobj.True(snap["private"]) && sv.wk.Access.PrivateFolder(user) != ""; {
	case to.inbox:
		// Into the Inbox: the importer's own, whatever the file says.
		t.List, t.Owner, t.Assignee = "", taskmodel.UserOwner(user.Name), ""
	case into == nil:
		return sv.wk.Tasks.PlaceSnapshot(user, t, snap, to.lists)
	case private && !into.Private():
		// A task exported private stays private, wherever it is
		// imported: in the importer's Inbox.
		t.List, t.Owner, t.Assignee = "", taskmodel.UserOwner(user.Name), ""
	default:
		t.List, t.Owner = into.Name, into.Owner
		if into.Private() {
			t.Assignee = "" // a private task has no assignee
		}
	}
	return false
}

func (sv *Server) apiBatchComplete(w http.ResponseWriter, r *http.Request) error {
	data, err := jsonObject(r)
	if err != nil {
		return err
	}
	ids, err := tasklogic.IDList(data)
	if err != nil {
		return err
	}
	markCompleted := true
	if data.Has("completed") {
		if markCompleted, err = tasklogic.AsBool(data["completed"], "completed"); err != nil {
			return err
		}
	}
	// wont_do: close them undone, as PUT's wont_do does one (no next
	// occurrence, a keep task archived too).
	wontDo, err := tasklogic.BoolField(data, "wont_do")
	if err != nil {
		return err
	}
	if wontDo && !markCompleted {
		return refusal.Refuse(wiki.MsgTaskWontDoNotCompleted)
	}
	if len(ids) == 0 {
		return refusal.Refuse(wiki.MsgTaskBadRequest)
	}
	set := tasklogic.IDSet(ids)
	sv.wk.Access.TaskFiles.Lock()
	defer sv.wk.Access.TaskFiles.Unlock()
	active, closed, err := sv.wk.Access.TaskFiles.ReadTasksForWriteLocked(userOf(r), set)
	if err != nil {
		return err
	}
	stamp := sv.wk.Tasks.Timestamp()
	updated := []*access.Task{}
	if wontDo {
		moving, movingIDs := tasklogic.SelectTasks(active, func(t *access.Task) bool { return set[t.ID] && t.IsOpen() })
		for _, t := range moving {
			t.ClosedAt, t.WontDo = stamp, true
			sv.wk.Tasks.LogEvent(t, userOf(r).Name, "wontdo", "", "")
			updated = append(updated, t)
		}
		active = tasklogic.WithoutIDs(active, movingIDs)
		closed = append(closed, moving...)
	} else if markCompleted {
		for _, t := range active {
			if set[t.ID] && t.Keep && t.IsOpen() {
				sv.wk.Tasks.KeepDone(userOf(r), t) // stays open, back in the pool
				updated = append(updated, t)
			}
		}
		moving, movingIDs := tasklogic.SelectTasks(active, func(t *access.Task) bool { return set[t.ID] && t.IsOpen() && !t.Keep })
		var spawned []*access.Task
		for _, t := range moving {
			if s := sv.wk.Tasks.CompleteTask(userOf(r), t, stamp, active); s != nil {
				spawned = append(spawned, s)
			}
			updated = append(updated, t)
		}
		active = append(tasklogic.WithoutIDs(active, movingIDs), spawned...)
		closed = append(closed, moving...)
	} else {
		moving, movingIDs := tasklogic.SelectTasks(closed, func(t *access.Task) bool { return set[t.ID] && !t.IsOpen() })
		for _, t := range moving {
			active = sv.wk.Tasks.UncompleteTask(userOf(r), t, active, set)
			updated = append(updated, t)
		}
		closed = tasklogic.WithoutIDs(closed, movingIDs)
		active = append(active, moving...)
		tasklogic.PlaceReopened(active, moving)
	}
	msg := commitwords.TasksReopened.Say()
	if wontDo {
		msg = commitwords.TasksClosedWontDo.Say()
	} else if markCompleted {
		msg = commitwords.TasksCompleted.Say()
	}
	if err := sv.wk.Access.TaskFiles.WriteBothLocked(userOf(r), active, closed, msg); err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, sv.wk.Tasks.APITasks(updated))
	return nil
}

func (sv *Server) apiReorder(w http.ResponseWriter, r *http.Request) error {
	data, err := jsonObject(r)
	if err != nil {
		return err
	}
	// moves: [{id, after, before}], as a list sends them (js/taskorder.js
	// placeShown): the one way an order is changed here, so no view puts a
	// whole order, as it has it, over what was ranked meanwhile.
	rawMoves, ok := tasklogic.ListField(data, "moves")
	placed := make([]wiki.TaskMove, len(rawMoves))
	for i, raw := range rawMoves {
		m, isObj := jsonobj.As[jsonobj.Obj](raw)
		ok = ok && isObj
		placed[i].ID, _ = jsonobj.As[string](m["id"])
		placed[i].After, _ = jsonobj.As[string](m["after"])
		placed[i].Before, _ = jsonobj.As[string](m["before"])
	}
	if !ok || len(placed) == 0 {
		return refusal.Refuse(wiki.MsgTaskMovesInvalid)
	}
	// mine: the order of My tasks, the user's own (ReorderMine): no task
	// is written, and a list's order stays as it is.
	if mine, err := tasklogic.BoolField(data, "mine"); err != nil {
		return err
	} else if mine {
		err := sv.wk.Tasks.ReorderMine(userOf(r), commitwords.MyTasksReordered.Say(), func([]string) ([]wiki.TaskMove, error) { return placed, nil })
		if err != nil {
			return err
		}
		w.WriteHeader(http.StatusNoContent)
		return nil
	}
	sv.wk.Access.TaskFiles.Lock()
	defer sv.wk.Access.TaskFiles.Unlock()
	active, err := sv.wk.Access.TaskFiles.ReadOpenStrict(userOf(r))
	if err != nil {
		return err
	}
	tasklogic.PlaceTasks(active, placed)
	if err := sv.wk.Access.TaskFiles.WriteOpenLocked(userOf(r), active, commitwords.TasksReordered.Say()); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// arrivedOnTop: the tasks of a batch that came into another space on top
// there (a closed one out of its old order), and the batch's commit
// message, which says a move first.
func (sv *Server) arrivedOnTop(active, updated []*access.Task, space map[*access.Task]access.Owner) string {
	var arrived []*access.Task
	msg := commitwords.TasksUpdated.Say()
	for _, t := range updated {
		if sv.wk.Tasks.OtherSpace(space[t], t.Owner) {
			msg = tasklogic.MovedMessage(commitwords.TasksUpdated.Say(), true)
		}
		switch {
		case t.IsOpen() && t.Owner != space[t]:
			arrived = append(arrived, t)
		case t.Owner != space[t]:
			tasklogic.LeftItsSpace(t)
		}
	}
	tasklogic.PutOnTop(active, arrived)
	return msg
}

// apiBatchUpdate changes fields of several tasks in one commit: tasks is a
// list of {id, …fields as PUT takes them}, each task once (a second entry
// would ride beside a move to another space, checked against the space
// entered: the move is a write of its own); status changes are refused, ids
// no longer there skipped.
func (sv *Server) apiBatchUpdate(w http.ResponseWriter, r *http.Request) error {
	data, err := jsonObject(r)
	if err != nil {
		return err
	}
	raw, ok := jsonobj.As[[]json.RawMessage](data["tasks"])
	valid := ok && len(raw) > 0
	changes := make([]jsonobj.Obj, len(raw))
	for i, c := range raw {
		o, isObj := jsonobj.As[jsonobj.Obj](c)
		if _, isStr := jsonobj.As[string](o["id"]); !isObj || !isStr {
			valid = false
			break
		}
		changes[i] = o
	}
	if !valid {
		return refusal.Refuse(wiki.MsgTaskBatchNotObjects)
	}
	for _, c := range changes {
		for _, k := range []string{"completed", "wont_do", "skip"} {
			if c.Has(k) {
				return refusal.Refuse(wiki.MsgTaskBatchNoStatus)
			}
		}
	}
	named := map[string]bool{}
	for _, c := range changes {
		if id, ok := jsonobj.As[string](c["id"]); ok {
			if named[id] {
				return refusal.Refuse(wiki.MsgTaskBatchTwice)
			}
			named[id] = true
		}
	}
	sv.wk.Access.TaskFiles.Lock()
	defer sv.wk.Access.TaskFiles.Unlock()
	active, closed, err := sv.wk.Access.TaskFiles.ReadTasksForWriteLocked(userOf(r), named)
	if err != nil {
		return err
	}
	byID := map[string]*access.Task{}
	for _, t := range slices.Concat(active, closed) {
		byID[t.ID] = t
	}
	updated := []*access.Task{}
	mentioned := map[*access.Task][]string{}
	before := tasks.AssignedBefore{}
	space := map[*access.Task]access.Owner{} // where each was: one that came into another goes on top there
	for _, change := range changes {
		id, _ := jsonobj.As[string](change["id"])
		t := byID[id]
		if t == nil {
			continue
		}
		if _, seen := before[id]; !seen {
			before[id], space[t] = t.Assignee, t.Owner
		}
		// As one task's update changes its fields (ChangeTaskFields): a text
		// that changed meanwhile is a conflict, and who a description names
		// now is logged and told.
		who, err := sv.wk.Tasks.ChangeTaskFields(userOf(r), t, change)
		if ask := (*shared.AskError)(nil); errors.As(err, &ask) {
			// A move to another space asks first, task by task: the question
			// of the first that asks, which task it is, and its yes, nothing
			// written (tasksRoute's answer, with the id).
			writeJSON(w, http.StatusConflict, map[string]string{"error": ask.Text(), "confirm": ask.Yes(), "id": id})
			return nil
		}
		if err != nil {
			return err
		}
		sv.wk.Tasks.SentBack(userOf(r), t, change)
		if _, twice := mentioned[t]; !twice {
			updated = append(updated, t)
		}
		mentioned[t] = append(mentioned[t], who...)
	}
	msg := sv.arrivedOnTop(active, updated, space)
	if len(updated) > 0 {
		if err := sv.wk.Access.TaskFiles.WriteBothLocked(userOf(r), active, closed, msg); err != nil {
			return err
		}
		sv.wk.News.TellAssigned(userOf(r).Name, before, updated...)
		for _, t := range updated {
			sv.wk.News.TellMentioned(userOf(r).Name, t, mentioned[t])
		}
	}
	writeJSON(w, http.StatusOK, sv.wk.Tasks.APITasks(updated))
	return nil
}
