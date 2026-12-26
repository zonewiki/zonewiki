package web

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path"
	"strings"
	"testing"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/probetest"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/wiki/wikitest"
)

// storeAwaySaid: what a write in a space whose store isn't made yet says.
const storeAwaySaid = "Nothing was written: a space this change writes in can't be written to right now. Ask whoever runs this wiki to look at Zonewiki's log, which says why."

// storeAwayUpload: who's upload of a.txt for a page of folder.
func storeAwayUpload(h http.HandlerFunc, who, folder string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h(w, uploadHrefsRequest(who, "a.txt", "page", folder+"/x", "named", "1"))
	return w
}

// Where a space's or a home's store isn't made yet, who may write there is
// told in plain words that nothing was written and whom to ask, a conflict,
// by each door that comes as far as the landing; an assistant by its tool.
// A page's own doors refuse before (TestUnmadeDoorsEditorIsRefused).
func TestDoorsSayAStoreNotMade(t *testing.T) {
	t.Parallel()
	wikitest.OnDiskOnly(t, "a store's folder")
	d := newHeldBackWiki(t)
	closedSpace(t, d.wk, func(string) error { return nil }) // dev's folder and line gone
	for door, w := range map[string]*httptest.ResponseRecorder{
		"upload":      storeAwayUpload(web(d.wk).apiUpload, "alice", "dev"),
		"task":        d.json("/api/tasks", `{"title": "a floor", "list": "dev/general"}`),
		"list":        d.json("/api/tasks/lists", `{"name": "attic", "for": "group:dev"}`),
		"New list":    d.form("/tasks/new-list", url.Values{"name": {"bath"}, "for": {"group:dev"}}),
		"create_task": d.json("/mcp", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"create_task","arguments":{"title":"x","list":"dev/general"}}}`),
		"upload_file": d.json("/mcp", `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"upload_file","arguments":{"page":"dev/p","filename":"a.txt","text":"x"}}}`),
	} {
		want := http.StatusConflict
		if strings.Contains(door, "_") {
			want = http.StatusOK
		}
		if body := w.Body.String(); w.Code != want || !strings.Contains(body, storeAwaySaid) {
			t.Errorf("%s: %d %.300s, want %d and %q", door, w.Code, body, want, storeAwaySaid)
		}
	}
}

// So is a user whose own home isn't made yet, of a note and of a task and a
// list of theirs.
func TestDoorsSayAHomeNotMade(t *testing.T) {
	t.Parallel()
	wk, _ := wikitest.ProbeWiki(t)
	d := &heldBackWiki{t: t, wk: wk, h: web(wk).NewHandler(), cookie: gateSession(t, wk, "carol").String()}
	for door, w := range map[string]*httptest.ResponseRecorder{
		"task": d.json("/api/tasks", `{"title": "a floor"}`),
		"list": d.json("/api/tasks/lists", `{"name": "attic", "for": "private"}`),
	} {
		if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), storeAwaySaid) {
			t.Errorf("%s: %d %.300s", door, w.Code, w.Body)
		}
	}
	if w := d.form("/api/notes", url.Values{"title": {"Milk"}}); w.Code < 400 || strings.Contains(w.Body.String(), "Internal Server Error") {
		t.Errorf("a note: %d %.300s, want a plain sentence", w.Code, w.Body)
	}
}

// An upload into a closed space is refused as into one not made yet; New
// list… there, whose lists can't be read, as the task API refuses a task.
func TestDoorsSayAClosedStore(t *testing.T) {
	t.Parallel()
	wikitest.OnDiskOnly(t, "a store's folder")
	d := newHeldBackWiki(t)
	closedSpace(t, d.wk, nil)
	if w := storeAwayUpload(web(d.wk).apiUpload, "alice", "dev"); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), storeAwaySaid) {
		t.Errorf("%d %.300s", w.Code, w.Body)
	}
	if w := d.form("/tasks/new-list", url.Values{"name": {"bath"}, "for": {"group:dev"}}); w.Code != http.StatusServiceUnavailable || !strings.Contains(w.Body.String(), taskfiles.ErrCorrupt.Error()) {
		t.Errorf("New list: %d %.300s", w.Code, w.Body)
	}
}

// Who isn't in a space reads the same of an upload and a new task there
// whether its store isn't made yet or there is no such space: never that it
// can't be written to now, which its member reads.
func TestAnOutsiderReadsNothingOfAStoreNotMade(t *testing.T) {
	t.Parallel()
	wk, _ := wikitest.ProbeWiki(t)
	sv := web(wk)
	h := sv.NewHandler()
	task := func(who, folder string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", "/api/tasks", strings.NewReader(`{"title":"T","list":"`+strings.TrimPrefix(folder, "~/alice/")+`/general"}`))
		r.Host = "localhost"
		r.Header.Set("Content-Type", "application/json")
		if who != "" {
			r.Header.Set("Cookie", gateSession(t, wk, who).String())
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	for door, ask := range map[string]func(who, folder string) *httptest.ResponseRecorder{
		"upload": func(who, folder string) *httptest.ResponseRecorder { return storeAwayUpload(sv.apiUpload, who, folder) },
		"task":   task,
	} {
		if w := ask("alice", probetest.Spaces.Unmade); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), storeAwaySaid) {
			t.Errorf("%s, alice, a member: %d %.300s", door, w.Code, w.Body)
		}
		for _, tr := range []probetest.Triple{probetest.Spaces, probetest.Private} {
			for _, who := range []string{"bob", ""} {
				said := func(folder string) string {
					w := ask(who, folder)
					return http.StatusText(w.Code) + " " + strings.ReplaceAll(w.Header().Get("Location")+" "+w.Body.String(), path.Base(folder), "PLACE")
				}
				if got, want := said(tr.Unmade), said(tr.Absent); got != want || strings.Contains(got, "right now") {
					t.Errorf("%s, %q at %s: %q, want as of a space that isn't there: %q", door, who, tr.Unmade, got, want)
				}
			}
		}
	}
}

// A dialog that goes back with the refusal carries its code, said in the
// store's words.
func TestADialogSaysAStoreAway(t *testing.T) {
	t.Parallel()
	err := pagefiles.StoreAway(errors.Join(errors.New("dev"), storage.ErrStoreAway))
	if arg := landingRefusedArg(err); arg != "&refused=away" || landingRefusedSaid("away") != storeAwaySaid {
		t.Errorf("the argument %q says %q", arg, landingRefusedSaid("away"))
	}
}
