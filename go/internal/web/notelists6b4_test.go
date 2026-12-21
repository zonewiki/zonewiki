package web

import (
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"zonewiki/internal/access"
	"zonewiki/internal/asker"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/wiki/wikitest"
)

// The notes' preview of a new task, or of one whose list the dialog
// changed, resolves from the space of the list it is going to
// ("note_lists"): a list's owner's, the Inbox the user's own; a list the
// user doesn't see, or none, from no space, never the task's; null leaves
// the task's. A note_lists not one per note is refused.
func TestNoteLists6b4(t *testing.T) {
	wk := wikitest.New(t, nil)
	wikitest.WithGroups(t, wk, nil, "alice:dev", "bob")
	var board, secret string
	var task *access.Task
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		board = wikitest.MustList(ph, t, wk, "alice", "board", false)
		secret = wikitest.MustList(ph, t, wk, "bob", "secret", true)
		task = wikitest.NewTask(ph, t, wk, "alice", "Mine", true)
	})
	sv, alice := web(wk), &shared.Req{User: asker.User("alice")}
	// Under each layout: under OneStore every From is the top, under
	// SpaceStores a shared list's (main), the Inbox's (alice's home) and no
	// list's (no space) differ, so a wrong owner fails there.
	if s, h, n := place.FromOwner(place.SpaceStores, taskmodel.SharedOwner()), place.FromOwner(place.SpaceStores, taskmodel.UserOwner("alice")), place.FromNowhere(place.SpaceStores); s == h || s == n || h == n {
		t.Fatalf("SpaceStores Froms not told apart: %v %v %v", s, h, n)
	}
	for _, l := range []place.StoreLayout{place.OneStore, place.SpaceStores} {
		got, ok := sv.noteLists(alice, l, make([]*access.Task, 5), rawJSON6b2c(t, []any{board, "", secret, "nolist", nil}))
		if !ok || len(got) != 5 || got[4] != nil {
			t.Fatalf("%v, noteLists: %v, %v", l, got, ok)
		}
		for i, want := range []place.From{place.FromOwner(l, taskmodel.SharedOwner()), place.FromOwner(l, taskmodel.UserOwner("alice")), place.FromNowhere(l), place.FromNowhere(l)} {
			if got[i] == nil || *got[i] != want {
				t.Errorf("%v, noteLists[%d] = %v; want %v", l, i, got[i], want)
			}
		}
	}
	// A space's general not made yet is where a new task goes (no task
	// given), never an existing one, as Save reads it.
	l := place.SpaceStores
	if got, ok := sv.noteLists(alice, l, []*access.Task{nil, task}, rawJSON6b2c(t, []any{"dev/general", "dev/general"})); !ok || len(got) != 2 ||
		got[0] == nil || *got[0] != place.FromOwner(l, taskmodel.SpaceOwner("dev")) || got[1] == nil || *got[1] != place.FromNowhere(l) {
		t.Errorf("general not made, new and existing: %v, %v", got, ok)
	}
	l = wk.Store.Layout()
	if got, ok := sv.noteLists(alice, l, make([]*access.Task, 2), nil); !ok || !slices.Equal(got, []*place.From{nil, nil}) {
		t.Errorf("no lists: %v, %v", got, ok)
	}
	for _, bad := range []any{[]string{""}, "x", []int{1, 2}} {
		if got, ok := sv.noteLists(alice, l, make([]*access.Task, 2), rawJSON6b2c(t, bad)); ok {
			t.Errorf("noteLists(%v): %v, ok", bad, got)
		}
	}
	// A list given wins over the task's space; null keeps it.
	dev := place.FromOwner(place.SpaceStores, taskmodel.SpaceOwner("dev"))
	none := place.FromNowhere(place.SpaceStores)
	tasks := []*access.Task{task, task, nil}
	if got, want := notesOf(place.SpaceStores, []string{"a", "b", "c"}, tasks, []*place.From{&dev, nil, &none}),
		[]noteText{{"a", dev}, {"b", place.FromOwner(place.SpaceStores, task.Owner)}, {"c", none}}; !slices.Equal(got, want) {
		t.Errorf("notesOf: %v; want %v", got, want)
	}
	// A note of no task and no list resolves from no space: its bare
	// wikilink refused; one of the board resolves from main.
	for body, c := range map[string]struct {
		code int
		want string
	}{
		`{"notes": ["[[x]]"], "note_tasks": [""], "note_lists": ["` + board + `"]}`: {200, `/page/main/x`},
		`{"notes": ["[[x]]"], "note_tasks": [""], "note_lists": [null]}`:            {200, `wikilink-refused\"\u003ex\u003c`},
		`{"notes": ["a"], "note_lists": ["x", "y"]}`:                                {400, ""},
		`{"notes": ["a"], "note_lists": "x"}`:                                       {400, ""},
	} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/api/render-notes", strings.NewReader(body))
		r.Host = "localhost"
		sv.apiRenderNotes(w, r)
		if w.Code != c.code || !strings.Contains(w.Body.String(), c.want) {
			t.Errorf("%s: %d %s; want %d %s", body, w.Code, w.Body.String(), c.code, c.want)
		}
	}
}

// A preview names the page it renders for (?page=); a bare one, under a
// store per space, resolves from no space: every bare wikilink and
// relative link refused (fail closed; whether a link naming its space is
// shown is an access answer, 6b5's).
func TestABarePreviewResolvesFromNoSpace6b4(t *testing.T) {
	wk := wikitest.New(t, nil)
	sv := web(wk)
	preview := func() string {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/api/preview", strings.NewReader("[[x]] [[/dev/y]] [z](z)"))
		r.Host = "localhost"
		sv.apiPreview(w, r)
		return w.Body.String()
	}
	if got := preview(); !strings.Contains(got, `wikilink-refused">x<`) || strings.Contains(got, `href="z"`) || strings.Contains(got, `/page/x`) {
		t.Errorf("a bare preview:\n%s", got)
	}
	// What apiPreview renders from with no ?page=, under SpaceStores.
	f := renderFrom(place.SpaceStores, RenderOpts{})
	if f != place.FromNowhere(place.SpaceStores) {
		t.Errorf("renderFrom(SpaceStores, no page) = %+v", f)
	}
	got := sv.renderMdFrom(&shared.Req{User: asker.User("alice")}, "[[x]] [z](z)", RenderOpts{}, f)
	if !strings.Contains(got, `wikilink-refused">x<`) || strings.Contains(got, `href="z"`) || strings.Contains(got, `/page/x`) {
		t.Errorf("SpaceStores, a bare preview:\n%s", got)
	}
}
