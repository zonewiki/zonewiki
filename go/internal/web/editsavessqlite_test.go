package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// editSavesSQLitePost: what user is answered for the editor's form
// posted to target, handled by h with the route's slug.
func editSavesSQLitePost(sv *Server, h func(http.ResponseWriter, *http.Request), user, target, slug string, form url.Values) *httptest.ResponseRecorder {
	r := withUser(httptest.NewRequest("POST", target, strings.NewReader(form.Encode())), user)
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.SetPathValue("slug", slug)
	w := httptest.NewRecorder()
	h(w, r)
	return w
}

// On a SQLite wiki the editor's auto-save of a whole page writes it
// (before: 500, the page having no file).
func TestOnSQLiteTheEditorsAutoSaveWrites(t *testing.T) {
	text := "# Notes\n\nKept words.\n"
	wk := pageReadsOnSQLite(t, map[string]string{"main/notes": text})
	sv := web(wk)
	mine := "# Notes\n\nAlice's words.\n"
	w := editSavesSQLitePost(sv, underPagesLock(sv, sv.apiSave), "alice", "/api/save/main/notes", "main/notes", url.Values{"content": {mine}, "file_hash": {mdtext.ContentHash(text)}})
	if w.Code != http.StatusOK {
		t.Errorf("auto-save: %d %.300s", w.Code, w.Body.String())
	}
	if got, err := wk.Pages.PageText(nil, "main/notes"); err != nil || got != mine {
		t.Errorf("notes after the auto-save: %q, %v", got, err)
	}
}

// On a SQLite wiki a section's auto-save goes into its page.
func TestOnSQLiteASectionsAutoSaveWrites(t *testing.T) {
	text := "# Notes\n\n## One\n\nfirst\n\n## Two\n\nsecond\n"
	wk := pageReadsOnSQLite(t, map[string]string{"main/notes": text})
	sv := web(wk)
	start := strings.Index(text, "## Two")
	form := url.Values{"content": {"## Two\n\nchanged"}, "file_hash": {mdtext.ContentHash(text)},
		"start_char": {strconv.Itoa(start)}, "end_char": {strconv.Itoa(len(text))}}
	w := editSavesSQLitePost(sv, underPagesLock(sv, sv.apiSave), "alice", "/api/save/main/notes", "main/notes", form)
	if w.Code != http.StatusOK {
		t.Errorf("section's auto-save: %d %.300s", w.Code, w.Body.String())
	}
	if got, err := wk.Pages.PageText(nil, "main/notes"); err != nil || !strings.Contains(got, "changed") || !strings.Contains(got, "first") {
		t.Errorf("notes after the section's save: %q, %v", got, err)
	}
}

// On a SQLite wiki Done saves the page and shows it; a new page's Done
// makes it.
func TestOnSQLiteDoneSavesAndMakesPages(t *testing.T) {
	text := "# Notes\n\nKept words.\n"
	wk := pageReadsOnSQLite(t, map[string]string{"main/notes": text})
	sv := web(wk)
	mine := "# Notes\n\nDone words.\n"
	w := editSavesSQLitePost(sv, underPagesLock(sv, sv.savePage), "alice", "/edit/main/notes", "main/notes", url.Values{"content": {mine}, "file_hash": {mdtext.ContentHash(text)}})
	if w.Code != http.StatusFound || w.Header().Get("Location") != "/page/main/notes" {
		t.Errorf("Done: %d %q %.300s", w.Code, w.Header().Get("Location"), w.Body.String())
	}
	if got, err := wk.Pages.PageText(nil, "main/notes"); err != nil || got != mine {
		t.Errorf("notes after Done: %q, %v", got, err)
	}
	fresh := "# Fresh\n\nNew words.\n"
	w = editSavesSQLitePost(sv, underPagesLock(sv, sv.savePage), "alice", "/edit/main/fresh", "main/fresh", url.Values{"content": {fresh}, "new": {"1"}})
	if w.Code != http.StatusFound || w.Header().Get("Location") != "/page/main/fresh" {
		t.Errorf("a new page's Done: %d %q %.300s", w.Code, w.Header().Get("Location"), w.Body.String())
	}
	if got, err := wk.Pages.PageText(nil, "main/fresh"); err != nil || got != fresh {
		t.Errorf("fresh after Done: %q, %v", got, err)
	}
}

