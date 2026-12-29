package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// twoRootsDoors: a wiki on two roots behind its doors: main/a and dev/b
// kept in the stores main and dev (Data/main, Data/dev
// where each space is a store, each its own repository), alice an admin in the
// group dev, bob in none; the whole handler, through which do sends a
// request as user. Skipped without git, or where the wiki is kept in
// another store.
type twoRootsDoors struct {
	t  *testing.T
	wk *wiki.Wiki
	h  http.Handler
}

func twoRootsDoorsWiki(t *testing.T) *twoRootsDoors {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk := wikitest.New(t, map[string]string{"main/a": "# A\n", "dev/b": "# B\n"})
	wikitest.OnStores(t, wk, "main", "dev")
	storetest.GitOn(t, wk.Store)
	wikitest.WithGroups(t, wk, nil, "alice:dev", "bob")
	wk.Store.Settings().Users["alice"].Role = people.RoleAdmin
	return &twoRootsDoors{t: t, wk: wk, h: web(wk).NewHandler()}
}

// do: one request through the whole handler, with user's session.
func (d *twoRootsDoors) do(user, method, target string, form url.Values) *httptest.ResponseRecorder {
	d.t.Helper()
	return gatesDo(d.t, d.h, method, "localhost", target, http.Header{"Cookie": {gateSession(d.t, d.wk, user).String()}}, form)
}

// git: git's output in the store key's repository.
func (d *twoRootsDoors) git(key string, args ...string) string {
	d.t.Helper()
	out, err := exec.Command("git", append([]string{"-C", filepath.Join(d.wk.Store.Cfg.Data, key)}, args...)...).Output()
	if err != nil {
		d.t.Fatalf("git %v in %s: %v", args, key, err)
	}
	return strings.TrimSpace(string(out))
}

// text: the page's file's text ("" none).
func (d *twoRootsDoors) text(rel string) string {
	b, _ := os.ReadFile(filepath.Join(d.wk.Store.Cfg.Data, filepath.FromSlash(rel)+".md"))
	return string(b)
}

// edit: rel saved with text by user (Done), answered 302.
func (d *twoRootsDoors) edit(user, rel, text string) {
	d.t.Helper()
	if w := d.do(user, "POST", "/api/save/"+rel, url.Values{"done": {"1"}, "content": {text}}); w.Code != http.StatusOK {
		d.t.Fatalf("edit of %s: %d %.300s", rel, w.Code, w.Body.String())
	}
}

// Through the doors on two roots: an edit of a page lands in its store's
// repository alone; its history lists it, its diff and its versions open
// by their bare hash; a restore of the first version lands in the same
// store; the other store's history is as it was.
func TestTwoRootsDoorsEditHistoryDiffRestore(t *testing.T) {
	t.Parallel()
	d := twoRootsDoorsWiki(t)
	first, mainHead := d.git("dev", "rev-parse", "HEAD"), d.git("main", "rev-parse", "HEAD")
	d.edit("alice", "dev/b", "# B\n\nsecond line\n")
	head := d.git("dev", "rev-parse", "HEAD")
	if head == first || d.git("main", "rev-parse", "HEAD") != mainHead || d.git("dev", "status", "--porcelain") != "" {
		t.Fatalf("the edit of dev/b: dev at %s (was %s), main moved %v", head, first, d.git("main", "rev-parse", "HEAD") != mainHead)
	}
	if w := d.do("alice", "GET", "/history/dev/b", nil); w.Code != 200 || !strings.Contains(w.Body.String(), "/diff/dev/b/"+head) {
		t.Errorf("history of dev/b: %d, no link to its newest version %s: %.500s", w.Code, head, w.Body.String())
	}
	if w := d.do("alice", "GET", "/diff/dev/b/"+head, nil); w.Code != 200 || !strings.Contains(w.Body.String(), "second line") {
		t.Errorf("diff of dev/b's edit: %d %.500s", w.Code, w.Body.String())
	}
	if w := d.do("alice", "GET", "/revision/dev/b/"+first[:7], nil); w.Code != 200 || strings.Contains(w.Body.String(), "second line") {
		t.Errorf("dev/b's first version: %d %.500s", w.Code, w.Body.String())
	}
	if w := d.do("alice", "GET", "/revision/dev/b/"+mainHead, nil); w.Code != http.StatusNotFound {
		t.Errorf("dev/b at main's version: %d; want an unknown version", w.Code)
	}
	if w := d.do("alice", "POST", "/restore/dev/b/"+first, nil); w.Code != http.StatusFound {
		t.Fatalf("restore of dev/b's first version: %d %.300s", w.Code, w.Body.String())
	}
	if d.text("dev/b") != "# B\n" || d.git("dev", "rev-parse", "HEAD") == head || d.git("main", "rev-parse", "HEAD") != mainHead {
		t.Errorf("after the restore: %q, main moved %v", d.text("dev/b"), d.git("main", "rev-parse", "HEAD") != mainHead)
	}
}

