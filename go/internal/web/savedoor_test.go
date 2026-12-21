package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/asker"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/pages"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
)

// saveDoorAnswer: the JSON of a save's answer w (nil where it has none).
func saveDoorAnswer(t *testing.T, w *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &m); err != nil {
		return nil
	}
	return m
}

// saveDoorPost: user's auto-save form to the page notes, answered by
// apiSave under the page lock; a replay without editor_user as user's own
// copy posts it.
func saveDoorPost(sv *Server, user string, form url.Values) *httptest.ResponseRecorder {
	if form.Get("replay") == "1" && !form.Has("editor_user") {
		own := url.Values{"editor_user": {user}}
		for k, v := range form {
			own[k] = v
		}
		form = own
	}
	return editSavesSQLitePost(sv, underPagesLock(sv, sv.apiSave), user, "/api/save/main/notes", "main/notes", form)
}

// A replay of a copy that isn't the signed-in user's (alice's session
// ended without Sign out, bob signed in in the same browser, her stale
// editor posting her copy again), or that names no user, is refused
// (403): nothing written, merged, kept as a draft or noted, its base not
// kept. Her own replay is saved.
func TestAReplayOfAnotherUsersCopyIsRefused(t *testing.T) {
	text := "# Notes\n\nKept words.\n"
	wk := editSavesOnSQLiteOrGit(t, map[string]string{"main/notes": text})
	sv := web(wk)
	mine := "# Notes\n\nAlice's words.\n"
	h := mdtext.ContentHash(text)
	copyOf := func(who string) url.Values {
		return url.Values{"content": {mine}, "file_hash": {h}, "base": {text}, "leaving": {"1"}, "merge": {"1"}, "replay": {"1"}, "editor_user": {who}}
	}
	for what, form := range map[string]url.Values{"alice's": copyOf("alice"), "no one's": copyOf("")} {
		w := saveDoorPost(sv, "bob", form)
		if w.Code != http.StatusForbidden {
			t.Errorf("bob posting %s copy: %d %.300s", what, w.Code, w.Body.String())
		}
		if got, err := wk.Pages.PageText(nil, "main/notes"); err != nil || got != text {
			t.Errorf("%s: notes %q, %v", what, got, err)
		}
		for _, u := range []string{"alice", "bob"} {
			if _, ok := wk.Pages.DraftLeft(u, "main/notes"); ok {
				t.Errorf("%s: a left draft of %s's", what, u)
			}
			if wk.Pages.Taken(u, saveDoorTaken(form)) {
				t.Errorf("%s: noted taken for %s", what, u)
			}
		}
		if _, ok := wk.Pages.BaseText(h); ok {
			t.Errorf("%s: its base kept", what)
		}
	}
	if w := saveDoorPost(sv, "alice", copyOf("alice")); w.Code != http.StatusOK {
		t.Errorf("alice's own replay: %d %.300s", w.Code, w.Body.String())
	}
	if got, err := wk.Pages.PageText(nil, "main/notes"); err != nil || got != mine {
		t.Errorf("notes after alice's replay: %q, %v", got, err)
	}
}

// A refused save on leaving whose text was kept as the user's left draft
// says so (left: true), so the browser's copy of it can go; a refused
// auto-save, a conflict found only at the write (changedMeanwhile) and a
// visitor's refused save on leaving keep no draft and don't.
func TestARefusedLeavingSaveSaysItsDraftIsKept(t *testing.T) {
	text := "# Notes\n\nKept words.\n"
	wk := editSavesOnSQLiteOrGit(t, map[string]string{"main/notes": text})
	sv := web(wk)
	mine := "# Notes\n\nmine\n"
	w := saveDoorPost(sv, "alice", url.Values{"content": {mine}, "file_hash": {"0000"}, "leaving": {"1"}})
	if a := saveDoorAnswer(t, w); w.Code != http.StatusConflict || a["left"] != true {
		t.Errorf("alice's refused save on leaving: %d %.300s", w.Code, w.Body.String())
	}
	if d, ok := wk.Pages.DraftLeft("alice", "main/notes"); !ok || d.Content != mine {
		t.Errorf("alice's left draft: %v %+v", ok, d)
	}
	w = saveDoorPost(sv, "bob", url.Values{"content": {mine}, "file_hash": {"0000"}})
	if a := saveDoorAnswer(t, w); w.Code != http.StatusConflict || a["left"] != nil {
		t.Errorf("bob's refused auto-save: %d %.300s", w.Code, w.Body.String())
	}
	cw := httptest.NewRecorder()
	sv.changedMeanwhile(cw, &pages.EditorSave{Slug: "main/notes"})
	if a := saveDoorAnswer(t, cw); cw.Code != http.StatusConflict || a["left"] != nil {
		t.Errorf("changed meanwhile: %d %.300s", cw.Code, cw.Body.String())
	}
	wk.Store.Cfg.Public = store.PublicEdit
	w = saveDoorPost(sv, store.Visitor, url.Values{"content": {mine}, "file_hash": {"0000"}, "leaving": {"1"}})
	if a := saveDoorAnswer(t, w); w.Code != http.StatusConflict || a["left"] != nil {
		t.Errorf("a visitor's refused save on leaving: %d %.300s", w.Code, w.Body.String())
	}
}

