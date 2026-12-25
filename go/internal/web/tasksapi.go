// The tasks API: the /api/tasks routes. Each reads its request and answers.
// The writes of one task (create, change, comment, tag, delete) are in
// tasks.go, which the MCP tools share, and so are moves in the manual order
// (tasklogic.PlaceTasks), and so is an import (taskimport.go);
// the routes that write several at once and have no tool (batch complete,
// batch update, a comment's edit) put theirs together here from the same
// parts (ChangeTaskFields, CompleteTask, KeepDone, UncompleteTask …).

package web

import (
	"encoding/json"
	"errors"
	"io"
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
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/tasklogic"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasks"
	"zonewiki/internal/tasksyntax"
	"zonewiki/internal/wiki"
)

// tasksRoute answers a task list API request: a refusal as {"error": …} (400,
// 403 for a viewer's change to a shared task, 409 for a text someone else
// changed meanwhile, with tabs_changed where a set of tabs isn't the one the
// page showed), a move to another space that asks first as 409
// {"error": the question, "confirm": the yes to send back with the same
// write} (shared.AskError.Yes),
// 404, or 503 when a task list file is unreadable (the client retries), in
// ErrCorrupt's own words as MCP says it: what wraps it (a path, by %w or
// errors.Join) goes to the log, never to the client; a write the store
// placed and couldn't finish a 500 {"error": landingSaid's words}, said
// before a refusal or an unreadable file among what failed (a new list's pin),
// which alone says that nothing was saved. In
// sharing mode a refusal names no list (Said.Unlisted): the page called the
// one chosen "(hidden)", and of one that is gone nothing says if it hid.
func tasksRoute(h func(w http.ResponseWriter, r *http.Request) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		err := h(w, r)
		rf, refused := refusal.RefusalOf(err)
		text := ""
		if refused && sharingOn(r) {
			text = rf.Unlisted().String()
		} else if refused {
			text = rf.Text()
		}
		ask := (*shared.AskError)(nil)
		saved, inPart := landingSaid(err)
		switch {
		case err == nil:
		case inPart:
			oplog.Logf("%s %s: %v", r.Method, r.URL.Path, err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": saved})
		case errors.As(err, &ask):
			writeJSON(w, http.StatusConflict, map[string]string{"error": ask.Text(), "confirm": ask.Yes()})
		case errors.Is(err, taskfiles.ErrCorrupt):
			if err != taskfiles.ErrCorrupt {
				oplog.Logf("%s %s: %v", r.Method, r.URL.Path, err)
			}
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": taskfiles.ErrCorrupt.Error()})
		case refused && slices.Contains([]refusal.Refusal{refusal.RefusedNotFound, refusal.RefusedFull, refusal.RefusedTooLarge}, rf.Kind):
			http.Error(w, text, refusalStatus(rf.Kind))
		case refused:
			// tasks.js shows the error (a viewer's: MsgReadOnly).
			answer := M{"error": text}
			if errors.Is(err, tasksyntax.ErrTabsChanged) {
				answer["tabs_changed"] = true // the page loads again; another refusal keeps what was typed
			}
			writeJSON(w, refusalStatus(rf.Kind), answer)
		default:
			oplog.Logf("%s %s: %v", r.Method, r.URL.Path, err)
			http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		}
	}
}

// tasksRouteHeld: tasksRoute for a handler that writes under the page lock
// (writesPages), which hands it the lock's value.
func tasksRouteHeld(h func(ph shared.PagesHeld, w http.ResponseWriter, r *http.Request) error) func(ph shared.PagesHeld, w http.ResponseWriter, r *http.Request) {
	return func(ph shared.PagesHeld, w http.ResponseWriter, r *http.Request) {
		tasksRoute(func(w http.ResponseWriter, r *http.Request) error { return h(ph, w, r) })(w, r)
	}
}

