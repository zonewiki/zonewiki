// Text as HTML for the browser's scripts: a page for the search modal's
// preview pane or a link's card (apiPagePreview), the editor's live preview
// (apiPreview), and task notes and comments (apiRenderNotes). The route
// table is in routes.go.

package web

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pages"
	"zonewiki/internal/place"
	"zonewiki/internal/render"
	"zonewiki/internal/shared"
	"zonewiki/internal/tasksyntax"
	"zonewiki/internal/wiki"
)

// apiPagePreview: a page for the search modal's preview pane, {title, html}:
// heading ids become data-pid (the page underneath has its own), tasks
// embeds are left out. With ?card=1, and &section=<a heading's id>, a link's
// preview card instead (noCard, pageCard).
func (sv *Server) apiPagePreview(w http.ResponseWriter, r *http.Request) {
	rq, slug, card := sv.newReq(r), r.PathValue("slug"), r.URL.Query().Get("card") == "1"
	if card && noCard(w, r, rq) {
		return
	}
	named, hidden := sv.wk.Access.NameFor(rq.User, slug), sv.wk.Pages.HiddenPage(rq, slug)
	if named == access.NameUnjudged && !hidden {
		sv.nameUnread(w, r, slug)
		return
	}
	if named != access.NameKept || hidden {
		http.NotFound(w, r)
		return
	}
	content, err := sv.wk.Pages.PageText(rq, slug)
	switch {
	case pages.IsNoPage(err):
		http.NotFound(w, r)
		return
	case err != nil:
		partUnread(w, r, err, "")
		return
	}
	if card {
		writeJSON(w, http.StatusOK, sv.pageCard(rq, slug, content, r.URL.Query().Get("section")))
		return
	}
	masked, stash := mdtext.MaskCode(content)
	masked = tasksyntax.TasksRE.ReplaceAllString(masked, "*(tasks)*")
	out := sv.renderMd(rq, mdtext.StripH1(mdtext.UnmaskCode(masked, stash)), RenderOpts{HeadingIDs: render.HeadingPID, Rel: slug + ".md"})
	writeJSON(w, http.StatusOK, M{"title": mdtext.PageTitle(content, slug), "html": out})
}

