package web

import (
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/people"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// adminSequencesBody: the admin dana's tab at path, as sv shows it.
func adminSequencesBody(t *testing.T, sv *Server, path string, cookies ...string) string {
	t.Helper()
	w := httptest.NewRecorder()
	r := withUser(httptest.NewRequest("GET", path, nil), "dana")
	r.Header["Cookie"] = cookies
	if path == "/admin/users" {
		sv.usersPage(w, r)
	} else {
		sv.adminWikiPage(w, r)
	}
	if w.Code != 200 {
		t.Fatalf("%s: %d", path, w.Code)
	}
	return w.Body.String()
}

// A record that can't be read shows on both admin tabs by its id alone, here a
// move Zonewiki 0.10 left that no start set aside: no file of it is named. None
// open: no notice. .zone/sequences unlistable: a notice that it can't be read,
// never none.
func TestAdminNoticeOfARecordThatCantBeRead(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, map[string]string{"main/index": "# Home\n", "~/bob/journal/secretplan": "# Plan\n"})
	wikitest.OnStores(t, wk, "main", "~/bob/journal")
	wikitest.WithUsers(t, wk, "bob", "dana")
	wk.Store.Settings().Users["dana"].Role = people.RoleAdmin
	sv := web(wk)
	if body := adminSequencesBody(t, sv, "/admin/users"); strings.Contains(body, "admin-sequences") {
		t.Error("a notice with no record open")
	}
	top := wk.Store.StatePath("sequences")
	for id, text := range map[string]string{
		"0123456789abcdef": `{"format": 1, "id": "0123456789abcdef", "kind": "move", "user": "bob", "at": "2026-12-20T10:00:00Z", "pairs": [["~/bob/journal/secretplan.md", "main/plan.md"]],
			"parts": [{"store": "main", "before": "", "state": "landed", "version": ""}, {"store": "~/bob/journal", "before": "", "state": "left", "version": ""}]}`,
		"ffffffffffffffff": "{",
	} {
		dir := filepath.Join(top, id)
		if err := errors.Join(os.MkdirAll(dir, 0o700), os.WriteFile(filepath.Join(dir, "intent.json"), []byte(text), 0o600)); err != nil {
			t.Fatal(err)
		}
	}
	for _, path := range []string{"/admin/users", "/admin/wiki"} {
		body := adminSequencesBody(t, sv, path)
		const unread = "</code>: its record can't be read, as it is damaged or an older version of Zonewiki began it. No start finishes it: an admin must look at it (the server log says why)"
		for _, want := range []string{"2 records of spaces being deleted for good are open.", "<code>0123456789abcdef" + unread, "<code>ffffffffffffffff" + unread} {
			if !strings.Contains(body, want) {
				t.Errorf("%s lacks %q", path, want)
			}
		}
		if strings.Contains(body, "secretplan") || strings.Contains(body, "tries again at the next start") {
			t.Errorf("%s names bob's private page, or promises a retry", path)
		}
	}
	if err := os.Rename(top, top+".aside"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(top, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/admin/users", "/admin/wiki"} {
		if body := adminSequencesBody(t, sv, path); !strings.Contains(body, "can't read its records of spaces being deleted for good") {
			t.Errorf("%s: no notice that the records can't be read", path)
		}
	}
}

// A space being deleted for good shows by its key and time alone, no
// list's or archive's name; one held up by a folder at its place again
// says what to do.
func TestAdminNoticeOfASpaceDeletedForGood(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, map[string]string{"main/index": "# Home\n", "dev/p": "# P\n"})
	wikitest.OnStores(t, wk, "main", "dev")
	wikitest.WithUsers(t, wk, "dana")
	wk.Store.Settings().Users["dana"].Role = people.RoleAdmin
	const id = "0123456789abcdef"
	dir := wk.Store.StatePath("sequences", id)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for stage, held := range map[string]bool{"": false, "gone": true} {
		if err := os.WriteFile(filepath.Join(dir, "intent.json"), []byte(`{"format": 2, "id": "`+id+`", "kind": "space", "user": "dana", "at": "2026-12-20T10:00:00Z",
			"key": "dev", "direction": "erase", "erase": {"owner": "", "lists": ["hushlist"]}, "stage": "`+stage+`"}`), 0o600); err != nil {
			t.Fatal(err)
		}
		body := adminSequencesBody(t, web(wk), "/admin/wiki")
		if !strings.Contains(body, "<code>dev</code> being deleted for good since 2026-12-20T10:00:00Z") || strings.Contains(body, "hushlist") {
			t.Errorf("%q: the notice %s", stage, body)
		}
		if !strings.Contains(body, "1 deletion isn't finished yet: Zonewiki tries again at the next start") {
			t.Errorf("%q: not said to be tried again", stage)
		}
		if strings.Contains(body, "is at its place again") != held {
			t.Errorf("%q: says a folder is in its way %v, want %v", stage, !held, held)
		}
	}
	if err := errors.Join(os.Remove(filepath.Join(dir, "intent.json")), os.Mkdir(filepath.Join(dir, "space"), 0o700)); err != nil {
		t.Fatal(err)
	}
	if body := adminSequencesBody(t, web(wk), "/admin/wiki"); !strings.Contains(body, "deletion for good is lost") || !strings.Contains(body, "<code>.zone/sequences/"+id+"</code>") {
		t.Errorf("its record lost: %s", body)
	}
}

