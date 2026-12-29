package web

import (
	"encoding/json"
	"errors"
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/said"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskfiles"

	"zonewiki/internal/people"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// What a write says that the store holds back: in a space being deleted
// for good, and anywhere while a record of an unfinished change can't be
// read.
const (
	heldBackErasing = "A space this change writes in is being deleted for good: nothing was written."
	heldBackUnread  = "Nothing was written: the record of an unfinished change can't be read, so Zonewiki can't tell what it holds back. An admin must look at it (the Admin page and the log say more); trying again won't help until then."
)

// heldBackIntents: an intent.json by the code its refusal has in a
// dialog's address: dev's deletion for good open, and an older version's
// move of a space, which this one can't read.
var heldBackIntents = map[string][2]string{
	"erasing": {`{"format": 2, "id": "00000000000000aa", "kind": "space", "user": "alice", "at": "", "key": "dev", "direction": "erase", "erase": {}, "stage": ""}`, heldBackErasing},
	"unread":  {`{"format": 1, "id": "00000000000000aa", "kind": "space", "user": "alice", "at": "", "rename": ["~/alice/garden", "garden"], "direction": "share", "file": {}, "stage": "files"}`, heldBackUnread},
}

// heldBackWiki: a wiki of the space dev, alice its member and an admin,
// with a list, some pages and an edit of dev/p as the newest change.
type heldBackWiki struct {
	t      *testing.T
	wk     *wiki.Wiki
	h      http.Handler
	cookie string
	list   string // the list's ref
	task   string // a task of it, tagged paint
}

func newHeldBackWiki(t *testing.T) *heldBackWiki {
	t.Helper()
	wk := wikitest.New(t, map[string]string{"main/index": "# M\n"})
	wikitest.WithGroups(t, wk, nil, "alice:dev")
	wk.Store.Settings().Users["alice"].Role = people.RoleAdmin
	wk.Store.Settings().Users["alice"].MCPToken = people.HashToken("hers")
	if !suiteOnSQLite {
		storetest.GitOn(t, wk.Store, "dev")
	}
	d := &heldBackWiki{t: t, wk: wk, cookie: gateSession(t, wk, "alice").String()}
	d.h = web(wk).NewHandler()
	made := func(target, body string) (got struct{ Ref, ID string }) {
		w := d.json(target, body)
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code >= 300 {
			t.Fatalf("%s: %d %s", target, w.Code, w.Body)
		}
		return got
	}
	d.list = made("/api/tasks/lists", `{"name": "shop", "for": "group:dev"}`).Ref
	d.task = made("/api/tasks", `{"title": "a wall", "tags": ["paint"], "list": "`+d.list+`"}`).ID
	one, two := "# P\n\none\n", "# P\n\ntwo\n"
	wikitest.LandTexts(t, wk, "alice", "Create", map[string]*string{"dev/p.md": &one, "dev/f/x.md": &one})
	wikitest.LandTexts(t, wk, "alice", "Edit", map[string]*string{"dev/p.md": &two})
	return d
}

// heldBack: the intent text put in .zone/sequences, as just written: no
// look at the settings comes between, which would take dev for closed.
func (d *heldBackWiki) heldBack(text string) {
	d.t.Helper()
	d.wk.Store.LastLook = time.Now().Add(time.Hour)
	dir := d.wk.Store.StatePath("sequences", "00000000000000aa")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		d.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "intent.json"), []byte(text), 0o600); err != nil {
		d.t.Fatal(err)
	}
}

// form: a browser's request of alice's, a form posted or a page asked for
// (nil).
func (d *heldBackWiki) form(target string, form url.Values) *httptest.ResponseRecorder {
	d.t.Helper()
	method := "POST"
	if form == nil {
		method = "GET"
	}
	return gatesDo(d.t, d.h, method, "localhost:5000", target, http.Header{"Cookie": {d.cookie}}, form)
}

// json: a call of alice's with a JSON body, to /mcp with her token.
func (d *heldBackWiki) json(target, body string) *httptest.ResponseRecorder {
	d.t.Helper()
	r := httptest.NewRequest("POST", target, strings.NewReader(body))
	r.Host = "localhost:5000"
	r.Header.Set("Content-Type", "application/json")
	if target == "/mcp" {
		r.Header.Set("Authorization", "Bearer hers")
	} else {
		r.Header.Set("Cookie", d.cookie)
	}
	w := httptest.NewRecorder()
	d.h.ServeHTTP(w, r)
	return w
}