// What a write (a task's or a page's) says whose files the store placed,
// but not all of them for good, or not in the history (landingSaid).
const (
	savedInPart       = "Saved in part, not committed: check it (Zonewiki's log says what failed)."
	putBackInPart     = "Not saved whole: its files were changed meanwhile. Check it, then do it again (Zonewiki's log says more)."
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
// What was saved but for what it says of its user alone says itself which
// (tasks.OwnNotKept).
func landingSaid(err error) (said string, ok bool) {
	if said, ok = tasks.OwnNotKept(err); ok {
		return said, ok
	}
	return worstSaid(pagefiles.LandingLeftBy(err))
}

// worstSaid: landingSaid's words for what the branches of an error say, the
// worst of them; one whose files didn't stay (LandingLeft.PutBack) is never
// said to be saved.
func worstSaid(left pagefiles.LandingLeft) (said string, ok bool) {
	switch {
	case left.PutBack && left.InPart:
		return putBackInPart, true
	case left.InPart, left.NotCommitted && left.NotMade: // a change not made beside one placed: saved in part
		return savedInPart, true
	case left.NotCommitted:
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
// (a pin is a pill of the switcher and nothing else).
func (sv *Server) apiNewList(ph shared.PagesHeld, w http.ResponseWriter, r *http.Request) error {
	user := userOf(r)
	name, place, err := newListFields(r)
	if err != nil {
		return err
	}
	const pin = true
	private, group, _ := newListPlace(place)
	ref, err := sv.wk.Tasks.CreateListOp(ph, user, name, private, pin, group, "")
	if err != nil {
		return err
	}
	made := listChoice{Ref: ref, Private: private}
	if l, ok := sv.wk.Tasks.TaskLists(user)[ref]; ok {
		made = sv.listChoiceOf(sv.newReq(r), l, "")
	}
	writeJSON(w, http.StatusCreated, struct {
		listChoice
		Pinned bool `json:"pinned"`
	}{made, pin})
	return nil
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
	mux.HandleFunc("POST /api/tasks/settings", sv.writesPages(tasksRouteHeld(sv.tasksSettingsRoute)))
	mux.HandleFunc("POST /api/tasks/lists", sv.writesPages(tasksRouteHeld(sv.apiNewList)))
	mux.HandleFunc("GET /api/tasks/closed", tasksRoute(sv.apiClosed))
	mux.HandleFunc("GET /api/tasks/closed-years", tasksRoute(sv.apiClosedYears))
	mux.HandleFunc("GET /api/tasks/closed-count", tasksRoute(sv.apiClosedCount))
	mux.HandleFunc("GET /api/tasks/due-count", sv.apiDueCount)
	mux.HandleFunc("POST /api/tasks", tasksRoute(sv.apiCreateTask))
	mux.HandleFunc("GET /api/tasks/{id}/card", tasksRoute(sv.apiTaskCard))
	mux.HandleFunc("PUT /api/tasks/{id}", tasksRoute(sv.apiUpdateTask))
	mux.HandleFunc("POST /api/tasks/{id}/toggle-check", tasksRoute(sv.apiToggleCheck))
	mux.HandleFunc("POST /api/tasks/{id}/comments", tasksRoute(sv.apiAddComment))
	mux.HandleFunc("PUT /api/tasks/{id}/comments/{cid}", tasksRoute(sv.apiEditComment))
	mux.HandleFunc("DELETE /api/tasks/{id}/comments/{cid}", tasksRoute(sv.apiDeleteComment))
	mux.HandleFunc("DELETE /api/tasks/{id}", tasksRoute(sv.apiDeleteTask))
	mux.HandleFunc("POST /api/tasks/batch-delete", tasksRoute(sv.apiBatchDelete))
	// An import can put tasks into a space: under the page lock, as an
	// upload is, so none lands in a space as it ends (spaceEndRoute).
	mux.HandleFunc("GET /api/tasks/export", tasksRoute(sv.apiExport))
	mux.HandleFunc("POST /api/tasks/import", sv.writesPages(tasksRouteHeld(sv.apiImport)))
	mux.HandleFunc("POST /api/tasks/batch-complete", tasksRoute(sv.apiBatchComplete))
	mux.HandleFunc("POST /api/tasks/reorder", tasksRoute(sv.apiReorder))
	mux.HandleFunc("POST /api/tasks/batch-tag", tasksRoute(sv.apiBatchTag))
	mux.HandleFunc("POST /api/tasks/batch-update", tasksRoute(sv.apiBatchUpdate))
}

// apiTask and apiTasks: tasks as every route answers them to who asks, with
// their news for them (tasks.APITask), in sharing mode with none
// (newsReader).
func (sv *Server) apiTask(r *http.Request, t *access.Task) tasks.APITask {
	return sv.wk.Tasks.APITaskFor(newsReader(userOf(r), sharingOn(r)), t)
}

func (sv *Server) apiTasks(r *http.Request, ts []*access.Task) []tasks.APITask {
	return sv.wk.Tasks.APITasks(newsReader(userOf(r), sharingOn(r)), ts)
}

// newsReader: user, or in sharing mode nobody: what others wrote to the user
// isn't shown then (HasUpdatesFor).
func newsReader(user asker.Asker, sharing bool) asker.Asker {
	if sharing {
		return asker.Asker{}
	}
	return user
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

// queryScope: the scope a request names among the lists the user sees, and
// who its tasks are asked for: the user, for Updates whose news may be told
// (newsReader: in sharing mode nobody's, so it holds no task):
// ?updates=1 Updates (UpdatesScope), ?lists= several ("|" between), ?list=
// its source (SourceScope: mine My tasks, to who has them, a list by its
// ref, all every task), as ScopeFilter takes them; "" for every task.
// (?mine=1 is no scope: /tasks redirects it, tasksPage.)
func (sv *Server) queryScope(r *http.Request, lists map[string]wiki.ListInfo) (who asker.Asker, scope string) {
	who = userOf(r)
	hasMine := sv.wk.Tasks.HasMine(who)
	switch s := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("lists"))); {
	case tasksyntax.IsTrue(r.URL.Query().Get("updates")):
		scope = tasksyntax.UpdatesScope
	case s == tasksyntax.MineScope && !hasMine:
		scope = "" // All tasks, as SourceScope gives list=mine to who has no My tasks
	case s != "":
		scope = s
	default:
		scope = tasksyntax.SourceScope(r.URL.Query().Get("list"), lists, hasMine)
	}
	if scope == tasksyntax.UpdatesScope { // however it was written
		who = newsReader(who, sharingOn(r))
	}
	return who, scope
}

// apiListTasks answers GET /api/tasks: the tasks the user sees, as a
// task list asks for them.
func (sv *Server) apiListTasks(w http.ResponseWriter, r *http.Request) error {
	// Zone-Tasks: the word of the tasks the page holds (TasksWord of ?held=, read
	// before them: a write in between only shows as one more change).
	w.Header().Set("Zone-Tasks", sv.wk.Tasks.TasksWord(userOf(r), heldScopes(r)...))
	// ?list= (mine, all among them), ?lists=, ?updates=1: the tasks a
	// view of that scope shows (queryScope), which is what a task list
	// asks for; without, all. Updates' are open and closed (ViewTasks).
	user := userOf(r)
	tasks, lists := sv.wk.Access.TaskFiles.Open(user), sv.wk.Tasks.TaskLists(user)
	if who, scope := sv.queryScope(r, lists); scope != "" {
		tasks = sv.wk.Tasks.ViewTasks(who, tasks, lists, func() []*access.Task { return sv.wk.Tasks.RecentUpdates(who) }, scope)
	}
	// ?with=order: {tasks, order}, with the user's own order of My tasks
	// (MineOrder), which that view lays over the lists' order.
	if r.URL.Query().Get("with") == "order" {
		writeJSON(w, http.StatusOK, map[string]any{"tasks": sv.apiTasks(r, tasks), "order": sv.wk.Tasks.MineOrder(user)})
		return nil
	}
	writeJSON(w, http.StatusOK, sv.apiTasks(r, tasks))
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
	// closed tasks of the scope the request names (?list=, mine too:
	// queryScope) that the filter field's words take (?q=: taskFilter),
	// the latest closed first, the first N (more when ?task=<id> is
	// further down: a link to that task), and how many there are. The
	// view shows a page; a year of a team's closed tasks is far more
	// than it shows. Without limit: every closed task of the year the
	// user sees.
	q := r.URL.Query()
	if q.Get("limit") == "" {
		writeJSON(w, http.StatusOK, sv.apiTasks(r, sv.wk.Access.TaskFiles.ClosedInYear(userOf(r), year)))
		return nil
	}
	limit, err := strconv.Atoi(q.Get("limit"))
	if err != nil || limit < 1 {
		return refusal.Refuse(wiki.MsgTaskLimitInvalid)
	}
	user := userOf(r)
	lists := sv.wk.Tasks.TaskLists(user)
	who, scope := sv.queryScope(r, lists)
	in, filter := sv.wk.Tasks.ScopeFilter(who, scope, lists), sv.wk.Tasks.ParseTaskFilter(q.Get("q"), taskmodel.SharedOwner())
	reader := newsReader(user, sharingOn(r))
	page, total := sv.wk.Access.TaskFiles.ClosedPage(user, year, func(t *access.Task) bool { return in(t) && filter.Matches(sv.wk.Tasks, t, user, reader) },
		min(limit, closedPageMax), q.Get("task"))
	writeJSON(w, http.StatusOK, map[string]any{"tasks": sv.apiTasks(r, page), "total": total})
	return nil
}

// apiClosedYears answers GET /api/tasks/closed-years: the years that have
// closed tasks of the scope the request names.
func (sv *Server) apiClosedYears(w http.ResponseWriter, r *http.Request) error {
	who, scope := sv.queryScope(r, sv.wk.Tasks.TaskLists(userOf(r)))
	writeJSON(w, http.StatusOK, map[string]any{"years": sv.wk.Tasks.ClosedYearsIn(who, scope)})
	return nil
}

// apiClosedCount answers GET /api/tasks/closed-count: how many tasks of the
// scope the request names were closed this year.
func (sv *Server) apiClosedCount(w http.ResponseWriter, r *http.Request) error {
	lists := sv.wk.Tasks.TaskLists(userOf(r))
	who, scope := sv.queryScope(r, lists)
	in := sv.wk.Tasks.ScopeFilter(who, scope, lists)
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
	// updates: what is new for the user, of every kind: the sidebar's bell.
	out := struct {
		wiki.TaskCounts
		Places  map[string]wiki.TaskCounts `json:"places,omitzero"`
		Watched int                        `json:"watched,omitempty"`
		Updates int                        `json:"updates,omitempty"`
	}{TaskCounts: sv.taskCountsOnce(rq), Watched: sv.wk.News.WatchCount(rq), Updates: sv.updatesCount(rq)}
	if r.URL.Query().Get("places") != "" {
		out.Places = sv.placeCounts(rq)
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
	writeJSON(w, http.StatusCreated, sv.apiTask(r, t))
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
	writeJSON(w, http.StatusOK, sv.apiTask(r, t))
	return nil
}

// apiToggleCheck answers POST /api/tasks/{id}/toggle-check: ticks or
// unticks the checkbox of the task's notes that the view shows at {idx} with
// the key {key}, as {on} says (ToggleNoteCheck).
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
	var on *bool
	if data.Has("on") {
		want, err := tasklogic.AsBool(data["on"], "on")
		if err != nil {
			return err
		}
		on = &want
	}
	var key *string
	if data.Has("key") {
		said, err := tasklogic.AsStr(data["key"], "key")
		if err != nil {
			return err
		}
		key = &said
	}
	t, err := sv.wk.Tasks.ToggleNoteCheck(userOf(r), r.PathValue("id"), idx, key, on)
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, sv.apiTask(r, t))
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
	writeJSON(w, http.StatusCreated, sv.apiTask(r, t))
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
	tasks, _, err := sv.wk.Tasks.TagTasks(userOf(r), ids, tags[0], tags[1], commitwords.TasksTagged.Say())
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, sv.apiTasks(r, tasks))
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

// commentWas: the comment without an id a change means, as it was read
// ({"was": {at, text}}; tasklogic.TaskComment); nil where data has none.
func commentWas(data jsonobj.Obj) (*taskmodel.Comment, error) {
	if data.Null("was") {
		return nil, nil
	}
	o, _ := jsonobj.As[jsonobj.Obj](data["was"]) // no object: its text is missing
	text, err := tasklogic.AsStr(o["text"], "was.text")
	if err != nil {
		return nil, err
	}
	at, err := tasklogic.AsStr(o["at"], "was.at")
	return &taskmodel.Comment{At: at, Text: text}, err
}

// apiEditComment answers PUT /api/tasks/{id}/comments/{cid}: the comment's
// text {text}; one without an id told by {was}, which gets the id cid.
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
	was, err := commentWas(data)
	if err != nil {
		return err
	}
	sv.wk.Access.TaskFiles.Lock()
	defer sv.wk.Access.TaskFiles.Unlock()
	active, closed, t, err := sv.wk.Tasks.FindForWriteLocked(userOf(r), r.PathValue("id"))
	if err != nil {
		return err
	}
	i, err := tasklogic.TaskComment(t, r.PathValue("cid"), was)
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
	writeJSON(w, http.StatusOK, sv.apiTask(r, t))
	return nil
}