// saveDoorForgotten: notes, from base, changed by bob in its last line
// since, its base known to no list (as after a restart); the text
// alice's save of a change to its first line, from base, merges into.
func saveDoorForgotten(t *testing.T) (wk *wiki.Wiki, sv *Server, base, mine string) {
	t.Helper()
	base = "# Notes\n\none\n\ntwo\n\nthree\n"
	wk = editSavesOnSQLiteOrGit(t, map[string]string{"main/notes": base})
	sv = web(wk)
	theirs := "# Notes\n\none\n\ntwo\n\nthree by bob\n"
	if w := saveDoorPost(sv, "bob", url.Values{"content": {theirs}, "file_hash": {mdtext.ContentHash(base)}}); w.Code != http.StatusOK {
		t.Fatalf("bob's save: %d %.300s", w.Code, w.Body.String())
	}
	if _, ok := wk.Pages.BaseText(mdtext.ContentHash(base)); ok {
		t.Fatal("the base is still known")
	}
	return wk, sv, base, "# Notes\n\none by alice\n\ntwo\n\nthree\n"
}

// A whole page's save on leaving that carries the text it was made from
// (base, checked by its hash) merges with the change made since, though
// Zonewiki forgot that text (a restart): before, a conflict with nothing
// to merge from.
func TestASaveCarryingItsBaseMergesAfterTheBaseIsForgotten(t *testing.T) {
	wk, sv, base, mine := saveDoorForgotten(t)
	w := saveDoorPost(sv, "alice", url.Values{"content": {mine}, "file_hash": {mdtext.ContentHash(base)}, "base": {base}, "merge": {"1"}, "leaving": {"1"}})
	if a := saveDoorAnswer(t, w); w.Code != http.StatusOK || a["merged"] != true {
		t.Errorf("alice's save with its base: %d %.300s", w.Code, w.Body.String())
	}
	if got, err := wk.Pages.PageText(nil, "main/notes"); err != nil || got != "# Notes\n\none by alice\n\ntwo\n\nthree by bob\n" {
		t.Errorf("notes: %q, %v", got, err)
	}
}

// A base whose hash isn't the save's file_hash is kept nowhere: the save
// is the conflict it was without one.
func TestABaseOfAnotherHashIsIgnored(t *testing.T) {
	wk, sv, base, mine := saveDoorForgotten(t)
	other := base + "\nmore\n"
	w := saveDoorPost(sv, "alice", url.Values{"content": {mine}, "file_hash": {mdtext.ContentHash(base)}, "base": {other}, "merge": {"1"}, "leaving": {"1"}})
	if w.Code != http.StatusConflict {
		t.Errorf("alice's save with another base: %d %.300s", w.Code, w.Body.String())
	}
	if _, ok := wk.Pages.BaseText(mdtext.ContentHash(other)); ok {
		t.Error("the other base was kept")
	}
}

