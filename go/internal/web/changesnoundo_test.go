package web

// Changes offers no Undo of a part of a move across stores (a commit
// marked Zone-Move: content's undoable asks pages' UndoRefusal, which
// refuses it from the mark alone), while it still offers one of a
// plain change in the same stores.

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"zonewiki/internal/branchlocktest"
	"zonewiki/internal/history"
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
// words of both; in sharing mode without the names of what was undone.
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
	r, shown := httptest.NewRequest("POST", "/changes/undo", nil), httptest.NewRecorder()
	r.AddCookie(&http.Cookie{Name: sharingCookie, Value: "1"})
	for rest, want := range map[history.UndoRest]string{
		history.UndoRestUnfinished: "Its part in another space isn't finished yet: Zonewiki finishes it at its next start.",
		history.UndoRestLeft:       "A change in another space was left as it was, as a file there changed meanwhile.",
	} {
		shown.Body.Reset()
		undoFailed(shown, r, &history.Undone{Back: []string{"dev/c"}, Left: []string{"ops/o"}, Rest: rest}, storage.ErrNotCommitted)
		if got := strings.TrimSpace(shown.Body.String()); got != savedNotCommitted+" "+want {
			t.Errorf("on a shared screen: %q, want %q and no name", got, want)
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
	want := savedNotCommitted + " " + pages.TagRenamedInPartSaid("later", false, 0) + "."
	if got := strings.TrimSpace(w.Body.String()); w.Code != http.StatusInternalServerError || got != want {
		t.Errorf("answers %d %q %q, want 500 %q", w.Code, w.Header().Get("Location"), got, want)
	}
}