// apiDeleteComment answers DELETE /api/tasks/{id}/comments/{cid}, with a
// body only for a comment without an id: {was}, as in apiEditComment.
func (sv *Server) apiDeleteComment(w http.ResponseWriter, r *http.Request) error {
	var was *taskmodel.Comment
	if r.ContentLength != 0 {
		data, err := jsonObject(r)
		if err != nil {
			return err
		}
		if was, err = commentWas(data); err != nil {
			return err
		}
	}
	sv.wk.Access.TaskFiles.Lock()
	defer sv.wk.Access.TaskFiles.Unlock()
	active, closed, t, err := sv.wk.Tasks.FindForWriteLocked(userOf(r), r.PathValue("id"))
	if err != nil {
		return err
	}
	i, err := tasklogic.TaskComment(t, r.PathValue("cid"), was)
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
	writeJSON(w, http.StatusOK, sv.apiTask(r, t))
	return nil
}

// apiBatchDelete answers POST /api/tasks/batch-delete: the tasks {ids}
// deleted for good (DeleteTasks).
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
	if err := sv.wk.Tasks.DeleteTasks(userOf(r), ids, commitwords.TasksDeleted.Say()); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// apiExport: the tasks a view shows (?list=, mine and all too, ?lists=, ?tag=, ?assignee=, as an embed's params;
