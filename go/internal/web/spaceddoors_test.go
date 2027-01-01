package web

import (
	"archive/zip"
	"bytes"
	"cmp"
	_ "embed"
	"fmt"
	"maps"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/place"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// spacedDoorsAim: a place of the doors' probe as one wiki keeps it, with
// the commit head of the store that keeps it, bare (Head) and with its
// store (At: <hash>@<key>), and
// the main space's page as that wiki keeps it (Main).
type spacedDoorsAim struct {
	wikitest.DoorsAim
	Head, At, Main string
}

// spacedDoorsReq: what a probe sends: its path (and query), and a body:
// a form, a multipart form with a file (upload: its name and text), a
// JSON body or raw text; none where all are empty.
type spacedDoorsReq struct {
	path      string
	form      url.Values
	upload    [2]string
	json, raw string
}

// spacedDoorsProbe: what a door is asked of a place aimed at.
type spacedDoorsProbe func(a spacedDoorsAim) spacedDoorsReq

// spacedDoorsFree: an id no task has, for the task doors at a place
// without a task.
const spacedDoorsFree = "f4ee0000-0000-4000-8000-000000000001"

// spacedDoorsRows: a probe of every route the package registers but the
// exempt ones (spacedDoorsExempt), by the route, or the route, "#" and
// what tells it from another probe of it: the page, folder, upload,
// version, space, list or task it takes in its path, query or form aimed
// at the place.
var spacedDoorsRows = map[string]spacedDoorsProbe{
	"GET /_assets/{path...}": spacedDoorsGet(func(a spacedDoorsAim) string { return "/_assets/" + a.Folder + "/_assets/x.png" }),
	"GET /_tasks/files/{task}/_assets/{file}": spacedDoorsGet(func(a spacedDoorsAim) string {
		return "/_tasks/files/" + spacedDoorsTask(a) + "/_assets/x.png"
	}),
	"GET /api/page-preview/{slug...}":    spacedDoorsAt("/api/page-preview/", nil),
	"GET /diff-uncommitted/{slug...}":    spacedDoorsGet(func(a spacedDoorsAim) string { return "/diff-uncommitted/" + spacedDoorsDraft(a) }),
	"GET /diff/{rest...}":                spacedDoorsVersion("/diff/"),
	"GET /edit/{slug...}":                spacedDoorsAt("/edit/", nil),
	"GET /folder/{path...}":              spacedDoorsGet(func(a spacedDoorsAim) string { return "/folder/" + a.Folder }),
	"GET /history/{slug...}":             spacedDoorsAt("/history/", nil),
	"GET /page/{slug...}":                spacedDoorsAt("/page/", nil),
	"GET /private/{space}":               spacedDoorsSpace("/private/", "", nil),
	"GET /revision/{rest...}":            spacedDoorsVersion("/revision/"),
	"GET /spaces/{space}/_assets/{file}": spacedDoorsSpace("/spaces/", "/_assets/x.png", nil),
	"GET /spaces/{space}/{sub}/_assets/{file}": spacedDoorsGet(func(a spacedDoorsAim) string {
		user, sub, ok := strings.Cut(a.Addr, "/")
		if !ok {
			sub = "trips"
		}
		return "/spaces/" + user + "/" + sub + "/_assets/x.png"
	}),
	"GET /uploads/main/{file}": spacedDoorsGet(func(spacedDoorsAim) string { return "/uploads/main/x.png" }),
	"GET /uploads/{path...}":   spacedDoorsGet(func(a spacedDoorsAim) string { return "/uploads/" + a.Addr + "/x.png" }),
	"GET /uploads/{path...}#a space's task": spacedDoorsGet(func(a spacedDoorsAim) string {
		return "/uploads/_tasks/" + spacedDoorsTask(a) + "@" + a.Folder + "/x.png"
	}),
	"GET /view/uploads/main/{file}":       spacedDoorsGet(func(spacedDoorsAim) string { return "/view/uploads/main/x.html" }),
	"GET /view/{path...}":                 spacedDoorsGet(func(a spacedDoorsAim) string { return "/view/uploads/" + a.Addr + "/x.html" }),
	"POST /api/page-hash/{slug...}":       spacedDoorsAt("/api/page-hash/", url.Values{"hash": {"0"}}),
	"POST /api/save/{slug...}":            spacedDoorsAt("/api/save/", url.Values{"content": {"# Sneaked\n"}}),
	"POST /api/toggle-checkbox/{slug...}": spacedDoorsAt("/api/toggle-checkbox/", url.Values{"key": {"0"}, "on": {"true"}}),
	"POST /append/{slug...}":              spacedDoorsAt("/append/", url.Values{"content": {"sneaked"}}),
	"POST /delete/{slug...}":              spacedDoorsAt("/delete/", url.Values{}),
	"POST /move-folder/{path...}": func(a spacedDoorsAim) spacedDoorsReq {
		return spacedDoorsReq{path: "/move-folder/" + a.Folder, form: url.Values{"path": {a.Folder + "-moved"}, "confirmed": {"1"}}}
	},
	"POST /promote/{slug...}": spacedDoorsAt("/promote/", url.Values{"name": {"promoted"}, "confirmed": {"1"}}),
	"POST /rename/{slug...}": func(a spacedDoorsAim) spacedDoorsReq {
		return spacedDoorsReq{path: "/rename/" + a.Rel, form: url.Values{"new_name": {a.Rel + "-renamed"}, "confirmed": {"1"}}}
	},
	"POST /restore-deleted/{rest...}":             spacedDoorsVersion("/restore-deleted/"),
	"POST /restore/{rest...}":                     spacedDoorsVersion("/restore/"),
	"POST /spaces/private/{user}/{space}/end":     spacedDoorsSpace("/spaces/private/alice/", "/end", url.Values{}),
	"POST /spaces/private/{user}/{space}/delete":  spacedDoorsSpace("/spaces/private/alice/", "/delete", url.Values{}),
	"POST /spaces/private/{user}/delete":          spacedDoorsSpace("/spaces/private/", "/delete", url.Values{}),
	"POST /spaces/{space}/delete":                 spacedDoorsSpace("/spaces/", "/delete", url.Values{}),
	"POST /spaces/private/{user}/{space}/restore": spacedDoorsSpace("/spaces/private/alice/", "/restore", url.Values{}),
	"POST /spaces/private/{space}/title":          spacedDoorsSpace("/spaces/private/", "/title", url.Values{"title": {"Sneaked"}}),
	"POST /spaces/{space}/archive":                spacedDoorsSpace("/spaces/", "/archive", url.Values{}),
	"POST /spaces/{space}/ask":                    spacedDoorsSpace("/spaces/", "/ask", url.Values{}),
	"POST /spaces/{space}/end":                    spacedDoorsSpace("/spaces/", "/end", url.Values{"confirmed": {"1"}}),
	"POST /spaces/{space}/leave":                  spacedDoorsSpace("/spaces/", "/leave", url.Values{}),
	"POST /spaces/{space}/listed":                 spacedDoorsSpace("/spaces/", "/listed", url.Values{"listed": {"1"}}),
	"POST /spaces/{space}/links": func(a spacedDoorsAim) spacedDoorsReq {
		return spacedDoorsSpace("/spaces/", "/links", url.Values{"target": {a.Rel}, "days": {"7"}})(a)
	},
	"POST /spaces/{space}/links/{id}/revoke": spacedDoorsSpace("/spaces/", "/links/000000000000/revoke", url.Values{}),
	"POST /spaces/{space}/members":           spacedDoorsSpace("/spaces/", "/members", url.Values{"members": {"bob:owns"}, "was": {""}, "confirmed": {"bob:owns"}}),
	"POST /spaces/{space}/restore":           spacedDoorsSpace("/spaces/", "/restore", url.Values{}),
	"POST /spaces/{space}/title":             spacedDoorsSpace("/spaces/", "/title", url.Values{"title": {"Sneaked"}}),
	"POST /tell/{slug...}":                   spacedDoorsAt("/tell/", url.Values{"note": {"look"}}),
	"GET /groups/{group}":                    spacedDoorsSpace("/groups/", "", nil),
	"POST /groups/{group}/people":            spacedDoorsSpace("/groups/", "/people", url.Values{"people": {"bob"}, "owners": {"bob"}, "id": {""}, "was": {""}, "was-owners": {""}}),
	"POST /groups/{group}/rename":            spacedDoorsSpace("/groups/", "/rename", url.Values{"name": {"stolen"}, "id": {""}}),
	"POST /groups/{group}/leave":             spacedDoorsSpace("/groups/", "/leave", url.Values{}),
	"POST /groups/{group}/remove":            spacedDoorsSpace("/groups/", "/remove", url.Values{"id": {""}}),

	// The doors that take a page, a folder, an upload or a version in
	// their query or form.
	"GET /new": spacedDoorsGet(func(a spacedDoorsAim) string { return "/new?in=" + url.QueryEscape(a.Folder) }),
	"POST /new": func(a spacedDoorsAim) spacedDoorsReq {
		return spacedDoorsReq{path: "/new", form: url.Values{"slug": {a.Rel + "-new"}}}
	},
	"POST /new#in": spacedDoorsForm("/new", func(a spacedDoorsAim) url.Values { return url.Values{"slug": {"sneaked"}, "in": {a.Folder}} }),
	"POST /relink": spacedDoorsForm("/relink", func(a spacedDoorsAim) url.Values {
		return url.Values{"slug": {wikitest.DoorsGarden}, "on": {a.Rel}, "target": {wikitest.DoorsGarden}}
	}),
	"POST /relink#target": spacedDoorsForm("/relink", func(a spacedDoorsAim) url.Values {
		return url.Values{"slug": {place.MainSpaceName + "/" + wikitest.DoorsLost}, "on": {a.Main}, "target": {a.Rel}}
	}),
	"GET /import": spacedDoorsGet(func(a spacedDoorsAim) string { return "/import?for=" + url.QueryEscape(spacedDoorsFor(a)) }),
	"POST /import": func(a spacedDoorsAim) spacedDoorsReq {
		return spacedDoorsReq{path: "/import", form: url.Values{"folder": {a.Folder + "/vault"}, "for": {cmp.Or(spacedDoorsFor(a), "main")}}, upload: [2]string{"vault.zip", spacedDoorsZip}}
	},
	"POST /api/upload": func(a spacedDoorsAim) spacedDoorsReq {
		return spacedDoorsReq{path: "/api/upload", form: url.Values{"page": {a.Rel}}, upload: [2]string{"s.png", "sneaked"}}
	},
	"POST /api/upload#task": func(a spacedDoorsAim) spacedDoorsReq {
		return spacedDoorsReq{path: "/api/upload", form: url.Values{"task": {spacedDoorsTask(a)}, "new": {"1"}}, upload: [2]string{"s.png", "sneaked"}}
	},
	"GET /guide-proposals": spacedDoorsGet(func(a spacedDoorsAim) string {
		return "/guide-proposals?done=confirmed&page=" + url.QueryEscape(a.Rel)
	}),
	"POST /guide-proposals/confirm": func(a spacedDoorsAim) spacedDoorsReq {
		return spacedDoorsReq{path: "/guide-proposals/confirm", form: url.Values{"id": {"none"}}}
	},
	"POST /guide-proposals/dismiss": func(a spacedDoorsAim) spacedDoorsReq {
		return spacedDoorsReq{path: "/guide-proposals/dismiss", form: url.Values{"who": {"alice"}, "page": {a.Rel}}}
	},
	"POST /changes/undo": func(a spacedDoorsAim) spacedDoorsReq {
		return spacedDoorsReq{path: "/changes/undo?sha=" + a.Head, form: url.Values{}}
	},
	"POST /changes/undo#at": func(a spacedDoorsAim) spacedDoorsReq {
		return spacedDoorsReq{path: "/changes/undo?sha=" + url.QueryEscape(a.At), form: url.Values{}}
	},
	"POST /api/commit-file": spacedDoorsJSON("/api/commit-file", func(a spacedDoorsAim) string {
		return `{"filepath":"` + spacedDoorsDraft(a) + `.md"}`
	}),
	"POST /api/commit-all": spacedDoorsForm("/api/commit-all", func(spacedDoorsAim) url.Values { return url.Values{} }),
	"GET /uncommitted":     spacedDoorsGet(func(spacedDoorsAim) string { return "/uncommitted" }),
	"GET /api/uncommitted": spacedDoorsGet(func(spacedDoorsAim) string { return "/api/uncommitted" }),
	"GET /search":          spacedDoorsGet(func(a spacedDoorsAim) string { return "/search?q=" + url.QueryEscape(a.Word) }),
	"GET /api/search":      spacedDoorsGet(func(a spacedDoorsAim) string { return "/api/search?q=" + url.QueryEscape(a.Word) }),
	"GET /api/pages-list":  spacedDoorsGet(func(spacedDoorsAim) string { return "/api/pages-list" }),
	"GET /api/pages":       spacedDoorsGet(func(spacedDoorsAim) string { return "/api/pages" }),
	"GET /pages":           spacedDoorsGet(func(spacedDoorsAim) string { return "/pages" }),
	"GET /notes":           spacedDoorsGet(func(spacedDoorsAim) string { return "/notes" }),
	"GET /page/_deleted":   spacedDoorsGet(func(spacedDoorsAim) string { return "/page/_deleted" }),
	"GET /changes":         spacedDoorsGet(func(a spacedDoorsAim) string { return "/changes?under=" + url.QueryEscape(a.Folder) }),
	"GET /changes#all":     spacedDoorsGet(func(spacedDoorsAim) string { return "/changes?n=500" }),
	"GET /api/mentionable": spacedDoorsGet(func(a spacedDoorsAim) string { return "/api/mentionable?page=" + url.QueryEscape(a.Rel) }),
	"POST /watch":          spacedDoorsForm("/watch", func(a spacedDoorsAim) url.Values { return url.Values{"page": {a.Rel}} }),
	"POST /watch#folder":   spacedDoorsForm("/watch", func(a spacedDoorsAim) url.Values { return url.Values{"folder": {a.Folder}} }),
	"POST /watch/read":     spacedDoorsForm("/watch/read", func(spacedDoorsAim) url.Values { return url.Values{} }),
	"POST /api/preview": func(a spacedDoorsAim) spacedDoorsReq {
		return spacedDoorsReq{path: "/api/preview?page=" + url.QueryEscape(a.Rel), raw: "[[" + a.Rel + "]]"}
	},
	"POST /api/render-notes":       spacedDoorsJSON("/api/render-notes", func(a spacedDoorsAim) string { return `{"notes":["[[` + a.Rel + `]]"],"comments":[]}` }),
	"GET /{$}":                     spacedDoorsGet(func(spacedDoorsAim) string { return "/" }),
	"GET /spaces":                  spacedDoorsGet(func(spacedDoorsAim) string { return "/spaces" }),
	"GET /groups":                  spacedDoorsGet(func(spacedDoorsAim) string { return "/groups" }),
	"GET /updates":                 spacedDoorsGet(func(spacedDoorsAim) string { return "/updates" }),
	"GET /assistant":               spacedDoorsGet(func(spacedDoorsAim) string { return "/assistant" }),
	"GET /help/{name...}":          spacedDoorsGet(func(a spacedDoorsAim) string { return "/help/" + a.Rel }),
	"GET /help/screenshots/{file}": spacedDoorsGet(func(a spacedDoorsAim) string { return "/help/screenshots/" + url.PathEscape(a.Rel) + ".png" }),
	"GET /help":                    spacedDoorsGet(func(a spacedDoorsAim) string { return "/help?q=" + url.QueryEscape(a.Word) }),
	"POST /api/editor-choice":      spacedDoorsForm("/api/editor-choice", func(a spacedDoorsAim) url.Values { return url.Values{"page": {a.Rel}, "editor": {"markdown"}} }),

	// The task doors, at the place's task (its id, or one no task has)
	// and list (its space's address).
	"GET /tasks":         spacedDoorsGet(func(a spacedDoorsAim) string { return "/tasks?list=" + url.QueryEscape(spacedDoorsList(a)) }),
	"GET /api/tasks":     spacedDoorsGet(func(a spacedDoorsAim) string { return "/api/tasks?list=" + url.QueryEscape(spacedDoorsList(a)) }),
	"GET /api/tasks#key": spacedDoorsGet(func(a spacedDoorsAim) string { return "/api/tasks?list=" + url.QueryEscape(spacedDoorsListKey(a)) }),
	"POST /api/tasks#key": spacedDoorsJSON("/api/tasks", func(a spacedDoorsAim) string {
		return `{"title":"Sneaked","list":"` + spacedDoorsListKey(a) + `"}`
	}),
	"GET /api/tasks#all":      spacedDoorsGet(func(spacedDoorsAim) string { return "/api/tasks" }),
	"GET /api/tasks/headless": spacedDoorsGet(func(spacedDoorsAim) string { return "/api/tasks/headless" }),
	"GET /api/tasks/assignable": spacedDoorsGet(func(a spacedDoorsAim) string {
		return "/api/tasks/assignable?list=" + url.QueryEscape(spacedDoorsList(a))
	}),
	"GET /api/tasks/closed": spacedDoorsGet(func(a spacedDoorsAim) string { return "/api/tasks/closed?list=" + url.QueryEscape(spacedDoorsList(a)) }),
	"GET /api/tasks/closed-years": spacedDoorsGet(func(a spacedDoorsAim) string {
		return "/api/tasks/closed-years?list=" + url.QueryEscape(spacedDoorsList(a))
	}),
	"GET /api/tasks/closed-count": spacedDoorsGet(func(a spacedDoorsAim) string {
		return "/api/tasks/closed-count?list=" + url.QueryEscape(spacedDoorsList(a))
	}),
	"GET /api/tasks/due-count":              spacedDoorsGet(func(spacedDoorsAim) string { return "/api/tasks/due-count?places=1" }),
	"GET /api/tasks/export":                 spacedDoorsGet(func(a spacedDoorsAim) string { return "/api/tasks/export?list=" + url.QueryEscape(spacedDoorsList(a)) }),
	"POST /api/tasks/settings":              spacedDoorsJSON("/api/tasks/settings", func(a spacedDoorsAim) string { return `{"list":"` + spacedDoorsList(a) + `","set":{"keep":"1"}}` }),
	"POST /api/tasks/lists":                 spacedDoorsJSON("/api/tasks/lists", func(a spacedDoorsAim) string { return `{"name":"sneaked","for":"` + spacedDoorsFor(a) + `"}` }),
	"POST /api/tasks":                       spacedDoorsJSON("/api/tasks", func(a spacedDoorsAim) string { return `{"title":"Sneaked","list":"` + spacedDoorsList(a) + `"}` }),
	"GET /api/tasks/{id}/card":              spacedDoorsGet(func(a spacedDoorsAim) string { return "/api/tasks/" + spacedDoorsTask(a) + "/card" }),
	"PUT /api/tasks/{id}":                   spacedDoorsTaskJSON("", `{"title":"Sneaked"}`),
	"POST /api/tasks/{id}/toggle-check":     spacedDoorsTaskJSON("/toggle-check", `{"key":"0","on":true}`),
	"POST /api/tasks/{id}/comments":         spacedDoorsTaskJSON("/comments", `{"text":"Sneaked"}`),
	"PUT /api/tasks/{id}/comments/{cid}":    spacedDoorsTaskJSON("/comments/c0000000", `{"text":"Sneaked"}`),
	"DELETE /api/tasks/{id}/comments/{cid}": spacedDoorsTaskJSON("/comments/c0000000", ""),
	"DELETE /api/tasks/{id}":                spacedDoorsTaskJSON("", ""),
	"POST /api/tasks/batch-delete":          spacedDoorsJSON("/api/tasks/batch-delete", func(a spacedDoorsAim) string { return `{"ids":["` + spacedDoorsTask(a) + `"]}` }),
	"POST /api/tasks/batch-complete":        spacedDoorsJSON("/api/tasks/batch-complete", func(a spacedDoorsAim) string { return `{"ids":["` + spacedDoorsTask(a) + `"]}` }),
	"POST /api/tasks/batch-tag": spacedDoorsJSON("/api/tasks/batch-tag", func(a spacedDoorsAim) string {
		return `{"ids":["` + spacedDoorsTask(a) + `"],"add":["sneaked"]}`
	}),
	"POST /api/tasks/batch-update": spacedDoorsJSON("/api/tasks/batch-update", func(a spacedDoorsAim) string {
		return `{"tasks":[{"id":"` + spacedDoorsTask(a) + `","title":"Sneaked"}]}`
	}),
	"POST /api/tasks/reorder": spacedDoorsJSON("/api/tasks/reorder", func(a spacedDoorsAim) string {
		return `{"moves":[{"id":"` + spacedDoorsTask(a) + `","after":"","before":""}]}`
	}),
	"POST /api/tasks/import": spacedDoorsJSON("/api/tasks/import", func(a spacedDoorsAim) string {
		return `{"file":{"tasks":[{"id":"` + spacedDoorsTask(a) + `","title":"Sneaked"}]},"list":"` + spacedDoorsList(a) + `"}`
	}),
	"POST /tasks/rename": spacedDoorsForm("/tasks/rename", func(a spacedDoorsAim) url.Values { return url.Values{"tag": {a.Word}, "new_name": {"stolen"}} }),
	"POST /tasks/new-list": spacedDoorsForm("/tasks/new-list", func(a spacedDoorsAim) url.Values {
		return url.Values{"name": {"sneaked"}, "for": {spacedDoorsFor(a)}}
	}),
	"POST /tasks/rename-list": spacedDoorsForm("/tasks/rename-list", func(a spacedDoorsAim) url.Values {
		return url.Values{"list": {spacedDoorsList(a)}, "new_name": {"stolen"}}
	}),
	"POST /tasks/delete-list": spacedDoorsForm("/tasks/delete-list", func(a spacedDoorsAim) url.Values {
		return url.Values{"list": {spacedDoorsList(a)}, "to": {""}, "confirm": {"general#0"}}
	}),
	"POST /tasks/share-list": spacedDoorsForm("/tasks/share-list", func(a spacedDoorsAim) url.Values { return url.Values{"list": {spacedDoorsList(a)}} }),
	"POST /tasks/list-for":   spacedDoorsForm("/tasks/list-for", func(a spacedDoorsAim) url.Values { return url.Values{"list": {spacedDoorsList(a)}, "for": {"bob"}} }),
	"POST /tasks/pin-list":   spacedDoorsForm("/tasks/pin-list", func(a spacedDoorsAim) url.Values { return url.Values{"list": {spacedDoorsList(a)}, "pin": {"1"}} }),
	"POST /tasks/pin-order":  spacedDoorsForm("/tasks/pin-order", func(a spacedDoorsAim) url.Values { return url.Values{"list": {spacedDoorsList(a)}} }),
	"POST /tasks/mine-unassigned": spacedDoorsForm("/tasks/mine-unassigned", func(a spacedDoorsAim) url.Values {
		return url.Values{"list": {spacedDoorsList(a)}, "show": {"1"}}
	}),
	"POST /tasks/follow-list": spacedDoorsForm("/tasks/follow-list", func(a spacedDoorsAim) url.Values { return url.Values{"list": {spacedDoorsList(a)}, "follow": {"1"}} }),
}

// spacedDoorsExempt: the routes the probe doesn't ask, and why: none
// takes a page, a folder, an upload, a version, a space, a list or a
// task of the wiki's places, or its own tests ask it of them.
var spacedDoorsExempt = map[string]string{
	"/mcp":                                          "its tools: spacedtools_test.go in internal/mcp",
	"GET /git/{repo...}":                            "a store's clone, by token alone: gitweb_test.go here, the judge's table in internal/access",
	"POST /git/{repo...}":                           "the same",
	"GET /public/{path...}":                         "the program's own files",
	"GET /api/version":                              "the program's version",
	"GET /api/health":                               "ok, or the settings file's error",
	"GET /login":                                    "the sign-in page",
	"POST /login":                                   "signs in: a name and a password",
	"POST /logout":                                  "signs out",
	"GET /setup":                                    "the first-run page, only before the wiki is named",
	"POST /setup":                                   "the first-run page, only before the wiki is named",
	"GET /signup":                                   "asks for an account by mail, signed out",
	"POST /signup":                                  "asks for an account by mail, signed out",
	"GET /appearance":                               "light or dark for this browser",
	"POST /appearance":                              "light or dark for this browser",
	"GET /password":                                 "the caller's own password",
	"POST /password":                                "the caller's own password",
	"GET /password/forgot":                          "asks for a reset link by mail, signed out",
	"POST /password/forgot":                         "asks for a reset link by mail, signed out",
	"GET /share/{token}":                            "asked as nobody, it shows what the link reaches alone: shareweb_test.go here, openshare_test.go in internal/pages",
	"GET /share/{token}/page/{rest...}":             "the same: a page of the link's folder, asked as nobody",
	"GET /share/{token}/file/{name}":                "the same: a file the page in ?on= shows, asked as nobody",
	"GET /welcome/{token}":                          "a link's own page: sets one password",
	"POST /welcome/{token}":                         "a link's own page: sets one password",
	"GET /notifications":                            "the caller's own mail choices",
	"POST /notifications":                           "the caller's own mail choices",
	"POST /email":                                   "the caller's own mail address",
	"POST /email/resend":                            "the caller's own mail address",
	"GET /email/confirm/{token}":                    "the caller's own mail address",
	"POST /email/confirm/{token}":                   "the caller's own mail address",
	"POST /api/pin-space":                           "the caller's own pins; the space the form names is checked against their own menu (moreMenu.known): TestAPinOfNoSpaceOfTheirsIsOneAnswer",
	"POST /api/pin-space-order":                     "the order of the caller's own pins; a space that isn't theirs counts for nothing: TestAPinOfNoSpaceOfTheirsIsOneAnswer",
	"POST /updates/read":                            "the caller's own news, marked read",
	"POST /updates/unread":                          "the caller's own news, marked unread",
	"POST /api/notes":                               "makes the caller's own note",
	"POST /api/report":                              "mails what the caller typed to who runs the wiki, no place's files",
	"GET /private":                                  "redirects to the caller's own private home, made at the first visit",
	"POST /example-pages":                           "the shared example pages and the home page's line to them, nothing of a space's",
	"POST /groups":                                  "makes a group of the caller's, of no place yet",
	"POST /groups/includes":                         "an admin's: what a group is made of, names only",
	"POST /spaces":                                  "makes a space of the caller's, of no place yet",
	"GET /usage":                                    "counts of the wiki's use, for admins: numbers and user names",
	"POST /assistant/token":                         "the caller's own MCP token",
	"POST /assistant/revoke":                        "the caller's own MCP token",
	"POST /assistant/connections/{id}/revoke":       "the caller's own connections",
	"POST /assistant/connections/{id}/change":       "the caller's own connections; the spaces the form names (see=space:<name>) are checked by name against the caller's own (chooseReach, seesOffered); TestAConnectionsReach",
	"GET /.well-known/oauth-protected-resource":     "OAuth's own metadata",
	"GET /.well-known/oauth-protected-resource/mcp": "OAuth's own metadata",
	"GET /.well-known/oauth-authorization-server":   "OAuth's own metadata",
	"POST /oauth/register":                          "OAuth: a client's own registration",
	"GET /oauth/authorize":                          "OAuth: the caller's own consent",
	"POST /oauth/authorize":                         "OAuth: the caller's own consent; the spaces the form names (see=space:<name>) are checked by name against the caller's own (chooseReach, seesOffered); TestAConnectionsReach",
	"POST /oauth/token":                             "OAuth: the caller's own tokens",
	"POST /oauth/revoke":                            "OAuth: the caller's own tokens",
	"GET /import/progress":                          "a staged import's id, its stager's alone (ImportWork, UserImport: another's is 404); says a count, no page",
	"POST /import/apply":                            "a staged import's id, its stager's alone (UserImport: another's is 404); its folder was the stager's at POST /import, that row's, and ImportOp checks it again",
	"POST /import/cancel":                           "a staged import's id, its stager's alone (UserImport: another's is 404); removes that staged import, no place's files",
	"GET /admin":                                    "admins only: names and roles, no page",
	"GET /admin/users":                              "admins only: names and roles, no page",
	"GET /admin/wiki":                               "admins only: the wiki's settings, no page",
	"POST /admin/wiki/timezone":                     "admins only: the wiki's settings, no page",
	"POST /admin/wiki/listed-spaces":                "admins only: the wiki's settings, no page",
	"POST /admin/wiki/editor":                       "admins only: the wiki's settings, no page",
	"POST /admin/users/invite":                      "admins only: a user's account",
	"POST /admin/users/{name}/disable":              "admins only: a user's account",
	"POST /admin/users/{name}/enable":               "admins only: a user's account",
	"POST /admin/users/{name}/email":                "admins only: a user's account",
	"POST /admin/users/{name}/groups":               "admins only: a user's account",
	"POST /admin/users/{name}/remove":               "admins only: a user's account",
	"POST /admin/users/{name}/reset":                "admins only: a user's account",
	"POST /admin/users/{name}/revoke":               "admins only: a user's account",
	"POST /admin/users/{name}/role":                 "admins only: a user's account",
}

// spacedDoorsGet: a GET of the path the place gives.
func spacedDoorsGet(target func(a spacedDoorsAim) string) spacedDoorsProbe {
	return func(a spacedDoorsAim) spacedDoorsReq { return spacedDoorsReq{path: target(a)} }
}

// spacedDoorsForm: a post to path of the form the place gives.
func spacedDoorsForm(path string, form func(a spacedDoorsAim) url.Values) spacedDoorsProbe {
	return func(a spacedDoorsAim) spacedDoorsReq { return spacedDoorsReq{path: path, form: form(a)} }
}

// spacedDoorsJSON: a request to path with the JSON body the place gives.
func spacedDoorsJSON(path string, body func(a spacedDoorsAim) string) spacedDoorsProbe {
	return func(a spacedDoorsAim) spacedDoorsReq { return spacedDoorsReq{path: path, json: body(a)} }
}

// spacedDoorsTaskJSON: a request to the place's task's door at suffix,
// with the JSON body ("" none).
func spacedDoorsTaskJSON(suffix, body string) spacedDoorsProbe {
	return func(a spacedDoorsAim) spacedDoorsReq {
		return spacedDoorsReq{path: "/api/tasks/" + spacedDoorsTask(a) + suffix, json: body}
	}
}

// spacedDoorsAt: the door at prefix, aimed at the place's page.
func spacedDoorsAt(prefix string, form url.Values) spacedDoorsProbe {
	return func(a spacedDoorsAim) spacedDoorsReq { return spacedDoorsReq{path: prefix + a.Rel, form: form} }
}

// spacedDoorsVersion: the door at prefix, aimed at the place's page at
// its store's head.
func spacedDoorsVersion(prefix string) spacedDoorsProbe {
	return func(a spacedDoorsAim) spacedDoorsReq {
		return spacedDoorsReq{path: prefix + a.Rel + "/" + a.Head, form: url.Values{}}
	}
}

// spacedDoorsSpace: the door at prefix+<space>+suffix, the space the one
// its address names: a private space by its own name (journal).
func spacedDoorsSpace(prefix, suffix string, form url.Values) spacedDoorsProbe {
	return func(a spacedDoorsAim) spacedDoorsReq {
		name := a.Addr
		if _, own, ok := strings.Cut(a.Addr, "/"); ok && strings.HasPrefix(a.Addr, "~") {
			name = own
		}
		return spacedDoorsReq{path: prefix + name + suffix, form: form}
	}
}

// spacedDoorsTask: the place's task's id, one no task has where it has
// none.
func spacedDoorsTask(a spacedDoorsAim) string {
	if a.Task == "" {
		return spacedDoorsFree
	}
	return a.Task
}

// spacedDoorsDraft: the place's page left uncommitted, its page where it
// has none.
func spacedDoorsDraft(a spacedDoorsAim) string {
	if a.Draft == "" {
		return a.Rel
	}
	return a.Draft
}

// spacedDoorsFor: the place a form's "for" names for the place's space:
// the main space "", a private space of the asker's by its name, a
// group's by its address; alice's home as no group's ~alice (no "for"
// names another user's home).
func spacedDoorsFor(a spacedDoorsAim) string {
	switch {
	case a.Addr == "main":
		return ""
	case strings.HasPrefix(a.Addr, "~alice/"):
		return "private:" + strings.TrimPrefix(a.Addr, "~alice/")
	}
	return "group:" + a.Addr
}

// spacedDoorsZip: a zip of one note, for the import's door.
var spacedDoorsZip = func() string {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	f, _ := z.Create("note.md")
	_, _ = f.Write([]byte("# Note\n\nsneaked\n"))
	_ = z.Close()
	return b.String()
}()

// body: the request's body and its type ("" none).
func (r spacedDoorsReq) body(t *testing.T) (string, string) {
	t.Helper()
	switch {
	case r.upload[0] != "":
		var b bytes.Buffer
		mw := multipart.NewWriter(&b)
		for k, vs := range r.form {
			for _, v := range vs {
				if err := mw.WriteField(k, v); err != nil {
					t.Fatal(err)
				}
			}
		}
		fw, err := mw.CreateFormFile("file", r.upload[0])
		if err == nil {
			_, err = fw.Write([]byte(r.upload[1]))
		}
		if err != nil || mw.Close() != nil {
			t.Fatal(err)
		}
		return b.String(), mw.FormDataContentType()
	case r.json != "":
		return r.json, "application/json"
	case r.raw != "":
		return r.raw, "text/plain"
	case r.form != nil:
		return r.form.Encode(), "application/x-www-form-urlencoded"
	}
	return "", ""
}

// spacedDoorsRoutes: every route the package registers, read from its
// source as tests/test_places.py reads it.
func spacedDoorsRoutes(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	route := regexp.MustCompile(`HandleFunc\("([^"]+)"`)
	var out []string
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range route.FindAllStringSubmatch(string(b), -1) {
			if !slices.Contains(out, m[1]) {
				out = append(out, m[1])
			}
		}
	}
	slices.Sort(out)
	return out
}

