package web

// Changes offers no Undo of a part of a move across stores (a commit
// marked Zone-Move: content's undoable asks pages' UndoRefusal, which
// refuses it from the mark alone), while it still offers one of a
// plain change in the same stores.

import (
	"html"
	"net/http"
	"net/url"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"zonewiki/internal/branchlocktest"
	"zonewiki/internal/pages"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki/wikitest"
)

// changesNoUndoHead: the last commit of the store key's repository, as
// Changes names it in an Undo's form (<hash>@<key>).
func changesNoUndoHead(t *testing.T, d *linksDoors, key string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", filepath.Join(d.wk.Store.Cfg.Data, key), "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatalf("the head of %s: %v", key, err)
	}
	return strings.TrimSpace(string(out)) + "@" + key
}

// A page moved from dev to ops is a commit in each store; Changes lists
// both rows to alice without an Undo on either, and offers one for her
// edit of a page in ops made after.
func TestChangesNoUndoOnMoveRow(t *testing.T) {
	t.Parallel()
	d := linksDoorsWiki(t, map[string]string{"dev/c": "# C\n", "ops/o": "# O\n"})
	storetest.GitOn(t, d.wk.Store)
	if w := linksDoorsMoveConfirmed(d, "dev", "c", "ops"); w.Code != http.StatusFound || d.text("ops", "c") != "# C\n" {
		t.Fatalf("the move: %d, ops/c %q", w.Code, d.text("ops", "c"))
	}
	parts := []string{changesNoUndoHead(t, d, "dev"), changesNoUndoHead(t, d, "ops")}
	if w := d.do("alice", "POST", "/api/save/"+d.rel("ops", "o"), url.Values{"done": {"1"}, "content": {"# O\n\nedited\n"}}); w.Code != http.StatusOK {
		t.Fatalf("alice's edit of ops/o: %d %.300s", w.Code, w.Body.String())
	}
	edit := changesNoUndoHead(t, d, "ops")
	body := d.do("alice", "GET", "/changes", nil).Body.String()
	if !strings.Contains(body, `name="sha" value="`+edit+`"`) {
		t.Fatalf("Changes offers no Undo of the edit %s: %.1500s", edit, body)
	}
	for _, v := range parts {
		if strings.Contains(body, `name="sha" value="`+v+`"`) {
			t.Errorf("Changes offers an Undo of %s, a part of the move", v)
		}
	}
}

// Rename tag…, its first part not committed, stops there and goes to the new
// tag's view, which says that the others keep the old one and what to do; one
// refused as git ignores a file it puts is answered itself, the file named.
func TestTagRenameUncommittedAndInPartSaysBoth(t *testing.T) {
	t.Parallel()
	const embed = "# E\n\n[[tasks: tag=old]]\n"
	d := linksDoorsWiki(t, map[string]string{"dev/c": embed, "ops/o": embed})
	storetest.GitOn(t, d.wk.Store)
	for _, key := range []string{"dev", "ops"} {
		branchlocktest.Lock(t, filepath.Join(d.wk.Store.Cfg.Data, key))
	}
	w := d.do("alice", "POST", "/tasks/rename", url.Values{"tag": {"old"}, "new_name": {"new"}})
	to := w.Header().Get("Location")
	if w.Code != http.StatusFound || to != "/tasks?tag=new&renamed=uncommitted" {
		t.Fatalf("answers %d %q %q, want the new tag's view", w.Code, to, w.Body.String())
	}
	if body, want := d.do("alice", "GET", to, nil).Body.String(), html.EscapeString(pages.TagRenamedInPartSaid(storage.LeftUncommitted, false, 0)); !strings.Contains(body, want) {
		t.Errorf("the tag's view doesn't say %q", want)
	}
	d = linksDoorsWiki(t, map[string]string{"dev/c": embed, "ops/o": embed})
	ignoreAll := "*.md\n"
	wikitest.ByHand(t, d.wk, "ops/.gitignore", &ignoreAll) // before git takes the page there
	storetest.GitOn(t, d.wk.Store)
	w = d.do("alice", "POST", "/tasks/rename", url.Values{"tag": {"old"}, "new_name": {"new"}})
	if got := w.Body.String(); w.Code != http.StatusConflict || w.Header().Get("Location") != "" || !strings.Contains(got, "a .gitignore names “ops/o.md”") {
		t.Errorf("ignored: answers %d %q %q, want a refusal that names the page", w.Code, w.Header().Get("Location"), got)
	}
}