// On a SQLite wiki a save on leaving refused as a conflict keeps the
// text as its user's left draft (before: kept nowhere, the page having no
// file), offered on their next edit; a save of the page takes it away.
func TestOnSQLiteARefusedLeavingSaveKeepsItsDraft(t *testing.T) {
	text := "# Notes\n\nKept words.\n"
	wk := pageReadsOnSQLite(t, map[string]string{"main/notes": text})
	sv := web(wk)
	bobs := "# Notes\n\nBob's words.\n"
	editSavesSQLitePost(sv, underPagesLock(sv, sv.apiSave), "bob", "/api/save/main/notes", "main/notes", url.Values{"content": {bobs}, "file_hash": {mdtext.ContentHash(text)}})
	mine := "# Notes\n\nAlice's left words.\n"
	w := editSavesSQLitePost(sv, underPagesLock(sv, sv.apiSave), "alice", "/api/save/main/notes", "main/notes", url.Values{"content": {mine}, "file_hash": {"0000"}, "leaving": {"1"}})
	if w.Code != http.StatusConflict {
		t.Errorf("the leaving save: %d %.300s", w.Code, w.Body.String())
	}
	if d, ok := wk.Pages.DraftLeft("alice", "main/notes"); !ok || d.Content != mine {
		t.Fatalf("alice's left draft: %v %+v", ok, d)
	}
	w = editSavesSQLitePost(sv, underPagesLock(sv, sv.savePage), "alice", "/edit/main/notes", "main/notes", url.Values{"content": {mine}, "file_hash": {mdtext.ContentHash(bobs)}})
	if got, err := wk.Pages.PageText(nil, "main/notes"); w.Code != http.StatusFound || err != nil || got != mine {
		t.Errorf("alice's Done over bob's draft: %d, %q, %v", w.Code, got, err)
	}
	if _, ok := wk.Pages.DraftLeft("alice", "main/notes"); ok {
		t.Error("alice's draft still kept after her save")
	}
}

// editSavesKeptNowhere: alice's left drafts can't be written in wk (her
// drafts' folder a file).
func editSavesKeptNowhere(t *testing.T, wk *wiki.Wiki) {
	t.Helper()
	dir := wk.Pages.LeftDraftsDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "alice"), []byte("not a folder"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// A refused save whose draft can't be kept answers 500, on leaving and
// at a new page's Done, never the conflict (whose text would be offered
// on the next edit) nor 204 as if kept; the page as it was.
func TestARefusedSaveWhoseDraftCantBeKeptIsAnError(t *testing.T) {
	text := "# Notes\n\nKept words.\n"
	wk := editSavesOnSQLiteOrGit(t, map[string]string{"main/notes": text})
	sv := web(wk)
	editSavesKeptNowhere(t, wk)
	for what, form := range map[string]url.Values{
		"leaving":         {"content": {"# Notes\n\nmine\n"}, "file_hash": {"0000"}, "leaving": {"1"}},
		"keep_left":       {"content": {"# Notes\n\nmine\n"}, "file_hash": {mdtext.ContentHash(text)}, "keep_left": {"1"}},
		"a new page Done": {"content": {"# Notes\n\nmine\n"}, "new": {"1"}},
	} {
		h := sv.apiSave
		if what == "a new page Done" {
			h = sv.savePage
		}
		if w := editSavesSQLitePost(sv, underPagesLock(sv, h), "alice", "/api/save/main/notes", "main/notes", form); w.Code != http.StatusInternalServerError {
			t.Errorf("%s: %d %q", what, w.Code, w.Header().Get("Location"))
		}
	}
	if got, err := wk.Pages.PageText(nil, "main/notes"); err != nil || got != text {
		t.Errorf("notes after the refused saves: %q, %v", got, err)
	}
}

// A new page's save on leaving (new=1, no hash), sent while the editor's
// first auto-save, which made the page, was on its way, writes over that
// auto-save's text, its own user's: never a conflict on their own page
// (before: 409, the text kept as a left draft). Bob's page made meanwhile
// stays a conflict.
func TestANewPagesSaveAfterItsOwnFirstAutoSaveIsNoConflict(t *testing.T) {
	wk := editSavesOnSQLiteOrGit(t, nil)
	sv := web(wk)
	first := "# Fresh\n\nfirst\n"
	if w := editSavesSQLitePost(sv, underPagesLock(sv, sv.apiSave), "alice", "/api/save/main/fresh", "main/fresh", url.Values{"content": {first}, "new": {"1"}}); w.Code != http.StatusOK {
		t.Fatalf("the first auto-save: %d %.300s", w.Code, w.Body.String())
	}
	more := "# Fresh\n\nfirst and more\n"
	w := editSavesSQLitePost(sv, underPagesLock(sv, sv.apiSave), "alice", "/api/save/main/fresh", "main/fresh", url.Values{"content": {more}, "new": {"1"}, "leaving": {"1"}})
	if w.Code != http.StatusOK {
		t.Errorf("the pagehide save after it: %d %.300s", w.Code, w.Body.String())
	}
	if got, err := wk.Pages.PageText(nil, "main/fresh"); err != nil || got != more {
		t.Errorf("fresh: %q, %v", got, err)
	}
	if w := editSavesSQLitePost(sv, underPagesLock(sv, sv.apiSave), "bob", "/api/save/main/fresh", "main/fresh", url.Values{"content": {"# Fresh\n\nbob's\n"}, "new": {"1"}}); w.Code != http.StatusConflict {
		t.Errorf("bob's new page's save onto alice's: %d %.300s", w.Code, w.Body.String())
	}
}

// editSavesOnSQLiteOrGit: pageReadsOnSQLite in the build with the tag
// sqlitestore, else the same wiki on git (history, alice and bob): the
// test runs on both stores.
func editSavesOnSQLiteOrGit(t *testing.T, pages map[string]string) *wiki.Wiki {
	t.Helper()
	if pageReadsSQLiteUse != nil {
		return pageReadsOnSQLite(t, pages)
	}
	wk := wikitest.New(t, pages)
	storetest.GitOn(t, wk.Store)
	wikitest.WithUsers(t, wk, "alice", "bob")
	return wk
}