// none: every task the user sees), open and closed of every year,
// as a file to save: {zone_tasks: 1, list, tag, exported_at, tasks}, each
// task as the API shows it (with the list it is in). apiImport reads it back.
func (sv *Server) apiExport(w http.ResponseWriter, r *http.Request) error {
	lists := sv.wk.Tasks.TaskLists(userOf(r))
	who, list := sv.queryScope(r, lists)
	tag, assignee := strings.TrimSpace(r.URL.Query().Get("tag")), r.URL.Query().Get("assignee")
	// As a reader: what the user sees (a task of a list for some lying in
	// another folder too), without the write lock, so an export of a
	// team's years holds up no write while it reads.
	active, closed, err := sv.wk.Access.TaskFiles.ReadAllStrict(userOf(r))
	if err != nil {
		return err
	}
	tasks := []*access.Task{}
	in := sv.wk.Tasks.ScopeFilter(who, list, lists)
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
	writeJSON(w, http.StatusOK, map[string]any{"zone_tasks": 1, "list": list, "tag": tag, "exported_at": sv.wk.Tasks.Timestamp(),
		"tasks": sv.wk.Tasks.APITasks(asker.Asker{}, tasks)}) // a file, for whoever gets it: nobody's news
	return nil
}

// apiImport adds an export's tasks: {file, list, tag, new, also}, as
// ImportTasksOp adds them. file is what apiExport wrote (or a bare list of
// tasks). Answers {added, skipped, ids, elsewhere (when some were left out
// as files of their ids are, or may be, in another space), private (when some were left out:
// exported private, and the importer has no private folder), inbox (when
// some went to the importer's Inbox, tagged imported, instead of where they
// asked), unassigned (when some others lost their assignee)}: ids, the added tasks', for the
// notice's Undo (batch-delete).
func (sv *Server) apiImport(ph shared.PagesHeld, w http.ResponseWriter, r *http.Request) error {
	data, err := jsonObject(r)
	if err != nil {
		return err
	}
	str := func(k string) string { s, _ := jsonobj.As[string](data[k]); return s }
	got, err := sv.wk.Tasks.ImportTasksOp(ph, userOf(r), data["file"], str("list"), str("tag"), str("new"), str("also"))
	if err != nil {
		return err
	}
	out := map[string]any{"added": len(got.IDs), "skipped": got.Skipped, "ids": got.IDs}
	if got.Elsewhere > 0 {
		out["elsewhere"] = got.Elsewhere
	}
	if got.Private > 0 {
		out["private"] = got.Private
	}
	if got.Inbox > 0 {
		out["inbox"] = got.Inbox
	}
	if got.Unassigned > 0 {
		out["unassigned"] = got.Unassigned
	}
	writeJSON(w, http.StatusOK, out)
	return nil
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
	// Of two owners' tasks of one id the first the user may change (of those
	// the call changes: open ones to close, closed ones to reopen).
	open := func(t *access.Task) bool { return t.IsOpen() }
	may := func(t *access.Task) bool { return sv.wk.Tasks.MayChangeTask(userOf(r), t) }
	asked := func(tasks []*access.Task) []*access.Task { return tasklogic.FirstOfIDs(tasks, set, may) }
	if wontDo {
		moving := asked(tasklogic.SelectTasks(active, open))
		for _, t := range moving {
			t.ClosedAt, t.WontDo = stamp, true
			sv.wk.Tasks.LogEvent(t, userOf(r).Name, "wontdo", "", "")
			updated = append(updated, t)
		}
		active = tasklogic.Without(active, moving...)
		closed = append(closed, moving...)
	} else if markCompleted {
		done := asked(tasklogic.SelectTasks(active, open))
		for _, t := range tasklogic.SelectTasks(done, func(t *access.Task) bool { return t.Keep }) {
			sv.wk.Tasks.KeepDone(userOf(r), t) // stays open, back in the pool
			updated = append(updated, t)
		}
		moving := tasklogic.SelectTasks(done, func(t *access.Task) bool { return !t.Keep })
		var spawned []*access.Task
		for _, t := range moving {
			if s := sv.wk.Tasks.CompleteTask(userOf(r), t, stamp, active); s != nil {
				spawned = append(spawned, s)
			}
			updated = append(updated, t)
		}
		active = append(tasklogic.Without(active, moving...), spawned...)
		closed = append(closed, moving...)
	} else {
		moving, left := tasklogic.ToReopen(closed, set, data, userOf(r).Name, may)
		for _, t := range moving {
			active = sv.wk.Tasks.UncompleteTask(userOf(r), t, t.Owner, active, set)
			updated = append(updated, t)
		}
		closed = tasklogic.Without(closed, moving...)
		active = append(active, moving...)
		tasklogic.PlaceReopened(active, moving)
		updated = append(updated, left...) // answered too, closed as they are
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
	writeJSON(w, http.StatusOK, sv.apiTasks(r, updated))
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
	var named []string // the tasks the moves name
	for i, raw := range rawMoves {
		m, isObj := jsonobj.As[jsonobj.Obj](raw)
		ok = ok && isObj
		placed[i].ID, _ = jsonobj.As[string](m["id"])
		placed[i].After, _ = jsonobj.As[string](m["after"])
		placed[i].Before, _ = jsonobj.As[string](m["before"])
		named = append(named, slices.DeleteFunc([]string{placed[i].ID, placed[i].After, placed[i].Before}, func(id string) bool { return id == "" })...)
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
	active, err := sv.wk.Access.TaskFiles.ReadOpenStrict(userOf(r), named...)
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
		o, _ := jsonobj.As[jsonobj.Obj](c)
		if id, _ := jsonobj.As[string](o["id"]); id == "" { // an empty one too: IDList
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
	byID := map[string]*access.Task{} // of two of one id the first, as FindForWriteLocked
	for _, t := range slices.Backward(slices.Concat(active, closed)) {
		byID[t.ID] = t
	}
	updated := []*access.Task{}
	var own tasks.Own // kept in the user's own files once all are written
	mentioned := map[*access.Task][]string{}
	before := tasks.AssignedBefore{}
	space := map[*access.Task]access.Owner{} // where each was: one that came into another goes on top there
	for _, change := range changes {
		id, _ := jsonobj.As[string](change["id"])
		t := byID[id]
		if t == nil {
			continue
		}
		before[id], space[t] = t.Assignee, t.Owner
		// As one task's update changes its fields (ChangeTaskFields): a text
		// that changed meanwhile is a conflict, and who a description names
		// now is logged and told.
		who, keep, err := sv.wk.Tasks.ChangeTaskFields(userOf(r), t, change)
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
		updated, own, mentioned[t] = append(updated, t), append(own, keep...), who
	}
	msg := sv.arrivedOnTop(active, updated, space)
	var notKept error // the tasks are written, and told, all the same
	if len(updated) > 0 {
		if err := sv.wk.Access.TaskFiles.WriteBothLocked(userOf(r), active, closed, msg); err != nil {
			return own.KeepAfter(err)
		}
		notKept = own.Keep()
		sv.wk.News.TellAssigned(userOf(r).Name, before, updated...)
		for _, t := range updated {
			sv.wk.News.TellMentioned(userOf(r).Name, t, mentioned[t])
		}
	}
	if notKept != nil {
		return notKept
	}
	writeJSON(w, http.StatusOK, sv.apiTasks(r, updated))
	return nil
}