// dialog: the page target sends a browser back to, which says want.
func (d *heldBackWiki) dialog(door, target string, form url.Values, code, want string) {
	d.t.Helper()
	w := d.form(target, form)
	back := w.Header().Get("Location")
	if (w.Code != http.StatusFound && w.Code != http.StatusSeeOther) || !strings.Contains(back, "refused="+code) {
		d.t.Errorf("%s: %d to %q, want back with the code %s: %.200s", door, w.Code, back, code, w.Body)
		return
	}
	if body := html.UnescapeString(d.form(back, nil).Body.String()); !strings.Contains(body, want) {
		d.t.Errorf("%s: %s doesn't say %q", door, back, want)
	}
}

// Each dialog that sends its refusal back in its address says why the
// store held the write back: a space being deleted for good, or a record
// that can't be read.
func TestDialogsSayAWriteHeldBack(t *testing.T) {
	t.Parallel()
	for code, c := range heldBackIntents {
		t.Run(code, func(t *testing.T) {
			d := newHeldBackWiki(t)
			sha := regexp.MustCompile(`name="sha" value="([^"]+)"`).FindStringSubmatch(d.form("/changes", nil).Body.String())
			if sha == nil {
				t.Fatal("Changes offers no undo")
			}
			d.heldBack(c[0])
			d.dialog("rename page", "/rename/dev/p", url.Values{"new_name": {"dev/q"}}, code, c[1])
			d.dialog("rename in the editor", "/rename/dev/p", url.Values{"new_name": {"dev/q"}, "from": {"edit"}}, code, c[1])
			d.dialog("move folder", "/move-folder/dev/f", url.Values{"space": {"dev"}, "path": {"g"}}, code, c[1])
			d.dialog("rename list", "/tasks/rename-list", url.Values{"list": {d.list}, "new_name": {"store"}}, code, c[1])
			d.dialog("delete list", "/tasks/delete-list", url.Values{"list": {d.list}, "to": {""}, "close": {"1"}}, code, c[1])
			d.dialog("rename tag", "/tasks/rename", url.Values{"tag": {"paint"}, "new_name": {"colour"}}, code, c[1])
			d.dialog("undo", "/changes/undo", url.Values{"sha": {html.UnescapeString(sha[1])}}, code, "Not undone. "+c[1])
		})
	}
}

// Every other write held back is a conflict in the same words, never a
// 500; an assistant's is its tool's answer, not a failed request.
func TestDoorsSayAWriteHeldBack(t *testing.T) {
	t.Parallel()
	for code, c := range heldBackIntents {
		t.Run(code, func(t *testing.T) {
			d := newHeldBackWiki(t)
			d.heldBack(c[0])
			d.doorsSay(c[1])
			for door, call := range map[string]string{
				"write_page":     `"write_page", "arguments": {"slug": "dev/new", "content": "# N\n", "summary": "s"}`,
				"append_to_page": `"append_to_page", "arguments": {"slug": "dev/p", "content": "more", "summary": "s"}`,
				"rename_page":    `"rename_page", "arguments": {"slug": "dev/p", "new_slug": "dev/q", "summary": "s"}`,
			} {
				w := d.json("/mcp", `{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": {"name": `+call+`}}`)
				var got struct {
					Result struct {
						IsError bool `json:"isError"`
						Content []struct{ Text string }
					}
				}
				if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != http.StatusOK || !got.Result.IsError ||
					len(got.Result.Content) != 1 || !strings.Contains(got.Result.Content[0].Text, c[1]) {
					t.Errorf("%s: %d %s, want a tool error that says %q", door, w.Code, w.Body, c[1])
				}
			}
		})
	}
}

// doorsSay: a page's save, delete and new page, a new list and a task's
// change answer a conflict that says want.
func (d *heldBackWiki) doorsSay(want string) {
	d.t.Helper()
	for door, w := range map[string]*httptest.ResponseRecorder{
		"Done":     d.form("/edit/dev/p", url.Values{"content": {"# P\n\nedited\n"}, "overwrite": {"1"}}),
		"new page": d.form("/new", url.Values{"slug": {"fresh"}, "in": {"dev"}}),
		"delete":   d.form("/delete/dev/f/x", url.Values{}),
		"New list": d.form("/tasks/new-list", url.Values{"name": {"bath"}, "for": {"group:dev"}}),
		"a list":   d.json("/api/tasks/lists", `{"name": "attic", "for": "group:dev"}`),
		"a task":   d.json("/api/tasks", `{"title": "a floor", "list": "`+d.list+`"}`),
	} {
		body := w.Body.String()
		var said struct{ Error string }
		if json.Unmarshal(w.Body.Bytes(), &said) == nil {
			body = said.Error
		}
		if w.Code != http.StatusConflict || !strings.Contains(html.UnescapeString(body), want) {
			d.t.Errorf("%s: %d %.300s, want a conflict that says %q", door, w.Code, body, want)
		}
	}
}