// A move cut off shows on both admin tabs: whose, when, what is in both places
// and where, and what to do. dana, an admin in dev alone, is named dev's copies
// and to ask the mover before she deletes one whose other copy she can't see; the
// private space and its page, the task's title and the other space's name of the
// page are nowhere in the page, nor in sharing mode a page not for sharing. A note
// that can't be read, and notes that can't be listed, are said, never none.
func TestAdminNoticeOfAMoveCutOff(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, map[string]string{"main/index": "# Home\n", "dev/plan": "# Plan\n", "ops/hushplan": "# Plan\n",
		"~/bob/journal/secretplan": "# Plan\n", "ops/hushtwo": "# Plan\n"})
	gitDoorSpaceFile(t, wk, "dev", "members = dana:owns\n")
	gitDoorSpaceFile(t, wk, "ops", "members = bob:owns\n")
	wikitest.OnStores(t, wk, "main", "dev", "ops", "~/bob/journal")
	wikitest.WithUsers(t, wk, "bob", "dana")
	wk.Store.Settings().Users["dana"].Role = people.RoleAdmin
	wk.Store.Settings().Timezone = "UTC"
	for space, id := range map[string]string{"dev": "t1", "ops": "t1", "main": "t2"} {
		dir := filepath.Join(wk.Store.Cfg.Data, space, "_tasks")
		if err := errors.Join(os.MkdirAll(dir, 0o755), os.WriteFile(filepath.Join(dir, "tasks.json"), []byte(`[{"id": "`+id+`", "title": "Hushed title"}]`), 0o644)); err != nil {
			t.Fatal(err)
		}
	}
	sv := web(wk)
	tabs := []string{"/admin/users", "/admin/wiki"}
	for _, path := range tabs {
		if strings.Contains(adminSequencesBody(t, sv, path), "admin-half-moves") {
			t.Errorf("%s: a notice with no move cut off", path)
		}
	}
	notes := wk.Store.StatePath("moves", "open")
	if err := os.MkdirAll(notes, 0o700); err != nil {
		t.Fatal(err)
	}
	for id, rest := range map[string]string{
		"00000000000000aa": `"kind": "move", "pairs": [["dev/plan.md", "ops/hushplan.md"], ["~/bob/journal/secretplan.md", "ops/hushtwo.md"]]}`,
		"00000000000000bb": `"kind": "tasks", "tasks": [{"id": "t1", "stores": ["dev", "ops"]}]}`,
		"00000000000000cc": `"kind": "move", "pairs": [["ops/hushplan.md", "~/bob/journal/secretplan.md"]]}`,
		"00000000000000dd": `"kind"`,
	} {
		if err := os.WriteFile(filepath.Join(notes, id+".json"), []byte(`{"id": "`+id+`", "at": "2026-05-03T14:02:09.000Z", "user": "bob", `+rest), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	const cut = "A move between spaces was cut off on 3 May 2026, 14:02, by bob"
	for _, path := range tabs {
		body := adminSequencesBody(t, sv, path)
		for _, want := range []string{
			cut + ". 2 pages are in two of these spaces: dev, ops, 1 private space: who could read them at the old place still can. You see <code>dev/plan</code>. You can't see both copies of any of them: ask bob before you delete anything of them. Where both",
			cut + ". 1 task is in both dev and ops: who could read it at the old place still can. You see " +
				`<a href="/tasks?task=t1%40dev&amp;view=open">t1@dev</a>. You can't see both copies of it: ask bob before you delete anything of it. Where both`,
			cut + ". 1 page is in both ops and a private space: who could read it at the old place still can. You can't see both copies of it: ask bob",
			"<code>.zone/moves/open/00000000000000aa.json</code>",
			"its note can't be read, so Zonewiki can't tell what of it is in both places. The note is <code>.zone/moves/open/00000000000000dd.json</code>",
		} {
			if !strings.Contains(body, want) {
				t.Errorf("%s lacks %q", path, want)
			}
		}
		for _, hidden := range []string{"journal", "secretplan", "hush", "Hushed", "t1@ops", "t1%40ops"} {
			if strings.Contains(body, hidden) {
				t.Errorf("%s names %q, which dana may not see", path, hidden)
			}
		}
	}
	wk.Store.Settings().NoshareFolder = []string{"dev/"}
	if body := adminSequencesBody(t, sv, tabs[0], "zone-sharing=1"); strings.Contains(body, "dev/plan") || !strings.Contains(body, "still can. 1 page not for sharing isn't named here. You can't see both") {
		t.Errorf("in sharing mode: %s", body)
	}
	if err := errors.Join(os.Rename(notes, notes+".aside"), os.WriteFile(notes, nil, 0o600)); err != nil {
		t.Fatal(err)
	}
	for _, path := range tabs {
		if !strings.Contains(adminSequencesBody(t, sv, path), "it can't tell whether one was cut off half done") {
			t.Errorf("%s: not said that the notes can't be read", path)
		}
	}
}

// Of a move of many pages the notice names some, says how many more there are,
// and what to do with those the admin sees both copies of and those they don't,
// where the mover can't be asked; of one of which
// nothing is known to be in both places, only what can't be told.
func TestAMoveCutOffIsCutShortWithItsCount(t *testing.T) {
	t.Parallel()
	m := wiki.HalfMoveSeen{ID: "aa", At: "odd", User: "gone", Pages: halfMoveListed + 3, Unseen: 2, In: "both dev and ops", Untold: 1}
	for i := range halfMoveListed + 1 {
		m.Copies = append(m.Copies, []wiki.HalfCopy{{Name: fmt.Sprintf("dev/p%d", i)}, {Name: fmt.Sprintf("ops/p%d", i)}})
	}
	untold := wiki.HalfMoveSeen{ID: "bb", At: "odd", Untold: 2, In: "both dev and ops"}
	var b strings.Builder
	if err := views["users.html"].ExecuteTemplate(&b, "admin_sequences", sequenceNotice{Moves: []halfMoveRow{halfMoveRowOf(m, time.UTC), halfMoveRowOf(untold, time.UTC)}}); err != nil {
		t.Fatal(err)
	}
	const told = " in both dev and ops Zonewiki can't tell, as something there can't be read."
	for _, want := range []string{"cut off on odd, by gone. 23 pages are in", "<code>dev/p19</code>, <code>ops/p19</code>; 1 more not listed here. You can't see both copies of 2 of them: delete nothing of them before someone who sees both has looked. Compare the two copies of the rest. First commit the one you keep",
		"may be lost. Whether 1 more page or task is" + told + " Where both", "by Zonewiki. Whether 2 pages or tasks are" + told + "</li>"} {
		if !strings.Contains(b.String(), want) {
			t.Errorf("lacks %q: %s", want, b.String())
		}
	}
	if strings.Contains(b.String(), "p20") {
		t.Error("names more than it says")
	}
}

// Whoever made a move that was cut off has it on their Tasks page, once in every
// view, with links to both copies and what to do; an admin who isn't the mover
// hasn't, nor is anything told of a page with a copy the mover doesn't see. In
// sharing mode a page not for sharing isn't named. Notes that can't be listed leave
// the page as it is without them.
func TestTasksPageOfAMoveCutOff(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, map[string]string{"main/index": "# Home\n", "dev/plan": "# Plan\n", "ops/plan": "# Plan\n", "dev/lost": "# Lost\n", "shut/lost": "# Lost\n"})
	for space, member := range map[string]string{"dev": "bob", "ops": "bob", "shut": "dana"} {
		gitDoorSpaceFile(t, wk, space, "members = "+member+":owns, dana\n")
	}
	wikitest.OnStores(t, wk, "main", "dev", "ops", "shut")
	wikitest.WithUsers(t, wk, "bob", "dana")
	wk.Store.Settings().Users["dana"].Role = people.RoleAdmin
	wk.Store.Settings().Timezone = "UTC"
	for _, space := range []string{"dev", "ops"} {
		dir := filepath.Join(wk.Store.Cfg.Data, space, "_tasks")
		if err := errors.Join(os.MkdirAll(dir, 0o755), os.WriteFile(filepath.Join(dir, "tasks.json"), []byte(`[{"id": "t1", "title": "Prune"}]`), 0o644)); err != nil {
			t.Fatal(err)
		}
	}
	notes := wk.Store.StatePath("moves", "open")
	if err := errors.Join(os.MkdirAll(notes, 0o700), os.WriteFile(filepath.Join(notes, "00000000000000aa.json"), []byte(`{"id": "00000000000000aa", "at": "2026-05-03T14:02:09.000Z", "user": "bob", "kind": "move",
		"pairs": [["dev/plan.md", "ops/plan.md"], ["dev/lost.md", "shut/lost.md"]], "tasks": [{"id": "t1", "stores": ["dev", "ops"]}]}`), 0o600)); err != nil {
		t.Fatal(err)
	}
	sv := web(wk)
	page := func(user, path string, cookies ...string) string {
		w := httptest.NewRecorder()
		r := withUser(httptest.NewRequest("GET", path, nil), user)
		r.Header["Cookie"] = cookies
		sv.tasksPage(w, r)
		if !strings.Contains(w.Body.String(), "<article") {
			t.Fatalf("%s: %s: %d", user, path, w.Code)
		}
		return w.Body.String()
	}
	const begun, task, todo = `role="status">A move you began on 3 May 2026, 14:02 was cut off halfway. In both places now: `,
		`<a href="/tasks?task=t1%40dev&amp;view=open">t1@dev</a> and <a href="/tasks?task=t1%40ops&amp;view=open">t1@ops</a>.`,
		" Compare the two copies and save the one you keep again (a task: change something in it). Only then delete the other, or ask an owner of its space to.</div>"
	const row = begun + `<a href="/page/dev/plan">dev/plan</a> and <a href="/page/ops/plan">ops/plan</a>; ` + task + todo
	for _, path := range []string{"/tasks", "/tasks?list=inbox", "/tasks?list=none-such", "/tasks?tag=x"} {
		if body := page("bob", path); strings.Count(body, "tasks-half-move") != 1 || !strings.Contains(body, row) || strings.Contains(body, "lost") {
			t.Errorf("%s: bob's own move: %s", path, body)
		}
		if strings.Contains(page("dana", path), "tasks-half-move") {
			t.Errorf("%s: dana is told of bob's move", path)
		}
	}
	wk.Store.Settings().NoshareFolder = []string{"dev/"}
	if body := page("bob", "/tasks", "zone-sharing=1"); !strings.Contains(body, begun+task+" 1 page not for sharing isn't named here."+todo) || strings.Contains(body, "/plan") {
		t.Errorf("in sharing mode: %s", body)
	}
	if err := errors.Join(os.Rename(notes, notes+".aside"), os.WriteFile(notes, nil, 0o600)); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(page("bob", "/tasks"), "tasks-half-move") {
		t.Error("a row of notes that can't be listed")
	}
}