// apiPreview renders posted markdown (the editor's live preview, a task
// chip re-rendered alone: js/page.js rerenderTaskRef).
func (sv *Server) apiPreview(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if tooLarge(err) {
		tooLargeError(w, bodyMax)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	// Where the boxes it shows are in the text: the editor ticks there.
	w.Header().Set("Zone-Task-Marks", joinInts(render.TaskMarkOffsets(string(body), true, oplog.Logf)))
	// ?page=: the page being edited, for what depends on where the text is
	// (a private folder, or shared); only pages the user may see count.
	rq := sv.newReq(r)
	page, rel := r.URL.Query().Get("page"), ""
	if sv.wk.Access.NameFor(rq.Who(), page) != access.NameKept {
		page = ""
	} else {
		rel = page + ".md" // its relative upload links resolve as on the page
	}
	_, _ = io.WriteString(w, sv.renderMd(rq, string(body), RenderOpts{Page: page, Rel: rel}))
}

// joinInts: numbers as "1,2,3", for a header.
func joinInts(ns []int) string {
	parts := make([]string, len(ns))
	for i, n := range ns {
		parts[i] = strconv.Itoa(n)
	}
	return strings.Join(parts, ",")
}

// apiRenderNotes: task notes and comments as HTML, as pages render:
// {"notes": [text…], "comments": [text…]} → the same with HTML. A comment
// keeps its lines: a line's end is a line break. "note_tasks" and
// "comment_tasks" ([id…], as long as their texts) name the task of each
// text, whose owner's space its links resolve from (noteTasks); a text
// of no task the user sees ("", or none given), from no space.
// "note_lists" ([ref or null…], as long as the notes) names the list a
// note's task is going to (a new task's, one whose list the dialog
// changes): a note with a ref resolves from that list's owner's space
// instead (noteLists).
func (sv *Server) apiRenderNotes(w http.ResponseWriter, r *http.Request) {
	rq := sv.newReq(r)
	data, err := jsonObject(r)
	if err != nil {
		badRequestPage(w)
		return
	}
	out := M{}
	for _, key := range []string{"notes", "comments"} {
		var texts []string
		if !data.Null(key) {
			var ok bool
			if texts, ok = jsonobj.As[[]string](data[key]); !ok {
				badRequestPage(w)
				return
			}
		}
		tasks, ok := sv.noteTasks(rq, len(texts), data[strings.TrimSuffix(key, "s")+"_tasks"])
		if !ok {
			badRequestPage(w)
			return
		}
		var lists []*place.From
		if key == "notes" {
			if lists, ok = sv.noteLists(rq, tasks, data["note_lists"]); !ok {
				badRequestPage(w)
				return
			}
		}
		out[key] = sv.renderNotes(rq, notesOf(sv.wk.Tasks.TaskNames(rq.Who()), texts, tasks, lists), key == "comments")
		if key == "notes" {
			// Where each one's boxes are in its text: the dialog ticks there.
			marks := make([][]int, len(texts))
			for i, text := range texts {
				marks[i] = render.TaskMarkOffsets(text, false, oplog.Logf)
			}
			out["marks"], out["keys"] = marks, noteKeys(texts)
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// noteKeys: each of a list of notes' checkboxes' keys (render.TaskLineKeys),
// which a tick in the notes shown sends.
func noteKeys(texts []string) [][]string {
	keys := make([][]string, len(texts))
	for i, text := range texts {
		keys[i] = render.TaskLineKeys(text, false, oplog.Logf)
	}
	return keys
}

// noteTasks: the task of each of n texts that ids names (a JSON list of
// n task ids, or null or nothing: none), the one with exactly that id, or
// the copy it names (<id>@<space>),
// among the tasks the user sees (TasksByID: no prefix match, no
// recurring task's successor); nil for "" and an id of no such task.
// False where ids is not such a list.
func (sv *Server) noteTasks(rq *shared.Req, n int, ids json.RawMessage) ([]*access.Task, bool) {
	out := make([]*access.Task, n)
	if jsonobj.IsNull(ids) {
		return out, true
	}
	refs, ok := jsonobj.As[[]string](ids)
	if !ok || len(refs) != n {
		return nil, false
	}
	tasks := sv.wk.Tasks.TasksByID(rq.Who(), refs)
	for i, id := range refs {
		out[i] = tasks[strings.ToLower(id)]
	}
	return out, true
}

// noteLists: where each text's task (tasks, noteTasks: nil for a new
// one) is going that refs names (a JSON list of a list ref or null per
// text, or null or nothing: none): for a ref, the From of the owner the
// task put in that list by the user would have (Tasks.ListOwner, as Save
// reads it, a new task's general not made yet too),
// from no space where it names no list they see; nil for null. False
// where refs is not such a list.
func (sv *Server) noteLists(rq *shared.Req, tasks []*access.Task, refs json.RawMessage) ([]*place.From, bool) {
	out := make([]*place.From, len(tasks))
	if jsonobj.IsNull(refs) {
		return out, true
	}
	given, ok := jsonobj.As[[]*string](refs)
	if !ok || len(given) != len(tasks) {
		return nil, false
	}
	for i, ref := range given {
		if ref == nil {
			continue
		}
		f := place.FromNowhere()
		if owner, ok := sv.wk.Tasks.ListOwner(rq.Who(), *ref, tasks[i] == nil); ok {
			f = place.FromOwner(owner)
		}
		out[i] = &f
	}
	return out, true
}

// notesOf: texts as renderNotes takes them, each from the From its list
// gives (lists, noteLists; nil or none: not given), else from the owner's
// space of its task (place.FromOwner), from no space
// where it has none (nil); the task by its name of names, whatever its list.
func notesOf(names wiki.TaskNames, texts []string, tasks []*access.Task, lists []*place.From) []noteText {
	out := make([]noteText, len(texts))
	for i, text := range texts {
		out[i] = noteText{Text: text, From: place.FromNowhere()}
		if tasks[i] != nil {
			out[i].Task = names.Of(tasks[i])
		}
		switch {
		case i < len(lists) && lists[i] != nil:
			out[i].From = *lists[i]
		case tasks[i] != nil:
			out[i].From = place.FromOwner(tasks[i].Owner)
		}
	}
	return out
}
