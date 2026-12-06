// The task API's doors to a list's Moved out (wiki/movedout.go): what the
// space a task or a list left keeps of it, restored by who writes there,
// taken out for good by its owners.

package web

import (
	"net/http"
	"zonewiki/internal/wiki"
)

// movedOutRoutes registers the routes of Moved out.
func (sv *Server) movedOutRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/tasks/moved-out", tasksRoute(sv.apiMovedOut))
	// A restore can make a list in a space again: under PagesMu, as the
	// routes that make a list are, so none lands in a space as it ends.
	mux.HandleFunc("POST /api/tasks/moved-out/restore", sv.writesPages(tasksRoute(sv.apiMovedOutRestore)))
	mux.HandleFunc("POST /api/tasks/moved-out/remove", tasksRoute(sv.apiMovedOutRemove))
}

// apiMovedOut answers GET /api/tasks/moved-out?list=<address>: {entries,
// removable}, the list's Moved out, the latest first, and how many entries
// of its space's the asker may remove (wiki.MovedOutRemovable); a list of
// a space the asker isn't in as one there isn't.
func (sv *Server) apiMovedOut(w http.ResponseWriter, r *http.Request) error {
	entries, removable, err := sv.wk.MovedOutRemovable(userOf(r), r.URL.Query().Get("list"))
	if err != nil {
		return err
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": entries, "removable": removable})
	return nil
}

// movedOutFields: the list's address and the entry's id a write of Moved
// out names ({list, id}), and all: every entry the asker may remove
// ({list, all: true}, Remove's).
func movedOutFields(r *http.Request) (list, id string, all bool, err error) {
	data, err := jsonObject(r)
	if err != nil {
		return "", "", false, err
	}
	for k, v := range map[string]*string{"list": &list, "id": &id} {
		if data.Has(k) {
			if *v, err = wiki.AsStr(data[k], k); err != nil {
				return "", "", false, err
			}
		}
	}
	if data.Has("all") {
		if all, err = wiki.AsBool(data["all"], "all"); err != nil {
			return "", "", false, err
		}
	}
	return list, id, all, nil
}

// apiMovedOutRestore answers POST /api/tasks/moved-out/restore {list, id}:
// the entry restored (wiki.RestoreMovedOut), 201 with {tasks}, the tasks
// as they are back, and missing, what says the files that didn't come
// back, where any didn't.
func (sv *Server) apiMovedOutRestore(w http.ResponseWriter, r *http.Request) error {
	list, id, _, err := movedOutFields(r)
	if err != nil {
		return err
	}
	tasks, missing, err := sv.wk.RestoreMovedOut(userOf(r), list, id, "")
	if err != nil {
		return err
	}
	answer := map[string]any{"tasks": sv.wk.APITasks(tasks)}
	if len(missing) > 0 {
		answer["missing"] = wiki.MovedOutMissing(missing)
	}
	writeJSON(w, http.StatusCreated, answer)
	return nil
}

// apiMovedOutRemove answers POST /api/tasks/moved-out/remove {list, id}:
// the entry taken out of Moved out for good (wiki.RemoveMovedOut), 204;
// {list, all: true}: every entry of the list's space the asker may
// remove, of every list, in one commit (wiki.RemoveAllMovedOut), 200 with
// {removed}, how many.
func (sv *Server) apiMovedOutRemove(w http.ResponseWriter, r *http.Request) error {
	list, id, all, err := movedOutFields(r)
	if err != nil {
		return err
	}
	if all {
		n, err := sv.wk.RemoveAllMovedOut(userOf(r), list, "")
		if err != nil {
			return err
		}
		writeJSON(w, http.StatusOK, map[string]any{"removed": n})
		return nil
	}
	if err := sv.wk.RemoveMovedOut(userOf(r), list, id, ""); err != nil {
		return err
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