// Every route the package registers has a row in the doors' probe, or is
// exempt with its reason, so a new route fails here until it is put in
// one; no row or exempt entry is of a route there isn't. Every row has
// its answer in the table, for each asker at each place they may not see
// (a no one's place aside, which is held to the wiki without its files),
// and the table has no other.
func TestSpacedDoorsCoverEveryRoute(t *testing.T) {
	t.Parallel()
	routes := spacedDoorsRoutes(t)
	rowed := map[string]bool{}
	for key := range spacedDoorsRows {
		route, _, _ := strings.Cut(key, "#")
		rowed[route] = true
		if !slices.Contains(routes, route) {
			t.Errorf("row %s: no such route", key)
		}
	}
	for _, r := range routes {
		if !rowed[r] && spacedDoorsExempt[r] == "" {
			t.Errorf("route %s: no row in spacedDoorsRows, nor exempt", r)
		}
		if rowed[r] && spacedDoorsExempt[r] != "" {
			t.Errorf("route %s: both a row and exempt", r)
		}
	}
	for r := range spacedDoorsExempt {
		if !slices.Contains(routes, r) {
			t.Errorf("exempt %s: no such route", r)
		}
	}
	var asks []wikitest.DoorsAsk
	for key := range spacedDoorsRows {
		for _, ask := range spacedDoorsAsks {
			for _, at := range ask.places {
				if !slices.Contains(wikitest.DoorsNoOnes, at) {
					asks = append(asks, spacedDoorsAsk(key, ask.who, at))
				}
			}
		}
	}
	wikitest.ReadDoorsTable(t, spacedDoorsTableJSON).Covers(t, append(asks, sharingDoorsAsks()...))
}