// Where the records of unfinished changes can't even be listed, each door
// says the same, a task's too, never to try again.
func TestDoorsSayRecordsThatCantBeListed(t *testing.T) {
	t.Parallel()
	d := newHeldBackWiki(t)
	top := d.wk.Store.StatePath("sequences")
	if err := os.RemoveAll(top); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(top, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	d.doorsSay(heldBackUnread)
}

// A list renamed whose old name stays in another space, held back there, is
// said to be saved in part, never sent back to a dialog of a list that is
// no more; so is any list operation made and refused elsewhere, or made
// and not committed.
func TestAListOpMadeInPartIsNotSentBackToItsDialog(t *testing.T) {
	t.Parallel()
	d := newHeldBackWiki(t)
	if w := d.json("/api/tasks/lists", `{"name": "porch"}`); w.Code != http.StatusCreated {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
	text := "# Q\n\n[[tasks: list=main/porch]]\n"
	wikitest.LandTexts(t, d.wk, "alice", "Embed", map[string]*string{"dev/q.md": &text})
	d.heldBack(heldBackIntents["erasing"][0])
	w := d.form("/tasks/rename-list", url.Values{"list": {"porch"}, "new_name": {"shed"}})
	if _, made := d.wk.Tasks.TaskLists(access.AsUser("alice"))["shed"]; !made {
		t.Fatalf("not renamed: %d %s %s", w.Code, w.Header().Get("Location"), w.Body)
	}
	if w.Code != http.StatusInternalServerError || strings.TrimSpace(w.Body.String()) != savedInPart {
		t.Errorf("rename: %d to %q: %s", w.Code, w.Header().Get("Location"), w.Body)
	}
	refused := pagefiles.SpaceErasing(storage.ErrSpaceErasing)
	for err, want := range map[error]string{
		pagefiles.MadeInPart("made", pagefiles.WriteFailed("not saved", refused)): savedInPart,
		pagefiles.NotCommitted(errors.Join(storage.ErrNotCommitted, refused)):     savedNotCommitted,
	} {
		w := httptest.NewRecorder()
		listRefused(w, httptest.NewRequest("POST", "/tasks/delete-list", nil), err, "porch", "delete_to", "")
		if w.Code != http.StatusInternalServerError || strings.TrimSpace(w.Body.String()) != want {
			t.Errorf("%v: %d to %q: %s", err, w.Code, w.Header().Get("Location"), w.Body)
		}
	}
}

// What a list's door answers where the change stopped with the list or its
// tasks in both places: itself, in its own words, never by an address, which
// would say it to whoever opens it.
func TestAListLeftInBothPlacesIsAnsweredItself(t *testing.T) {
	t.Parallel()
	d := newHeldBackWiki(t)
	for _, kind := range []error{taskfiles.ErrInBoth, taskfiles.ErrListPartly, taskfiles.ErrListGone} {
		err := taskfiles.InBothAs(kind, said.Message("The list").With(), taskfiles.TasksInBoth(storage.LeftUncommitted))
		w := httptest.NewRecorder()
		listRefused(w, httptest.NewRequest("POST", "/tasks/delete-list", nil), err, "porch", "delete_to", "")
		if got := strings.TrimSpace(w.Body.String()); w.Code != http.StatusConflict || w.Header().Get("Location") != "" || got != err.Error() {
			t.Errorf("%v: %d to %q: %s", kind, w.Code, w.Header().Get("Location"), got)
		}
	}
	for _, code := range []string{"listgone", "listpartly", "listmoveinpart"} {
		for _, list := range []string{"porch", d.list} {
			body := d.form("/tasks?list="+url.QueryEscape(list)+"&delete_to=&refused="+code, nil).Body.String()
			if strings.Contains(body, "The list is gone") || strings.Contains(body, "isn't deleted") || strings.Contains(body, "in part") {
				t.Errorf("refused=%s says it of %s with nothing stopped", code, list)
			}
		}
	}
}
