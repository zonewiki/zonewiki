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

	"zonewiki/internal/place"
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
	d := linksDoorsWiki(t, place.SpaceStores, map[string]string{"dev/c": "# C\n", "ops/o": "# O\n"})
	d.wk.Store.Cfg.Caps.History = true
	if err := d.wk.Store.GitSetup(); err != nil {
		t.Fatal(err)
	}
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