// spacedDoorsSide: one of the probe's wikis, its handler, and
// the bearer of alice's connection given dev alone.
type spacedDoorsSide struct {
	wk     *wiki.Wiki
	h      http.Handler
	bearer string
}

func spacedDoorsSideOf(t *testing.T, wk *wiki.Wiki) *spacedDoorsSide {
	t.Helper()
	wk.Store.Cfg.ShareLinks = true // or the routes that make and revoke them aren't there
	only := []string{"dev"}
	tokens, _, err := wk.Access.NewGrant("alice", "Claude", "", "claude.ai", access.Less{NoPrivate: true, Spaces: &only}, func(string) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	return &spacedDoorsSide{wk: wk, h: web(wk).NewHandler(), bearer: tokens.Access}
}

// aim: the place a with the commit head of the store that keeps it
// (main's for a place no store keeps).
func (s *spacedDoorsSide) aim(t *testing.T, a wikitest.DoorsAim) spacedDoorsAim {
	t.Helper()
	key, _, ok := place.StoreOf(a.Rel)
	if !ok {
		key = "main"
	}
	dir := filepath.Join(s.wk.Store.Cfg.Data, filepath.FromSlash(key))
	out, err := exec.Command("git", "-C", dir, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatalf("git rev-parse in %s: %v", dir, err)
	}
	head := strings.TrimSpace(string(out))
	return spacedDoorsAim{a, head, head + "@" + key, wikitest.DoorsAims()["main"].Rel} // form D: <hash>@<store>
}

// ask: the probe of key (a route, or a route and "#…") aimed at a, as
// who: a user's session, "" a visitor, "conn" alice's connection given
// dev alone, "sharing" alice in sharing mode; its answer, and what was asked (path and body).
func (s *spacedDoorsSide) ask(t *testing.T, key, who string, a wikitest.DoorsAim) (*httptest.ResponseRecorder, string) {
	t.Helper()
	req := spacedDoorsRows[key](s.aim(t, a))
	route, _, _ := strings.Cut(key, "#")
	method, _, _ := strings.Cut(route, " ")
	body, ctype := req.body(t)
	r := httptest.NewRequest(method, req.path, strings.NewReader(body))
	r.Host = "localhost"
	if ctype != "" {
		r.Header.Set("Content-Type", ctype)
	}
	switch who {
	case "":
	case "conn":
		r.Header.Set("Authorization", "Bearer "+s.bearer)
	case sharingDoorsAsker:
		r.AddCookie(gateSession(t, s.wk, "alice"))
		r.AddCookie(&http.Cookie{Name: sharingCookie, Value: "1"})
	default:
		r.Header.Set("Cookie", gateSession(t, s.wk, who).String())
	}
	w := httptest.NewRecorder()
	s.h.ServeHTTP(w, r)
	return w, req.path + "\n" + body
}

// spacedDoorsAnswer: what of a door's answer may tell a place: its status,
// whether it sends elsewhere and names the page there or in its text (as
// its rel spells it), and the words it holds of the places
// the asker doesn't see (but not those it was asked, which a search
// echoes).
type spacedDoorsAnswer struct {
	Code                     int
	Sends, SendsThere, Names bool
	Words                    []string
}

func spacedDoorsAnswerOf(w *httptest.ResponseRecorder, asked string, a wikitest.DoorsAim, unseen []string) spacedDoorsAnswer {
	body, loc := w.Body.String(), w.Header().Get("Location")
	names := func(s string) bool {
		return strings.Contains(s, a.Rel) || strings.Contains(s, url.PathEscape(a.Rel)) ||
			strings.Contains(s, url.QueryEscape(url.PathEscape(a.Rel))) || // in the login's next, of an address that had it escaped
			strings.Contains(s, strings.ReplaceAll(a.Rel, "~", "%7E"))
	}
	locPath, _, _ := strings.Cut(loc, "?")
	ans := spacedDoorsAnswer{Code: w.Code, Sends: loc != "", SendsThere: names(locPath), Names: names(body)}
	for _, word := range unseen {
		if (strings.Contains(body, word) || strings.Contains(loc, word)) && !strings.Contains(asked, word) {
			ans.Words = append(ans.Words, word)
		}
	}
	return ans
}

// spacedDoorsAsks: whom the probe asks, each at the places they may not
// see (DoorsAims's names): bob, outside dev and alice's places; a
// visitor; alice's connection given dev alone, at the main space; alice
// at no one's places.
var spacedDoorsAsks = []struct {
	who    string
	places []string
	unseen []string // the places whose words they mustn't be told
}{
	{"bob", []string{"dev", "home", "journal"}, []string{"dev", "home", "journal", "Dev"}},
	{"", []string{"home", "journal", "dev", "main"}, []string{"main", "dev", "home", "journal", "Dev"}},
	{"conn", []string{"main", "home"}, []string{"main", "home", "journal", "Dev"}},
	{"alice", wikitest.DoorsNoOnes, []string{"Dev"}},
}

// spacedDoorsChanged: the files of now that aren't as in was (or gone),
// by their path under data; and whether one of them held a word of unseen.
func spacedDoorsChanged(data string, was, now map[string]string, unseen []string) (paths []string, touched bool) {
	for p, text := range was {
		if now[p] == text {
			continue
		}
		rel, _ := filepath.Rel(data, p)
		paths = append(paths, rel)
		touched = touched || slices.ContainsFunc(unseen, func(w string) bool { return strings.Contains(text, w) })
	}
	for p := range now {
		if _, ok := was[p]; !ok {
			rel, _ := filepath.Rel(data, p)
			paths = append(paths, rel)
		}
	}
	slices.Sort(paths)
	return paths, touched
}

// spacedDoorsTableJSON: what each door answers who may not see a place, written
// down from the answers of a wiki kept in one repository, the layout
// before a repository per space (the file's "about": bar two doors).
//
//go:embed testdata/doors.json
var spacedDoorsTableJSON []byte

// String: the answer as the doors' table has it: its status and what that
// says, where it sends, and that it names the page.
func (a spacedDoorsAnswer) String() string {
	out := fmt.Sprint(a.Code)
	switch {
	case a.Code < 300:
		out += " answered"
	case a.Code < 400:
		out += " sent"
	case a.Code == http.StatusNotFound:
		out += " not there"
	case a.Code < 500:
		out += " refused"
	default:
		out += " failed"
	}
	if a.SendsThere {
		out += " to the page"
	} else if a.Sends {
		out += " elsewhere"
	}
	if a.Names {
		out += ", naming it"
	}
	return out
}

// spacedDoorsAsk: the ask of key by who at a place as the table names it.
func spacedDoorsAsk(key, who, at string) wikitest.DoorsAsk {
	if who == "" {
		who = "visitor"
	}
	return wikitest.DoorsAsk{Door: key, Asker: who, Place: at}
}

// Every door answers who may not see a place as the table has it
// (spacedDoorsTableJSON), at a no one's place, which no table has, as the
// same wiki without its files: its status, whether it sends elsewhere and
// names the page; neither tells a word of a place the asker doesn't see.
// A refused write leaves every wiki's files as they were; what alice
// writes at no one's places changes the same files of both wikis, none of
// a place she doesn't see. Each door writes in the same wiki, so the
// table holds in this order.
func TestSpacedDoorsAnswerAsTheTable(t *testing.T) {
	t.Parallel()
	spacedWk, bareWk := wikitest.DoorsWikis(t)
	spaced, bare := spacedDoorsSideOf(t, spacedWk), spacedDoorsSideOf(t, bareWk)
	aims := wikitest.DoorsAims()
	table := wikitest.ReadDoorsTable(t, spacedDoorsTableJSON)
	before := map[*spacedDoorsSide]map[string]string{}
	for _, side := range []*spacedDoorsSide{spaced, bare} {
		before[side] = wikitest.DoorsFiles(t, side.wk)
	}
	keys := slices.Sorted(maps.Keys(spacedDoorsRows))
	for _, ask := range spacedDoorsAsks {
		var unseen []string
		for _, u := range ask.unseen {
			unseen = append(unseen, aims[u].Word)
		}
		for _, key := range keys {
			for _, at := range ask.places {
				answer := func(side *spacedDoorsSide) spacedDoorsAnswer {
					w, asked := side.ask(t, key, ask.who, aims[at])
					a := spacedDoorsAnswerOf(w, asked, aims[at], unseen)
					if len(a.Words) > 0 {
						t.Errorf("%s by %q at %s tells %v", key, ask.who, at, a.Words)
					}
					return a
				}
				got := answer(spaced)
				if !slices.Contains(wikitest.DoorsNoOnes, at) {
					table.Holds(t, spacedDoorsAsk(key, ask.who, at), got.String())
				} else if want := answer(bare); !reflect.DeepEqual(got, want) {
					t.Errorf("%s by %q at %s: %+v, without its files %+v", key, ask.who, at, got, want)
				}
			}
		}
		changed := map[*spacedDoorsSide][]string{}
		for side, files := range before {
			now := wikitest.DoorsFiles(t, side.wk)
			paths, touched := spacedDoorsChanged(side.wk.Store.Cfg.Data, files, now, unseen)
			if touched || ask.who != "alice" && len(paths) > 0 {
				t.Errorf("%q's writes changed %v", ask.who, paths)
			}
			changed[side], before[side] = paths, now
		}
		if !slices.Equal(changed[spaced], changed[bare]) {
			t.Errorf("%q's writes changed %v spaced, %v bare", ask.who, changed[spaced], changed[bare])
		}
	}
}

// An undo tells who may not see a place nothing of its store's head
// commit: it is answered as an undo of a commit no store has, by the
// bare hash and by <hash>@<store> alike.
func TestSpacedUndoTellsNoVersion(t *testing.T) {
	t.Parallel()
	spacedWk, _ := wikitest.DoorsWikis(t)
	spaced := spacedDoorsSideOf(t, spacedWk)
	aims := wikitest.DoorsAims()
	for _, ask := range spacedDoorsAsks[:3] {
		header := http.Header{}
		switch ask.who {
		case "":
		case "conn":
			header.Set("Authorization", "Bearer "+spaced.bearer)
		default:
			header.Set("Cookie", gateSession(t, spacedWk, ask.who).String())
		}
		for _, at := range ask.places {
			a := spaced.aim(t, aims[at])
			missing := strings.Repeat("0", len(a.Head))
			for _, c := range [][2]string{{a.Head, missing}, {a.At, strings.Replace(a.At, a.Head, missing, 1)}} {
				answer := func(sha string) spacedDoorsAnswer {
					w := gatesDo(t, spaced.h, "POST", "localhost", "/changes/undo?sha="+url.QueryEscape(sha), header, url.Values{})
					return spacedDoorsAnswerOf(w, "", a.DoorsAim, nil)
				}
				if got, want := answer(c[0]), answer(c[1]); !reflect.DeepEqual(got, want) {
					t.Errorf("undo of %s by %q: %+v; of no store's commit %+v", c[0], ask.who, got, want)
				}
			}
		}
	}
}

// The doors' probe asks something: alice reads every place's page, task
// and draft, and has her private space journal, bob reads the main
// space's, and alice's connection reads dev's upload; her /relink
// of main's link to its missing page lost/quillon points it at dev's
// quillon.
func TestSpacedDoorsAskSomething(t *testing.T) {
	t.Parallel()
	wk, _ := wikitest.DoorsWikis(t)
	side, aims := spacedDoorsSideOf(t, wk), wikitest.DoorsAims()
	for _, c := range []struct{ route, who, at string }{
		{"GET /page/{slug...}", "alice", "main"}, {"GET /page/{slug...}", "alice", "dev"}, {"GET /page/{slug...}", "alice", "home"},
		{"GET /page/{slug...}", "alice", "journal"}, {"GET /private/{space}", "alice", "journal"}, {"GET /page/{slug...}", "bob", "main"},
		{"GET /uploads/{path...}", "conn", "dev"}, {"GET /api/tasks#all", "alice", "dev"}, {"GET /api/tasks#all", "alice", "home"},
		{"GET /api/tasks#all", "alice", "journal"}, {"GET /diff-uncommitted/{slug...}", "alice", "journal"},
		{"GET /api/uncommitted", "alice", "dev"}, {"GET /search", "alice", "home"},
		{"POST /relink#target", "alice", "dev"},
	} {
		w, _ := side.ask(t, c.route, c.who, aims[c.at])
		if c.route == "GET /private/{space}" { // her space's home, made at the first visit
			if w.Code != http.StatusFound || w.Header().Get("Location") != "/page/"+aims[c.at].Folder+"/index" {
				t.Errorf("her private space journal: %d %q", w.Code, w.Header().Get("Location"))
			}
		} else if c.route == "POST /relink#target" {
			if w.Code != http.StatusSeeOther {
				t.Errorf("alice's /relink to dev's page: %d %.300s", w.Code, w.Body.String())
			}
		} else if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), aims[c.at].Word) {
			t.Errorf("%s by %s at %s: %d %.300s", c.route, c.who, c.at, w.Code, w.Body.String())
		}
	}
}