// The browser's copy of a save on leaving Zonewiki took, posted again
// (replay=1), writes nothing and is answered as taken, with the page's
// hash now, though the page changed since (bob's save); the note is a
// file, so it survives a restart. Another text of alice's, or
// alice's text replayed by bob, is no taken one: saved as any save on
// leaving.
func TestAReplayOfATakenTextWritesNothing(t *testing.T) {
	text := "# Notes\n\nKept words.\n"
	wk := editSavesOnSQLiteOrGit(t, map[string]string{"main/notes": text})
	sv := web(wk)
	mine := "# Notes\n\nAlice's words.\n"
	leaving := url.Values{"content": {mine}, "file_hash": {mdtext.ContentHash(text)}, "leaving": {"1"}, "merge": {"1"}}
	if w := saveDoorPost(sv, "alice", leaving); w.Code != http.StatusOK {
		t.Fatalf("alice's save on leaving: %d %.300s", w.Code, w.Body.String())
	}
	bobs := "# Notes\n\nBob's words.\n"
	if w := saveDoorPost(sv, "bob", url.Values{"content": {bobs}, "file_hash": {mdtext.ContentHash(mine)}}); w.Code != http.StatusOK {
		t.Fatalf("bob's save: %d %.300s", w.Code, w.Body.String())
	}
	if _, err := os.Stat(filepath.Join(wk.Pages.LeftDraftsDir(), "alice", "main", "notes.taken")); err != nil {
		t.Errorf("the note is no file, lost at a restart: %v", err)
	}
	replay := url.Values{"replay": {"1"}}
	for k, v := range leaving {
		replay[k] = v
	}
	w := saveDoorPost(sv, "alice", replay)
	if a := saveDoorAnswer(t, w); w.Code != http.StatusOK || a["taken"] != true || a["file_hash"] != mdtext.ContentHash(bobs) {
		t.Errorf("alice's replay of a taken text: %d %.300s", w.Code, w.Body.String())
	}
	if got, err := wk.Pages.PageText(nil, "main/notes"); err != nil || got != bobs {
		t.Errorf("notes after the replay: %q, %v", got, err)
	}
	if _, ok := wk.Pages.DraftLeft("alice", "main/notes"); ok {
		t.Error("the replay kept a left draft")
	}
	w = saveDoorPost(sv, "bob", replay)
	if a := saveDoorAnswer(t, w); a["taken"] != nil {
		t.Errorf("bob's replay of alice's text: %d %.300s", w.Code, w.Body.String())
	}
	other := url.Values{"replay": {"1"}, "content": {"# Notes\n\nAlice's other words.\n"}, "file_hash": {mdtext.ContentHash(text)}, "leaving": {"1"}}
	w = saveDoorPost(sv, "alice", other)
	if a := saveDoorAnswer(t, w); w.Code != http.StatusConflict || a["taken"] != nil || a["left"] != true {
		t.Errorf("alice's replay of another text: %d %.300s", w.Code, w.Body.String())
	}
}

// Every save on leaving Zonewiki takes is noted: written, kept by
// keep_left=1, or refused and kept as the left draft; none for a
// refused auto-save.
func TestEverySaveOnLeavingTakenIsNoted(t *testing.T) {
	text := "# Notes\n\nKept words.\n"
	wk := editSavesOnSQLiteOrGit(t, map[string]string{"main/notes": text})
	sv := web(wk)
	for what, form := range map[string]url.Values{
		"kept":    {"content": {"# Notes\n\nkept\n"}, "file_hash": {mdtext.ContentHash(text)}, "keep_left": {"1"}},
		"refused": {"content": {"# Notes\n\nrefused\n"}, "file_hash": {"0000"}, "leaving": {"1"}},
		"written": {"content": {"# Notes\n\nwritten\n"}, "file_hash": {mdtext.ContentHash(text)}, "leaving": {"1"}},
	} {
		saveDoorPost(sv, "alice", form)
		if !wk.Pages.Taken("alice", saveDoorTaken(form)) {
			t.Errorf("%s: not noted", what)
		}
	}
	auto := "# Notes\n\nan auto-save refused\n"
	saveDoorPost(sv, "alice", url.Values{"content": {auto}, "file_hash": {"0000"}})
	if wk.Pages.Taken("alice", &pages.EditorSave{Slug: "main/notes", Text: auto, FileHash: "0000"}) {
		t.Error("a refused auto-save noted")
	}
}

