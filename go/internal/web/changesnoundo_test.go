package web

// Changes offers no Undo of a part of a move across stores (a commit
// marked Zone-Move: content's undoable asks pages' UndoRefusal, which
// refuses it from the mark alone), while it still offers one of a
// plain change in the same stores.

import (
	"net/http"
	"net/url"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"zonewiki/internal/branchlocktest"
	"zonewiki/internal/pages"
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
	if w := d.do("alice", "POST", "/edit/"+d.rel("ops", "o"), url.Values{"content": {"# O\n\nedited\n"}}); w.Code != http.StatusFound {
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

// Rename tag…, its first part not committed and its second waiting for the
// next start, is answered as neither whole nor in the history.
func TestTagRenameUncommittedAndInPartSaysBoth(t *testing.T) {
	t.Parallel()
	const embed = "# E\n\n[[tasks: tag=old]]\n"
	d := linksDoorsWiki(t, map[string]string{"dev/c": embed, "ops/o": embed})
	storetest.GitOn(t, d.wk.Store)
	for _, key := range []string{"dev", "ops"} {
		branchlocktest.Lock(t, filepath.Join(d.wk.Store.Cfg.Data, key))
	}
	wikitest.FailSequencePart(d.wk, "ops/o.md")
	w := d.do("alice", "POST", "/tasks/rename", url.Values{"tag": {"old"}, "new_name": {"new"}})
	want := savedInPart + " " + pages.TagRenamedInPartSaid("later", false, 0) + "."
	if got := strings.TrimSpace(w.Body.String()); w.Code != http.StatusInternalServerError || got != want {
		t.Errorf("answers %d %q %q, want 500 %q", w.Code, w.Header().Get("Location"), got, want)
	}
}