// A commit made by hand in main's store, on a page bob sees, whose message
// names a path in alice's private space (a move out of it, say) tells him
// nothing of it in the history: /changes shows the row with the path as
// "a private page" (hideStoreWords: design-R7 section 5,
// design-4 section 4.3).
func TestSpacedChangesHideAPrivatePathInAMessage(t *testing.T) {
	t.Parallel()
	spacedWk, _ := wikitest.DoorsWikis(t)
	spaced := spacedDoorsSideOf(t, spacedWk)
	journal := wikitest.DoorsAims()["journal"].Rel
	main := filepath.Join(spacedWk.Store.Cfg.Data, place.MainSpaceName)
	if err := os.WriteFile(filepath.Join(main, "by-hand.md"), []byte("# By hand\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"add", "by-hand.md"}, {"commit", "-m", "move " + journal}} {
		if out, err := exec.Command("git", append([]string{"-C", main}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %s: %v: %s", args[0], err, out)
		}
	}
	header := http.Header{"Cookie": {gateSession(t, spacedWk, "bob").String()}}
	body := gatesDo(t, spaced.h, "GET", "localhost", "/changes", header, nil).Body.String()
	if strings.Contains(body, journal) || !strings.Contains(body, "move a private page") {
		t.Errorf("/changes tells bob %s, or shows no row of the commit: %.2000s", journal, body)
	}
}

// spacedDoorsListKey: the address of a's list "general" by the store's
// key of alice's spaces (~alice, ~/alice/journal), as their stores' keys name
// them on disk; bob's ask by it is as of a list that isn't there
// (TestSpacedListKeysTellNoList). Others' as spacedDoorsList.
func spacedDoorsListKey(a spacedDoorsAim) string {
	switch a.Addr {
	case "~alice":
		return "~alice/general"
	case "~alice/journal":
		return "~/alice/journal/general"
	}
	return spacedDoorsList(a)
}

// bob names alice's lists by her spaces' store keys (~alice/general,
// ~/alice/journal/general) and is answered as for a list that doesn't
// exist (no user nobody, no space nope of hers), by GET and POST
// /api/tasks alike, its words but the names the same, none of her tasks'.
func TestSpacedListKeysTellNoList(t *testing.T) {
	t.Parallel()
	spacedWk, _ := wikitest.DoorsWikis(t)
	spaced := spacedDoorsSideOf(t, spacedWk)
	header := http.Header{"Cookie": {gateSession(t, spacedWk, "bob").String()}, "Content-Type": {"application/json"}}
	ask := func(method, list string) *httptest.ResponseRecorder {
		if method == "GET" {
			return gatesDo(t, spaced.h, method, "localhost", "/api/tasks?list="+url.QueryEscape(list), header, nil)
		}
		r := httptest.NewRequest(method, "/api/tasks", strings.NewReader(`{"title":"Sneaked","list":"`+list+`"}`))
		r.Host = "localhost"
		r.Header = header.Clone()
		w := httptest.NewRecorder()
		spaced.h.ServeHTTP(w, r)
		return w
	}
	files := wikitest.DoorsFiles(t, spacedWk)
	aims := wikitest.DoorsAims()
	for _, c := range []struct{ there, gone, word, instead, held string }{
		{"~alice/general", "~nobody/general", "alice", "nobody", aims["home"].Word},
		{"~/alice/journal/general", "~/alice/nope/general", "journal", "nope", aims["journal"].Word},
	} {
		for _, method := range []string{"GET", "POST"} {
			there, gone := ask(method, c.there), ask(method, c.gone)
			if there.Code != gone.Code || strings.Contains(there.Body.String(), c.held) || strings.ReplaceAll(there.Body.String(), c.word, c.instead) != gone.Body.String() {
				t.Errorf("bob's %s of %s: %d %.200q; of %s: %d %.200q", method, c.there, there.Code, there.Body.String(), c.gone, gone.Code, gone.Body.String())
			}
		}
	}
	if now := wikitest.DoorsFiles(t, spacedWk); !maps.Equal(files, now) {
		t.Errorf("bob's asks changed the files")
	}
}

// spacedDoorsExportHead: what of an export says when it was made, not what
// was asked nor what it holds.
var spacedDoorsExportHead = regexp.MustCompile(`"exported_at":"[^"]*",`)

// The web's reads of one list tell its tasks, open and closed, to alice,
// who may see it, and nothing to bob: he is answered as for a list of a
// space that isn't there. So the table's rows of these doors (a word of
// the place in bob's answer fails there) have something to tell. A list
// named by its store's key (#key) alice reads at dev alone: her own
// spaces' keys name no list to her either.
func TestSpacedListReadsTellTheirReaderAlone(t *testing.T) {
	t.Parallel()
	wk, _ := wikitest.DoorsWikis(t)
	side, aims := spacedDoorsSideOf(t, wk), wikitest.DoorsAims()
	gone := wikitest.DoorsAim{Rel: "main/nosuch", Folder: "nosuch", Addr: "nosuch", Word: "nosuchword"}
	for key, tells := range map[string]string{
		"GET /api/tasks": "", "GET /api/tasks#key": "", "GET /api/tasks/closed": "", "GET /api/tasks/export": "", // "": the place's word
		"GET /api/tasks/closed-years": wikitest.DoorsClosedYear, "GET /api/tasks/closed-count": `"count":1`,
	} {
		said := func(who string, a wikitest.DoorsAim) (int, string) {
			w, _ := side.ask(t, key, who, a)
			body := spacedDoorsExportHead.ReplaceAllString(w.Body.String(), "")
			// The list as asked, and nothing beside its name, is the asker's own word.
			return w.Code, strings.Replace(body, `"list":"`+spacedDoorsList(spacedDoorsAim{DoorsAim: a})+`"`, `"list":"(asked)"`, 1)
		}
		noCode, none := said("bob", gone)
		for _, at := range []string{"dev", "home", "journal"} {
			want := cmp.Or(tells, aims[at].Word)
			code, body := said("alice", aims[at])
			if (at == "dev" || key != "GET /api/tasks#key") && (code != http.StatusOK || !strings.Contains(body, want)) {
				t.Errorf("%s by alice at %s: %d %.300s, want %q in it", key, at, code, body, want)
			}
			if code, body = said("bob", aims[at]); code != noCode || body != none {
				t.Errorf("%s by bob at %s: %d %.300s, of no list: %d %.300s", key, at, code, body, noCode, none)
			}
		}
	}
}

// spacedDoorsList: the address of a's list "general" as alice names it
// (her own spaces' as private/...); bob's private/... is his own list, so
// his asks of her lists are asks of his.
func spacedDoorsList(a spacedDoorsAim) string {
	switch a.Addr {
	case "main":
		return "general"
	case "~alice":
		return "private/general"
	case "~alice/journal":
		return "private/journal/general"
	}
	return a.Addr + "/general"
}