// A note that can't be written (alice's drafts' folder a file) leaves the
// save on leaving as it went: written, 200; the copy is then no taken one.
func TestASaveWhoseNoteCantBeWrittenStands(t *testing.T) {
	text := "# Notes\n\nKept words.\n"
	wk := editSavesOnSQLiteOrGit(t, map[string]string{"main/notes": text})
	sv := web(wk)
	editSavesKeptNowhere(t, wk)
	mine := "# Notes\n\nAlice's words.\n"
	w := saveDoorPost(sv, "alice", url.Values{"content": {mine}, "file_hash": {mdtext.ContentHash(text)}, "leaving": {"1"}})
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), mdtext.ContentHash(mine)) {
		t.Errorf("alice's save on leaving: %d %.300s", w.Code, w.Body.String())
	}
	if got, err := wk.Pages.PageText(nil, "main/notes"); err != nil || got != mine {
		t.Errorf("notes: %q, %v", got, err)
	}
	if wk.Pages.Taken("alice", &pages.EditorSave{Slug: "main/notes", Text: mine, FileHash: mdtext.ContentHash(text)}) {
		t.Error("noted")
	}
}

// saveDoorTaken: the whole page's save form posts to notes.
func saveDoorTaken(form url.Values) *pages.EditorSave {
	return &pages.EditorSave{Slug: "main/notes", Text: form.Get("content"), FileHash: form.Get("file_hash")}
}

// A save from an editor opened for another user than the signed-in one
// (alice's session ended without Sign out, bob signed in in the same
// browser, her open editor saving under his session): its auto-save, its
// save on leaving (leaving=1, keep_left=1) and Done are refused (403),
// nothing written, merged, kept as a draft or noted; an empty name (a
// visitor's page) is refused under a session too. Her save under her own
// session, and a save naming no user (an editor still running the script
// from before a deploy), are saved.
func TestASaveFromAnotherUsersEditorIsRefused(t *testing.T) {
	text := "# Notes\n\nKept words.\n"
	wk := editSavesOnSQLiteOrGit(t, map[string]string{"main/notes": text})
	sv := web(wk)
	mine := "# Notes\n\nAlice's words.\n"
	h := mdtext.ContentHash(text)
	done := func(user string, form url.Values) *httptest.ResponseRecorder {
		return editSavesSQLitePost(sv, underPagesLock(sv, sv.savePage), user, "/edit/main/notes", "main/notes", form)
	}
	saves := map[string]func(who string) url.Values{
		"auto-save": func(who string) url.Values {
			return url.Values{"content": {mine}, "file_hash": {h}, "merge": {"1"}, "editor_user": {who}}
		},
		"save on leaving": func(who string) url.Values {
			return url.Values{"content": {mine}, "file_hash": {h}, "leaving": {"1"}, "merge": {"1"}, "editor_user": {who}}
		},
		"keep_left": func(who string) url.Values {
			return url.Values{"content": {mine}, "file_hash": {"0000"}, "leaving": {"1"}, "keep_left": {"1"}, "editor_user": {who}}
		},
		"Done": func(who string) url.Values {
			return url.Values{"content": {mine}, "file_hash": {h}, "editor_user": {who}}
		},
	}
	for what, form := range saves {
		for _, who := range []string{"alice", ""} {
			post := saveDoorPost
			if what == "Done" {
				post = func(_ *Server, user string, f url.Values) *httptest.ResponseRecorder { return done(user, f) }
			}
			w := post(sv, "bob", form(who))
			if w.Code != http.StatusForbidden {
				t.Errorf("bob posting %s for %q: %d %.300s", what, who, w.Code, w.Body.String())
			}
			if got, err := wk.Pages.PageText(nil, "main/notes"); err != nil || got != text {
				t.Fatalf("%s for %q: notes %q, %v", what, who, got, err)
			}
			for _, u := range []string{"alice", "bob"} {
				if _, ok := wk.Pages.DraftLeft(u, "main/notes"); ok {
					t.Errorf("%s for %q: a left draft of %s's", what, who, u)
				}
				if wk.Pages.Taken(u, saveDoorTaken(form(who))) {
					t.Errorf("%s for %q: noted taken for %s", what, who, u)
				}
			}
			if _, ok := wk.Pages.BaseText(h); ok {
				t.Errorf("%s for %q: its base kept", what, who)
			}
		}
	}
	if w := saveDoorPost(sv, "alice", saves["auto-save"]("alice")); w.Code != http.StatusOK {
		t.Errorf("alice's own auto-save: %d %.300s", w.Code, w.Body.String())
	}
	if got, err := wk.Pages.PageText(nil, "main/notes"); err != nil || got != mine {
		t.Errorf("notes after alice's auto-save: %q, %v", got, err)
	}
	unnamed := "# Notes\n\nBob's words.\n"
	if w := saveDoorPost(sv, "bob", url.Values{"content": {unnamed}, "file_hash": {mdtext.ContentHash(mine)}}); w.Code != http.StatusOK {
		t.Errorf("bob's save naming no user: %d %.300s", w.Code, w.Body.String())
	}
	if w := done("bob", url.Values{"content": {unnamed}, "file_hash": {mdtext.ContentHash(unnamed)}, "editor_user": {"bob"}}); w.Code != http.StatusFound {
		t.Errorf("bob's own Done: %d %.300s", w.Code, w.Body.String())
	}
	if got, err := wk.Pages.PageText(nil, "main/notes"); err != nil || got != unnamed {
		t.Errorf("notes after bob's saves: %q, %v", got, err)
	}
}

