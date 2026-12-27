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

// An undo whose first part isn't committed and whose second waits for the
// next start is answered as neither whole nor in the history, in the fixed
// words of both.
func TestChangesUndoUncommittedAndInPartSaysBoth(t *testing.T) {
	t.Parallel()
	d := linksDoorsWiki(t, map[string]string{"dev/c": "# C\n", "ops/o": "# O\n"})
	storetest.GitOn(t, d.wk.Store)
	form := url.Values{}
	for _, at := range []string{"dev/c", "ops/o"} {
		key, inner, _ := strings.Cut(at, "/")
		if w := d.do("alice", "POST", "/edit/"+d.rel(key, inner), url.Values{"content": {"# By alice\n"}}); w.Code != http.StatusFound {
			t.Fatalf("alice's edit of %s: %d %.300s", at, w.Code, w.Body.String())
		}
		form.Add("sha", changesNoUndoHead(t, d, key))
	}
	branchlocktest.Lock(t, filepath.Join(d.wk.Store.Cfg.Data, "dev"))
	wikitest.FailSequencePart(d.wk, "ops/o.md")
	w := d.do("alice", "POST", "/changes/undo", form)
	got := w.Body.String()
	if w.Code != http.StatusInternalServerError || !strings.HasPrefix(got, savedNotCommitted+" Undone: ") || !strings.Contains(got, "isn't finished yet") {
		t.Errorf("answers %d %q %q, want 500, not committed and unfinished", w.Code, w.Header().Get("Location"), got)
	}
}
