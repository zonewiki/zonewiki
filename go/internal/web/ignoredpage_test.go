package web

import (
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/asker"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// ignoredPageWiki: draftNoteWiki with main/kept in git and main/hidden on
// disk alone, the main space's .gitignore hiding every page since.
func ignoredPageWiki(t *testing.T) (*wiki.Wiki, *Server) {
	t.Helper()
	wk, sv := draftNoteWiki(t, map[string]string{"main/kept": "# Kept\n"})
	if err := os.WriteFile(filepath.Join(wk.Store.Cfg.Data, "main", ".gitignore"), []byte("*.md\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	wikitest.WritePageNow(t, wk, "main/hidden", "# Hidden\n")
	return wk, sv
}

// ignoredPageHistory: the History page of slug, as alice reads it.
func ignoredPageHistory(t *testing.T, sv *Server, slug string) string {
	t.Helper()
	r := withUser(httptest.NewRequest("GET", "/history/"+slug, nil), "alice")
	r.SetPathValue("slug", slug)
	w := httptest.NewRecorder()
	sv.historyView(w, r)
	if w.Code != http.StatusOK {
		t.Fatalf("the history of %s: %d", slug, w.Code)
	}
	return html.UnescapeString(w.Body.String())
}

// A page git ignores says so on its own view, to who could commit it, and
// on its History, which promises no versions; one git tracks beside it
// says nothing. Where git fails, the History says that it isn't known.
func TestAPageGitIgnoresSaysThatNoVersionsAreKept(t *testing.T) {
	_, sv := ignoredPageWiki(t)
	row := func(user, slug string) fileRowView {
		return draftNoteRow(sv, &shared.Req{User: asker.Asker{Name: user}}, slug, true)
	}
	hidden := row("alice", "main/hidden")
	if hidden.Ignored != ignoredSaid || hidden.Commit != nil || hidden.Changed == nil {
		t.Errorf("an ignored page's row: %+v", hidden)
	}
	if shown := html.UnescapeString(string(macro("page_changed", hidden))); !strings.Contains(shown, ignoredSaid) || strings.Contains(shown, "uncommitted") {
		t.Errorf("an ignored page's row: %s", shown)
	}
	if kept := row("alice", "main/kept"); kept.Ignored != "" || kept.Changed == nil {
		t.Errorf("a tracked page's row: %+v", kept)
	}
	if got := ignoredPageHistory(t, sv, "main/hidden"); !strings.Contains(got, ignoredSaid) || strings.Contains(got, "recorded from this point") {
		t.Errorf("an ignored page's history: %s", got)
	}
	if got := ignoredPageHistory(t, sv, "main/kept"); strings.Contains(got, "ignores") {
		t.Errorf("a tracked page's history: %s", got)
	}
	wikitest.FailingGit(t, "status")
	if got := ignoredPageHistory(t, sv, "main/hidden"); !strings.Contains(got, "couldn't be read") || strings.Contains(got, "recorded from this point") {
		t.Errorf("git failing: %s", got)
	}
}

// Commit of a page git ignores is refused with that, of any other page
// that is as committed as before; git failing claims neither.
func TestCommitOfAFileGitIgnoresSaysSo(t *testing.T) {
	t.Parallel()
	wk, sv := ignoredPageWiki(t)
	commit := func(rel string) (int, string) {
		r := withUser(httptest.NewRequest("POST", "/api/commit-file", strings.NewReader(`{"filepath": "`+rel+`"}`)), "alice")
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		underPagesLock(sv, sv.apiCommitFile)(w, r)
		return w.Code, w.Body.String()
	}
	for rel, want := range map[string]string{
		"main/hidden.md":        "git ignores this file",
		"main/kept.md":          "File is not uncommitted",
		"../main/hidden.md":     "File is not uncommitted",
		"~/bob/home/hidden.md":  "File is not uncommitted",
		"main/.git/config":      "File is not uncommitted",
		"main/no-such-page.md":  "File is not uncommitted",
		"main/no-such-file.bin": "File is not uncommitted",
	} {
		if code, body := commit(rel); code != http.StatusBadRequest || !strings.Contains(body, want) {
			t.Errorf("%s: %d %s, want %q", rel, code, body, want)
		}
	}
	if r := storetest.GitIn(t, wk.Store, "main", "update-index", "--assume-unchanged", "kept.md"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	wikitest.WritePageNow(t, wk, "main/kept", "# Changed\n")
	if code, body := commit("main/kept.md"); code != http.StatusInternalServerError || !strings.Contains(body, "git was told not to look at kept.md") {
		t.Errorf("a page git was told not to look at: %d %s", code, body)
	}
}

// Who may only read a page isn't told that git ignores it by a commit
// they couldn't make: the answer is that of any file, there or not.
func TestCommitOfAFileGitIgnoresTellsAReaderNothing(t *testing.T) {
	t.Parallel()
	wk, sv := ignoredPageWiki(t)
	wk.Store.Settings().Users["vera"] = &people.User{Name: "vera", Role: "viewer"}
	for _, rel := range []string{"main/hidden.md", "main/no-such-page.md"} {
		r := withUser(httptest.NewRequest("POST", "/api/commit-file", strings.NewReader(`{"filepath": "`+rel+`"}`)), "vera")
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		underPagesLock(sv, sv.apiCommitFile)(w, r)
		if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "File is not uncommitted") {
			t.Errorf("%s: %d %s", rel, w.Code, w.Body)
		}
	}
}

// Delete…, on the page and in its editor, promises a way back only where
// there is one: not for a page git ignores, nor where git couldn't say.
func TestDeleteOfAPageGitIgnoresPromisesNoRestore(t *testing.T) {
	_, sv := ignoredPageWiki(t)
	const promise, gone, unknown = "It can be restored from history", "can’t be restored: git ignores this page", "Whether it can be restored couldn’t be read"
	check := func(slug, want string) {
		t.Helper()
		for at, view := range map[string]http.HandlerFunc{"/page/": sv.viewPage, "/edit/": sv.editPage} {
			r := withUser(httptest.NewRequest("GET", at+slug, nil), "alice")
			r.SetPathValue("slug", slug)
			w := httptest.NewRecorder()
			view(w, r)
			_, dialog, _ := strings.Cut(html.UnescapeString(w.Body.String()), `<dialog id="page-delete-dialog"`)
			dialog, _, _ = strings.Cut(dialog, "</dialog>")
			for _, said := range []string{promise, gone, unknown} {
				if strings.Contains(dialog, said) != (said == want) {
					t.Errorf("%s%s, %d: %q; want %q", at, slug, w.Code, dialog, want)
				}
			}
		}
	}
	check("main/kept", promise)
	check("main/hidden", gone)
	wikitest.WritePageNow(t, sv.wk, "main/hidden", "# Hidden\n\nand changed\n") // nothing kept of it
	wikitest.FailingGit(t, "status")
	check("main/hidden", unknown)
}

// Restore this version says that the text there now is lost, not that it
// stays in the history, of a page git ignores since it was committed.
func TestRestoreOverATextGitIgnoresPromisesNoVersionOfIt(t *testing.T) {
	t.Parallel()
	wk, sv := ignoredPageWiki(t)
	sha := wikitest.HeadSHA(t, wk, "main")
	question := func() string {
		r := withUser(httptest.NewRequest("GET", "/revision/main/kept/"+sha, nil), "alice")
		r.SetPathValue("rest", "main/kept/"+sha)
		w := httptest.NewRecorder()
		sv.revisionView(w, r)
		_, asks, _ := strings.Cut(html.UnescapeString(w.Body.String()), `data-confirm="`)
		asks, _, _ = strings.Cut(asks, `">`)
		return asks
	}
	wikitest.WritePageNow(t, wk, "main/kept", "# Kept\n\nand changed\n")
	if got := question(); !strings.Contains(got, "stays in its history") {
		t.Errorf("a tracked page: %q", got)
	}
	storetest.GitIn(t, wk.Store, "main", "rm", "-q", "--cached", "kept.md")
	if got := question(); !strings.Contains(got, ignoredSaid) || strings.Contains(got, "stays in its history") {
		t.Errorf("an ignored page: %q", got)
	}
}

// Delete… of the wiki's guide promises its history to who sees it, not to
// an admin outside the main space.
func TestDeleteOfTheGuideOutsideMainPromisesNoRestoreOfOnesOwn(t *testing.T) {
	t.Parallel()
	wk, sv := draftNoteWiki(t, map[string]string{"main/wiki-guide": "# Guide\n"})
	main := filepath.Join(store.StateDirIn(wk.Store.Cfg.Data), people.SpaceFilesDir, place.MainSpaceFile)
	if err := os.WriteFile(main, []byte("members = alice:owns\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	wikitest.WithGroups(t, wk, nil, "alice:zeta", "bob:dev") // the file taken up
	for _, name := range []string{"alice", "bob"} {
		wk.Store.Settings().Users[name].Role = people.RoleAdmin
	}
	for who, want := range map[string]string{"alice": "It can be restored from history.", "bob": "It can be restored from history only by who is in the main space."} {
		for at, view := range map[string]http.HandlerFunc{"/page/": sv.viewPage, "/edit/": sv.editPage} {
			r := withUser(httptest.NewRequest("GET", at+"main/wiki-guide", nil), who)
			r.SetPathValue("slug", "main/wiki-guide")
			w := httptest.NewRecorder()
			view(w, r)
			_, dialog, _ := strings.Cut(html.UnescapeString(w.Body.String()), `<dialog id="page-delete-dialog"`)
			if dialog, _, _ = strings.Cut(dialog, "</dialog>"); !strings.Contains(dialog, want) {
				t.Errorf("%s at %s, %d: %q; want %q", who, at, w.Code, dialog, want)
			}
		}
	}
}

// A rename, a delete, Keep mine and an undo refused for a page git was told not to look
// at answer that themselves, a conflict, with the page and that nothing was
// changed: a dialog couldn't tell it again from the names typed.
func TestAMarkedPagesRefusalSaysSo(t *testing.T) {
	t.Parallel()
	wk, sv := ignoredPageWiki(t)
	wikitest.WritePageNow(t, wk, "main/kept", "# Changed\n")
	storetest.Commit(t, wk.Store, "alice", "Change it", filepath.Join(wk.Store.Cfg.Data, "main/kept.md"))
	if r := storetest.GitIn(t, wk.Store, "main", "update-index", "--assume-unchanged", "kept.md"); r.Code != 0 {
		t.Fatal(r.Stderr)
	}
	wikitest.WritePageNow(t, wk, "main/kept", "# In no version\n")
	for name, w := range map[string]*httptest.ResponseRecorder{
		"rename":    postForm(underPagesLock(sv, sv.renamePage), "alice", "/rename/main/kept", "main/kept", url.Values{"new_name": {"main/other"}}),
		"delete":    postForm(underPagesLock(sv, sv.deletePage), "alice", "/delete/main/kept", "main/kept", url.Values{}),
		"keep mine": postForm(underPagesLock(sv, sv.apiSave), "alice", "/api/save/main/kept", "main/kept", url.Values{"content": {"# Mine\n"}, "overwrite": {"1"}}),
		"undo":      postForm(underPagesLock(sv, sv.undoChangesRoute), "alice", "/changes/undo", "main/kept", url.Values{"sha": {storetest.HeadSHA(t, wk.Store, "main") + "@main"}}),
	} {
		if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "Nothing was changed: git was told not to look at “main/kept.md”") {
			t.Errorf("%s: %d %s %s", name, w.Code, w.Header().Get("Location"), w.Body)
		}
	}
}