// A visitor's editor names no one (editor_user empty): saved under the
// visitor's session, refused under a user's.
func TestAVisitorsEditorNamesNoOne(t *testing.T) {
	post := func(user, named string) bool {
		r := httptest.NewRequest("POST", "/api/save/main/notes", strings.NewReader(url.Values{"editor_user": {named}}.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		return refuseOtherUsersSave(httptest.NewRecorder(), withUser(r, user))
	}
	if post(store.Visitor, "") {
		t.Error("a visitor's own save refused")
	}
	if !post(store.Visitor, "alice") || !post("alice", "") {
		t.Error("a save named for someone else not refused")
	}
}

// The refusal's words are true whoever is signed in now: alice's session
// ended and bob signed in, or (a wiki visitors edit) no one, her session
// a visitor's now; a visitor's editor under a session.
func TestARefusedEditorSaveSaysWhoIsNoLongerSignedIn(t *testing.T) {
	for _, c := range []struct{ user, named, want string }{
		{"bob", "alice", "you’re no longer signed in as alice in this browser"},
		{store.Visitor, "alice", "you’re no longer signed in as alice in this browser"},
		{"bob", "", "someone has signed in in this browser since this editor was opened"},
	} {
		r := httptest.NewRequest("POST", "/api/save/main/notes", strings.NewReader(url.Values{"editor_user": {c.named}}.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		w := httptest.NewRecorder()
		if !refuseOtherUsersSave(w, withUser(r, c.user)) || !strings.HasPrefix(w.Body.String(), c.want) {
			t.Errorf("%s, editor of %q: %d %q", c.user, c.named, w.Code, w.Body.String())
		}
	}
}

// A replay of a text taken once but saved over since is no taken one:
// alice left the page at x (noted), typed "foo" (auto-saved), took it
// out again offline and closed the tab; her copy, x sent from x+foo's
// hash, is saved (x again), never dropped as taken.
func TestAReplayOfATextSavedOverSinceIsNotTaken(t *testing.T) {
	text := "# Notes\n\nKept words.\n"
	wk := editSavesOnSQLiteOrGit(t, map[string]string{"main/notes": text})
	sv := web(wk)
	x := "# Notes\n\nAlice's words.\n"
	if w := saveDoorPost(sv, "alice", url.Values{"content": {x}, "file_hash": {mdtext.ContentHash(text)}, "leaving": {"1"}}); w.Code != http.StatusOK {
		t.Fatalf("alice's save on leaving: %d %.300s", w.Code, w.Body.String())
	}
	foo := x + "\nfoo\n"
	if w := saveDoorPost(sv, "alice", url.Values{"content": {foo}, "file_hash": {mdtext.ContentHash(x)}}); w.Code != http.StatusOK {
		t.Fatalf("alice's auto-save of foo: %d %.300s", w.Code, w.Body.String())
	}
	w := saveDoorPost(sv, "alice", url.Values{"content": {x}, "file_hash": {mdtext.ContentHash(foo)}, "leaving": {"1"}, "merge": {"1"}, "replay": {"1"}})
	if a := saveDoorAnswer(t, w); w.Code != http.StatusOK || a["taken"] != nil {
		t.Errorf("the replay of x from x+foo: %d %.300s", w.Code, w.Body.String())
	}
	if got, err := wk.Pages.PageText(nil, "main/notes"); err != nil || got != x {
		t.Errorf("notes after the replay: %q, %v", got, err)
	}
}

// A replay comes from an editor just opened: it drops no one from who is
// editing, as a save on leaving does.
func TestAReplayLeavesWhoIsEditing(t *testing.T) {
	text := "# Notes\n\nKept words.\n"
	wk := editSavesOnSQLiteOrGit(t, map[string]string{"main/notes": text})
	sv := web(wk)
	now := wk.Store.Now()
	alice, bob := &shared.Req{User: asker.User("alice")}, &shared.Req{User: asker.User("bob")}
	for _, replay := range []string{"1", ""} {
		wk.Pages.SeenEditing(alice, "main/notes", text, "", false, mdtext.ContentHash(text), "", now)
		saveDoorPost(sv, "alice", url.Values{"content": {text + "\nmore " + replay + "\n"}, "file_hash": {"0000"}, "leaving": {"1"}, "replay": {replay}})
		if got := wk.Pages.IsEditingNow(bob, "main/notes", "alice", now); got != (replay == "1") {
			t.Errorf("replay=%q: alice still editing: %v", replay, got)
		}
	}
}

// A posted base is kept only for a whole page's save on leaving
// (leaving=1, keep_left=1) of a signed-in user: an auto-save's, a
// section's and a visitor's are not, so no one fills the list of texts
// merged from at will.
func TestABaseIsKeptOnlyForAWholePagesSaveOnLeaving(t *testing.T) {
	wk, sv, base, mine := saveDoorForgotten(t)
	h := mdtext.ContentHash(base)
	for what, f := range map[string]struct {
		user string
		form url.Values
	}{
		"an auto-save": {"alice", url.Values{"content": {mine}, "file_hash": {h}, "base": {base}}},
		"a section":    {"alice", url.Values{"content": {"one by alice\n"}, "file_hash": {h}, "start_char": {"9"}, "end_char": {"13"}, "base": {base}, "leaving": {"1"}}},
		"a visitor's":  {store.Visitor, url.Values{"content": {mine}, "file_hash": {h}, "base": {base}, "leaving": {"1"}}},
	} {
		wk.Store.Cfg.Public = store.PublicEdit
		saveDoorPost(sv, f.user, f.form)
		if _, ok := wk.Pages.BaseText(h); ok {
			t.Errorf("%s: its base kept", what)
		}
	}
}

// saveDoorReplay: form, a save on leaving, as its copy posts it again.
func saveDoorReplay(form url.Values) url.Values {
	replay := url.Values{"replay": {"1"}}
	for k, v := range form {
		replay[k] = v
	}
	return replay
}

// saveDoorKeptAgain: alice's replay of form, noted taken but sent from
// the text notes holds again (text), is kept as her left draft and
// answered so (409 left: true, the page's hash), never taken and never
// written over the page.
func saveDoorKeptAgain(t *testing.T, wk *wiki.Wiki, sv *Server, form url.Values, text string) {
	t.Helper()
	w := saveDoorPost(sv, "alice", saveDoorReplay(form))
	if a := saveDoorAnswer(t, w); w.Code != http.StatusConflict || a["taken"] != nil || a["left"] != true || a["file_hash"] != mdtext.ContentHash(text) {
		t.Errorf("the replay onto the text it was sent from: %d %.300s", w.Code, w.Body.String())
	}
	if got, err := wk.Pages.PageText(nil, "main/notes"); err != nil || got != text {
		t.Errorf("notes after the replay: %q, %v", got, err)
	}
	if d, ok := wk.Pages.DraftLeft("alice", "main/notes"); !ok || d.Content != form.Get("content") || d.Base != text {
		t.Errorf("alice's left draft: %v %+v", ok, d)
	}
}

// Alice's save on leaving x, taken, then reverted by bob; she makes the
// same edit again offline and closes the tab. Her copy (x from the
// text's hash again) is the noted save, but the page holds the text it
// was sent from: kept as her left draft for the banner, the revert left
// as it is; never dropped as taken.
func TestAReplayOfAnEditMadeAgainAfterARevertIsKeptAsADraft(t *testing.T) {
	text := "# Notes\n\nKept words.\n"
	wk := editSavesOnSQLiteOrGit(t, map[string]string{"main/notes": text})
	sv := web(wk)
	x := url.Values{"content": {"# Notes\n\nAlice's words.\n"}, "file_hash": {mdtext.ContentHash(text)}, "leaving": {"1"}, "merge": {"1"}}
	if w := saveDoorPost(sv, "alice", x); w.Code != http.StatusOK {
		t.Fatalf("alice's save on leaving: %d %.300s", w.Code, w.Body.String())
	}
	if w := saveDoorPost(sv, "bob", url.Values{"content": {text}, "file_hash": {mdtext.ContentHash(x.Get("content"))}}); w.Code != http.StatusOK {
		t.Fatalf("bob's revert: %d %.300s", w.Code, w.Body.String())
	}
	saveDoorKeptAgain(t, wk, sv, x, text)
}

// A save kept by keep_left=1 leaves the page at the text it was sent
// from: the draft discarded and the same text left again offline, its
// copy is kept as the left draft again (409 left: true), never taken
// with no draft.
func TestAReplayOfAKeptLeftSaveIsKeptAgain(t *testing.T) {
	text := "# Notes\n\nKept words.\n"
	wk := editSavesOnSQLiteOrGit(t, map[string]string{"main/notes": text})
	sv := web(wk)
	kept := url.Values{"content": {"# Notes\n\nkept\n"}, "file_hash": {mdtext.ContentHash(text)}, "keep_left": {"1"}}
	if w := saveDoorPost(sv, "alice", kept); w.Code != http.StatusNoContent {
		t.Fatalf("alice's keep_left: %d %.300s", w.Code, w.Body.String())
	}
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		wk.Pages.DropDraft(ph, "alice", "main/notes", kept.Get("content"), "") // discarded
	})
	if _, ok := wk.Pages.DraftLeft("alice", "main/notes"); ok {
		t.Fatal("the draft not discarded")
	}
	saveDoorKeptAgain(t, wk, sv, kept, text)
}

// A new page alice made on leaving (taken), deleted since, and made
// again with the same text offline: her copy, sent from no page, finds
// none, so no banner could offer it; it makes the page again, as any
// save on leaving, never dropped as taken.
func TestAReplayOfANewPageMadeAgainAfterItsDeleteMakesIt(t *testing.T) {
	wk := editSavesOnSQLiteOrGit(t, map[string]string{"main/other": "# Other\n"})
	sv := web(wk)
	x := url.Values{"content": {"# Notes\n\nAlice's words.\n"}, "leaving": {"1"}}
	if w := saveDoorPost(sv, "alice", x); w.Code != http.StatusOK {
		t.Fatalf("alice's new page on leaving: %d %.300s", w.Code, w.Body.String())
	}
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := wk.Pages.DeletePageOp(ph, asker.User("bob"), "main/notes", ""); err != nil {
			t.Fatal(err)
		}
	})
	w := saveDoorPost(sv, "alice", saveDoorReplay(x))
	if a := saveDoorAnswer(t, w); w.Code != http.StatusOK || a["taken"] != nil {
		t.Errorf("the replay of the page made again: %d %.300s", w.Code, w.Body.String())
	}
	if got, err := wk.Pages.PageText(nil, "main/notes"); err != nil || got != x.Get("content") {
		t.Errorf("notes after the replay: %q, %v", got, err)
	}
}

// The editor's form names the user it was opened for (editor_user), so
// Done's post and every save the editor builds from it carry the name.
func TestTheEditorNamesWhomItWasOpenedFor(t *testing.T) {
	wk := editSavesOnSQLiteOrGit(t, map[string]string{"main/notes": "# Notes\n\nKept words.\n"})
	sv := web(wk)
	w := pageReadsGet(sv, sv.editPage, "/edit/main/notes", "main/notes")
	if !strings.Contains(w.Body.String(), `<input type="hidden" name="editor_user" id="editor-user" value="alice">`) {
		t.Errorf("editor: %d, no editor_user for alice in %.300s", w.Code, w.Body.String())
	}
}
