package web

import (
	"net/http/httptest"
	"net/url"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

const linkSharedNotes = "# Notes\n\nSee [[Idea]].\n"

// linkSharedLog: the commits of the space key, their messages, authors and
// files.
func linkSharedLog(t *testing.T, wk *wiki.Wiki, key string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", filepath.Join(wk.Store.Cfg.Data, key), "log", "--format=%x00%an%n%B", "--name-only").Output()
	if err != nil {
		t.Fatalf("git log of %s: %v", key, err)
	}
	return string(out)
}

// The save that makes the shared page instead of one in the linking page's
// space points the link at it, in that space's history alone; a save of a
// page there already, and one by who may not change the linking page,
// leaves the link, and is made all the same. Main's history names nothing
// of the space.
func TestSharedInsteadTheSaveThatMakesThePagePointsTheLink(t *testing.T) {
	t.Parallel()
	if suiteOnSQLite {
		t.Skip("the wiki kept in another store")
	}
	for name, c := range map[string]struct {
		who     string
		there   bool
		notes   string
		commits int
	}{
		"made":                       {"alice", false, "# Notes\n\nSee [[/main/idea|Idea]].\n", 1},
		"there already":              {"alice", true, linkSharedNotes, 0},
		"no right to change the one": {"carol", false, linkSharedNotes, 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			files := map[string]string{"dev/notes": linkSharedNotes, "main/x": "# X\n"}
			if c.there {
				files["main/idea"] = "# Old\n"
			}
			wk := wikitest.New(t, files)
			wikitest.WithGroups(t, wk, nil, "alice:dev", "carol")
			gitDoorSpaceFile(t, wk, "dev", "members = alice:owns, carol:reads\n")
			storetest.GitOn(t, wk.Store)
			dev := strings.Count(linkSharedLog(t, wk, "dev"), "\x00")
			form := url.Values{"content": {"# Idea\n\nNew.\n"}, "link_on": {"dev/notes"}, "link_slug": {"dev/idea"}}
			r := httptest.NewRequest("POST", "/edit/main/idea", strings.NewReader(form.Encode()))
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
			r.SetPathValue("slug", "main/idea")
			w := httptest.NewRecorder()
			sv := web(wk)
			underPagesLock(sv, sv.savePage)(w, withAsker(r, access.AsUser(c.who), ""))
			if text := suiteStoreText(t, wk, filepath.Join(wk.Store.Cfg.Data, "main", "idea.md")); text != "# Idea\n\nNew.\n" {
				t.Errorf("the page isn't made: %d, %q", w.Code, text)
			}
			if text := suiteStoreText(t, wk, filepath.Join(wk.Store.Cfg.Data, "dev", "notes.md")); text != c.notes {
				t.Errorf("dev/notes: %q, want %q", text, c.notes)
			}
			if got := strings.Count(linkSharedLog(t, wk, "dev"), "\x00") - dev; got != c.commits {
				t.Errorf("dev: %d new commits, want %d", got, c.commits)
			}
			mainLog := linkSharedLog(t, wk, "main")
			if !strings.Contains(mainLog, "idea.md") || strings.Contains(mainLog, "dev") || strings.Contains(mainLog, "notes") {
				t.Errorf("main's history: %q; want the page made, nothing of dev", mainLog)
			}
		})
	}
}

// The editor's auto-save that makes the shared page points the link too,
// as Done does.
func TestSharedInsteadTheAutoSavePointsTheLinkOnSQLiteToo(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, map[string]string{"dev/notes": linkSharedNotes, "main/x": "# X\n"})
	wikitest.WithGroups(t, wk, nil, "alice:dev")
	form := url.Values{"content": {"# Idea\n"}, "link_on": {"dev/notes"}, "link_slug": {"dev/idea"}}
	r := httptest.NewRequest("POST", "/api/save/main/idea", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.SetPathValue("slug", "main/idea")
	w, sv := httptest.NewRecorder(), web(wk)
	underPagesLock(sv, sv.apiSave)(w, withAsker(r, access.AsUser("alice"), ""))
	text, err := wk.Pages.PageText(nil, "dev/notes")
	if w.Code != 200 || err != nil || !strings.Contains(text, "[[/main/idea|Idea]]") {
		t.Errorf("%d %.200s; dev/notes: %q, %v", w.Code, w.Body, text, err)
	}
}