// Through the doors on two roots: a page deleted in dev is a commit of
// dev's, and Restore of that commit brings it back in dev; a rename
// inside main moves the page in main's repository, in one commit.
func TestTwoRootsDoorsDeleteRestoreDeletedRename(t *testing.T) {
	t.Parallel()
	d := twoRootsDoorsWiki(t)
	mainHead := d.git("main", "rev-parse", "HEAD")
	if w := d.do("alice", "POST", "/delete/dev/b", url.Values{}); w.Code != http.StatusFound || d.text("dev/b") != "" {
		t.Fatalf("delete of dev/b: %d %.300s", w.Code, w.Body.String())
	}
	gone := d.git("dev", "rev-parse", "HEAD")
	if d.git("main", "rev-parse", "HEAD") != mainHead || !strings.Contains(d.git("dev", "show", "--name-status", "--format=", gone), "b.md") {
		t.Fatalf("the deletion isn't dev's commit alone")
	}
	if w := d.do("alice", "POST", "/restore-deleted/dev/b/"+gone, nil); w.Code != http.StatusFound || d.text("dev/b") != "# B\n" {
		t.Fatalf("restore of deleted dev/b: %d %q %.300s", w.Code, d.text("dev/b"), w.Body.String())
	}
	devHead := d.git("dev", "rev-parse", "HEAD")
	if w := d.do("alice", "POST", "/rename/main/a", url.Values{"new_name": {"main/renamed"}}); w.Code != http.StatusFound {
		t.Fatalf("rename of main/a: %d %.300s", w.Code, w.Body.String())
	}
	if d.text("main/a") != "" || d.text("main/renamed") != "# A\n" {
		t.Errorf("after the rename: main/a %q, main/renamed %q", d.text("main/a"), d.text("main/renamed"))
	}
	if moved := d.git("main", "show", "--name-status", "--format=", "-M", "HEAD"); !strings.HasPrefix(moved, "R") ||
		d.git("main", "rev-list", "--count", mainHead+"..HEAD") != "1" || d.git("dev", "rev-parse", "HEAD") != devHead {
		t.Errorf("the rename in main: %q, dev moved %v", moved, d.git("dev", "rev-parse", "HEAD") != devHead)
	}
}

// Through the doors on two roots: Changes lists both stores' changes,
// each Undo naming its change with its store (<hash>@dev, <hash>@main);
// each undoes in its own store, and bob, who doesn't see dev, sees no
// row of dev's and can't undo it.
func TestTwoRootsDoorsChangesUndoInEachStore(t *testing.T) {
	t.Parallel()
	d := twoRootsDoorsWiki(t)
	d.edit("alice", "dev/b", "# B\n\nalice in dev\n")
	d.edit("alice", "main/a", "# A\n\nalice in main\n")
	devEdit, mainEdit := d.git("dev", "rev-parse", "HEAD")+"@dev", d.git("main", "rev-parse", "HEAD")+"@main"
	w := d.do("alice", "GET", "/changes", nil)
	for _, v := range []string{devEdit, mainEdit} {
		if !strings.Contains(w.Body.String(), `name="sha" value="`+v+`"`) {
			t.Errorf("Changes offers no Undo of %s: %d %.1500s", v, w.Code, w.Body.String())
		}
	}
	if w := d.do("bob", "GET", "/changes", nil); strings.Contains(w.Body.String(), "@dev") || strings.Contains(w.Body.String(), "alice in dev") {
		t.Errorf("bob's Changes shows dev's change: %.1500s", w.Body.String())
	}
	devHead := d.git("dev", "rev-parse", "HEAD")
	if w := d.do("bob", "POST", "/changes/undo", url.Values{"sha": {devEdit}}); w.Code == http.StatusSeeOther && strings.Contains(w.Header().Get("Location"), "undone=") {
		t.Errorf("bob undid dev's change: %q", w.Header().Get("Location"))
	}
	if now := d.git("dev", "rev-parse", "HEAD"); now != devHead || d.text("dev/b") != "# B\n\nalice in dev\n" || d.git("dev", "status", "--porcelain") != "" {
		t.Errorf("bob's undo wrote in dev: HEAD %s (was %s), dev/b %q", now, devHead, d.text("dev/b"))
	}
	for _, c := range []struct{ v, rel, want string }{{devEdit, "dev/b", "# B\n"}, {mainEdit, "main/a", "# A\n"}} {
		w := d.do("alice", "POST", "/changes/undo", url.Values{"sha": {c.v}})
		if w.Code != http.StatusSeeOther || !strings.Contains(w.Header().Get("Location"), "undone=") || d.text(c.rel) != c.want {
			t.Errorf("undo of %s: %d %q, %s holds %q", c.v, w.Code, w.Header().Get("Location"), c.rel, d.text(c.rel))
		}
	}
	if d.git("dev", "status", "--porcelain") != "" || d.git("main", "status", "--porcelain") != "" {
		t.Error("an undo left a store's files uncommitted")
	}
}

// On two roots a rename in main whose backlink is on a page of dev is no
// landing across stores: the move lands in main, and the link, in a place
// other than the page's, is re-pointed in a landing of its own in dev
// (pages' landTheirs, a landing per place), each store's commit its own.
func TestTwoRootsRenameRepointsALinkInTheOtherStore(t *testing.T) {
	t.Parallel()
	d := twoRootsDoorsWiki(t)
	text := "# B\n\nSee [[/main/a|A]].\n"
	wikitest.LandTexts(t, d.wk, "alice", "Set up", map[string]*string{"dev/b.md": &text})
	if w := d.do("alice", "POST", "/rename/main/a", url.Values{"new_name": {"main/c"}}); w.Code != http.StatusFound {
		t.Fatalf("rename of main/a: %d %.300s", w.Code, w.Body.String())
	}
	if d.text("main/c") != "# A\n" || d.text("dev/b") != "# B\n\nSee [[/main/c|A]].\n" {
		t.Errorf("after the rename: main/c %q, dev/b %q", d.text("main/c"), d.text("dev/b"))
	}
	for _, key := range []string{"main", "dev"} {
		if st := d.git(key, "status", "--porcelain"); st != "" {
			t.Errorf("%s left uncommitted: %q", key, st)
		}
	}
	if !strings.Contains(d.git("dev", "show", "--name-only", "--format=", "HEAD"), "b.md") {
		t.Error("dev's last commit doesn't re-point dev/b")
	}
}
