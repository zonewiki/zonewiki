package web

import (
	"encoding/json"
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

// notesFrom6b2c: texts as renderNotes takes them, all from f.
func notesFrom6b2c(f place.From, texts ...string) []noteText {
	out := make([]noteText, len(texts))
	for i, text := range texts {
		out[i] = noteText{text, f}
	}
	return out
}

// rawJSON6b2c: v as JSON.
func rawJSON6b2c(t *testing.T, v any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// A note's links resolve from its From, as a page's from its own: under
// SpaceStores a bare wikilink is in the task's space, a "/"-led one in
// the space it names, and a markdown link or a raw HTML href that climbs
// out of the space has no target; from no space a bare link resolves to
// nothing; under OneStore every href goes where it always went.
func TestNotes6b2cResolveFromTheirFrom(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	wikitest.WithGroups(t, wk, nil, "alice:dev") // dev a space alice sees
	sv, rq := web(wk), &shared.Req{User: access.AsUser("alice")}
	dev := place.FromOwner(place.SpaceStores, taskmodel.SpaceOwner("dev"))
	got := sv.renderNotes(rq, []noteText{
		{"[[x]] [[/main/w]] [up](../main/y) [in](z) <a href=\"../main/v\">v</a>", dev},
		{"[[x]] [l](y)", place.FromNowhere(place.SpaceStores)},
		{"[up](../main/y) <a href=\"../main/v\">v</a>", place.FromNowhere(place.OneStore)},
	}, true)
	for _, want := range []string{`href="/page/dev/x`, `href="/page/main/w`, `href="z"`, " up ", ">v</a>"} {
		if !strings.Contains(got[0], want) {
			t.Errorf("from dev, %s missing:\n%s", want, got[0])
		}
	}
	for _, gone := range []string{"main/y", "main/v"} {
		if strings.Contains(got[0], gone) {
			t.Errorf("a link climbing out of dev rendered (%s):\n%s", gone, got[0])
		}
	}
	if !strings.Contains(got[1], "wikilink-refused") || strings.Contains(got[1], "href") {
		t.Errorf("from no space, a bare link resolved:\n%s", got[1])
	}
	for _, want := range []string{`href="../main/y"`, `href="../main/v"`} {
		if !strings.Contains(got[2], want) {
			t.Errorf("under OneStore, %s missing:\n%s", want, got[2])
		}
	}
}

// A note or comment is from its task's owner's space, in the tasks'
// order (taskTexts), and one of an API text's task where there is one,
// else from no space (notesOf).
func TestNotes6b2cFromTheirTask(t *testing.T) {
	t.Parallel()
	l := place.SpaceStores
	dev, mine := &access.Task{Owner: taskmodel.SpaceOwner("dev"), Description: "d", Comments: []taskmodel.Comment{{Text: "c1"}, {Text: "c2"}}},
		&access.Task{Owner: taskmodel.UserOwner("alice"), Comments: []taskmodel.Comment{{Text: "c3"}}}
	devFrom, mineFrom := place.FromOwner(l, dev.Owner), place.FromOwner(l, mine.Owner)
	tasks := []*access.Task{dev, mine}
	if got, want := taskTexts(l, tasks, false), []noteText{{"d", devFrom}}; !slices.Equal(got, want) {
		t.Errorf("notes: %v; want %v", got, want)
	}
	if got, want := taskTexts(l, tasks, true), []noteText{{"c1", devFrom}, {"c2", devFrom}, {"c3", mineFrom}}; !slices.Equal(got, want) {
		t.Errorf("comments: %v; want %v", got, want)
	}
	if got, want := notesOf(l, []string{"a", "b"}, []*access.Task{nil, dev}, nil), []noteText{{"a", place.FromNowhere(l)}, {"b", devFrom}}; !slices.Equal(got, want) {
		t.Errorf("notesOf: %v; want %v", got, want)
	}
}

// The API's ids name the tasks the user sees by their whole id, never
// another's private one, an id of none, an id's start or ""; a list of ids not one per text is refused.
func TestNotes6b2cNoteTasks(t *testing.T) {
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice", "bob")
	var shared1, private *access.Task
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		shared1 = wikitest.NewTask(ph, t, wk, "alice", "Sweep", false)
		private = wikitest.NewTask(ph, t, wk, "alice", "Mine", true)
	})
	sv := web(wk)
	bob := &shared.Req{User: asker.User("bob")}
	ids := []string{shared1.ID, "", "ffffffff", strings.ToUpper(shared1.ID), private.ID, shared1.ID[:4]}
	got, ok := sv.noteTasks(bob, len(ids), rawJSON6b2c(t, ids))
	if !ok || len(got) != 6 || got[0] == nil || got[0].ID != shared1.ID || got[0].Owner != shared1.Owner || got[3] == nil || got[3].ID != shared1.ID || got[1] != nil || got[2] != nil || got[4] != nil || got[5] != nil {
		t.Errorf("noteTasks: %v, %v", got, ok)
	}
	if got, ok := sv.noteTasks(bob, 2, nil); !ok || !slices.Equal(got, []*access.Task{nil, nil}) {
		t.Errorf("no ids: %v, %v", got, ok)
	}
	if got, ok := sv.noteTasks(bob, 1, rawJSON6b2c(t, []string{"", ""})); ok {
		t.Errorf("two ids for one text: %v, ok", got)
	}
	if got, ok := sv.noteTasks(bob, 1, rawJSON6b2c(t, "x")); ok {
		t.Errorf("no list: %v, ok", got)
	}
	for body, code := range map[string]int{
		`{"notes": ["[[x]]"], "note_tasks": ["` + shared1.ID + `"], "comments": ["c"], "comment_tasks": [""]}`: 200,
		`{"notes": ["a"], "note_tasks": ["x", "y"]}`:                                                           400,
		`{"comments": ["a"], "comment_tasks": "x"}`:                                                            400,
	} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("POST", "/api/render-notes", strings.NewReader(body))
		r.Host = "localhost"
		sv.apiRenderNotes(w, r)
		if w.Code != code || code == 200 && !strings.Contains(w.Body.String(), `/page/main/x`) {
			t.Errorf("%s: %d %s; want %d", body, w.Code, w.Body.String(), code)
		}
	}
}
