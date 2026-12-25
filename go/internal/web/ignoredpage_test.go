package web

import (
	"html"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/asker"
	"zonewiki/internal/shared"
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
	_, sv := ignoredPageWiki(t)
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
}