// The mover's row where no page may be named, where nothing is known and where
// more are in both places than it lists: the advice to delete is only there for
// what is known to be in both places.
func TestTheMoversRowOfWhatCantBeNamedOrTold(t *testing.T) {
	t.Parallel()
	for want, m := range map[string]wiki.HalfMoveSeen{
		"now: 2 pages not for sharing. Compare the two copies and save the one you keep again (a task: change something in it). Only then delete the other, or ask an owner of its space to.</div>":   {Pages: 2, NotShared: 2},
		"halfway. Whether 2 pages or tasks are in both places Zonewiki can't tell, as something there can't be read: delete nothing of them yet.</div>":                                               {Untold: 2},
		">p</a>; 2 more not listed here. Compare the two copies and save the one you keep again (a task: change something in it). Only then delete the other, or ask an owner of its space to.</div>": {Pages: halfMoveListed + 2, Copies: slices.Repeat([][]wiki.HalfCopy{{{Name: "p"}}}, halfMoveListed+2)},
	} {
		var b strings.Builder
		if err := views["tasks_page.html"].ExecuteTemplate(&b, "own_half_moves", []halfMoveRow{halfMoveRowOf(m, time.UTC)}); err != nil || !strings.HasSuffix(strings.TrimSpace(b.String()), want) {
			t.Errorf("%v: %s, want %q", err, b.String(), want)
		}
	}
}
