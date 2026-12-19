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
	"time"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/pages"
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
// apiSave under the page lock.
func saveDoorPost(sv *Server, user string, form url.Values) *httptest.ResponseRecorder {
	return editSavesSQLitePost(sv, underPagesLock(sv, sv.apiSave), user, "/api/save/notes", "notes", form)
}

// A refused save on leaving whose text was kept as the user's left draft
// says so (left: true), so the browser's copy of it can go; a refused
// auto-save, a conflict found only at the write (changedMeanwhile) and a
// visitor's refused save on leaving keep no draft and don't.
func TestARefusedLeavingSaveSaysItsDraftIsKept(t *testing.T) {
	text := "# Notes\n\nKept words.\n"
	wk := editSavesOnSQLiteOrGit(t, map[string]string{"notes": text})
	sv := web(wk)
	mine := "# Notes\n\nmine\n"
	w := saveDoorPost(sv, "alice", url.Values{"content": {mine}, "file_hash": {"0000"}, "leaving": {"1"}})
	if a := saveDoorAnswer(t, w); w.Code != http.StatusConflict || a["left"] != true {
		t.Errorf("alice's refused save on leaving: %d %.300s", w.Code, w.Body.String())
	}
	if d, ok := wk.Pages.DraftLeft("alice", "notes"); !ok || d.Content != mine {
		t.Errorf("alice's left draft: %v %+v", ok, d)
	}
	w = saveDoorPost(sv, "bob", url.Values{"content": {mine}, "file_hash": {"0000"}})
	if a := saveDoorAnswer(t, w); w.Code != http.StatusConflict || a["left"] != nil {
		t.Errorf("bob's refused auto-save: %d %.300s", w.Code, w.Body.String())
	}
	cw := httptest.NewRecorder()
	sv.changedMeanwhile(cw, &pages.EditorSave{Slug: "notes"})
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
	wk = editSavesOnSQLiteOrGit(t, map[string]string{"notes": base})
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

// A whole page's save that carries the text it was made from (base,
// checked by its hash) merges with the change made since, though
// Zonewiki forgot that text (a restart): before, a conflict with nothing
// to merge from.
func TestASaveCarryingItsBaseMergesAfterTheBaseIsForgotten(t *testing.T) {
	wk, sv, base, mine := saveDoorForgotten(t)
	w := saveDoorPost(sv, "alice", url.Values{"content": {mine}, "file_hash": {mdtext.ContentHash(base)}, "base": {base}, "merge": {"1"}})
	if a := saveDoorAnswer(t, w); w.Code != http.StatusOK || a["merged"] != true {
		t.Errorf("alice's save with its base: %d %.300s", w.Code, w.Body.String())
	}
	if got, err := wk.Pages.PageText(nil, "notes"); err != nil || got != "# Notes\n\none by alice\n\ntwo\n\nthree by bob\n" {
		t.Errorf("notes: %q, %v", got, err)
	}
}

// A base whose hash isn't the save's file_hash is kept nowhere: the save
// is the conflict it was without one.
func TestABaseOfAnotherHashIsIgnored(t *testing.T) {
	wk, sv, base, mine := saveDoorForgotten(t)
	other := base + "\nmore\n"
	w := saveDoorPost(sv, "alice", url.Values{"content": {mine}, "file_hash": {mdtext.ContentHash(base)}, "base": {other}, "merge": {"1"}})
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
	wk := editSavesOnSQLiteOrGit(t, map[string]string{"notes": text})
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
	if _, err := os.Stat(filepath.Join(wk.Pages.LeftDraftsDir(), "alice", "notes.taken")); err != nil {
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
	if got, err := wk.Pages.PageText(nil, "notes"); err != nil || got != bobs {
		t.Errorf("notes after the replay: %q, %v", got, err)
	}
	if _, ok := wk.Pages.DraftLeft("alice", "notes"); ok {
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
// refused auto-save, and none for a visitor (no file in the drafts'
// folder).
func TestEverySaveOnLeavingTakenIsNoted(t *testing.T) {
	text := "# Notes\n\nKept words.\n"
	wk := editSavesOnSQLiteOrGit(t, map[string]string{"notes": text})
	sv := web(wk)
	for what, form := range map[string]url.Values{
		"kept":    {"content": {"# Notes\n\nkept\n"}, "file_hash": {mdtext.ContentHash(text)}, "keep_left": {"1"}},
		"refused": {"content": {"# Notes\n\nrefused\n"}, "file_hash": {"0000"}, "leaving": {"1"}},
		"written": {"content": {"# Notes\n\nwritten\n"}, "file_hash": {mdtext.ContentHash(text)}, "leaving": {"1"}},
	} {
		saveDoorPost(sv, "alice", form)
		if !wk.Pages.Taken("alice", "notes", mdtext.ContentHash(form.Get("content"))) {
			t.Errorf("%s: not noted", what)
		}
	}
	auto := "# Notes\n\nan auto-save refused\n"
	saveDoorPost(sv, "alice", url.Values{"content": {auto}, "file_hash": {"0000"}})
	if wk.Pages.Taken("alice", "notes", mdtext.ContentHash(auto)) {
		t.Error("a refused auto-save noted")
	}
	wk.Store.Cfg.Public = store.PublicEdit
	visitors := "# Notes\n\na visitor's\n"
	if w := saveDoorPost(sv, store.Visitor, url.Values{"content": {visitors}, "leaving": {"1"}, "overwrite": {"1"}}); w.Code != http.StatusOK {
		t.Fatalf("the visitor's save: %d %.300s", w.Code, w.Body.String())
	}
	if _, err := os.Stat(filepath.Join(wk.Pages.LeftDraftsDir(), store.Visitor)); !os.IsNotExist(err) {
		t.Errorf("a visitor's note: %v", err)
	}
}

// A note that can't be written (alice's drafts' folder a file) leaves the
// save on leaving as it went: written, 200; the copy is then no taken one.
func TestASaveWhoseNoteCantBeWrittenStands(t *testing.T) {
	text := "# Notes\n\nKept words.\n"
	wk := editSavesOnSQLiteOrGit(t, map[string]string{"notes": text})
	sv := web(wk)
	editSavesKeptNowhere(t, wk)
	mine := "# Notes\n\nAlice's words.\n"
	w := saveDoorPost(sv, "alice", url.Values{"content": {mine}, "file_hash": {mdtext.ContentHash(text)}, "leaving": {"1"}})
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), mdtext.ContentHash(mine)) {
		t.Errorf("alice's save on leaving: %d %.300s", w.Code, w.Body.String())
	}
	if got, err := wk.Pages.PageText(nil, "notes"); err != nil || got != mine {
		t.Errorf("notes: %q, %v", got, err)
	}
	if wk.Pages.Taken("alice", "notes", mdtext.ContentHash(mine)) {
		t.Error("noted")
	}
}

// A note older than a left draft is kept is no note.
func TestAnOldNoteIsNoNote(t *testing.T) {
	text := "# Notes\n\nKept words.\n"
	wk := editSavesOnSQLiteOrGit(t, map[string]string{"notes": text})
	sv := web(wk)
	mine := "# Notes\n\nAlice's words.\n"
	saveDoorPost(sv, "alice", url.Values{"content": {mine}, "file_hash": {mdtext.ContentHash(text)}, "leaving": {"1"}})
	p := filepath.Join(wk.Pages.LeftDraftsDir(), "alice", "notes.taken")
	old, _ := json.Marshal(map[string]any{"hash": mdtext.ContentHash(mine), "at": time.Now().Add(-31 * 24 * time.Hour)})
	if err := os.WriteFile(p, old, 0o600); err != nil {
		t.Fatal(err)
	}
	if wk.Pages.Taken("alice", "notes", mdtext.ContentHash(mine)) {
		t.Error("a note of 31 days ago is taken")
	}
}
