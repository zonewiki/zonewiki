package content

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// The x1 piece's helpers for content's tests on either store (beside
// storesuite_test.go's): drafts, and the last versions read back.

// x1Draft: user's draft of the page rel (a page "# P"): on git the file
// written and its writer noted (NoteDraft), as a write that doesn't land
// yet does; on the SQLite store, which keeps its drafts' writers itself,
// a draft landed as user's.
func x1Draft(t *testing.T, cn *Content, rel, user string) {
	t.Helper()
	if store.OpenStore == nil {
		writeTestPage(t, cn, rel)
		cn.NoteDraft(filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)), user)
		return
	}
	text := "# P\n"
	cn.PageStore()
	if _, err := cn.Land(store.Landing{User: user, Message: "Save " + rel, Draft: true, Writes: []storage.Write{{Rel: rel, Text: &text}}}); err != nil {
		t.Fatal(err)
	}
}

// x1Last: "author: subject" of the last version that changed rel (git
// log -1 --format=%an: %s on git; the store's history elsewhere).
func x1Last(t *testing.T, cn *Content, rel string) string {
	t.Helper()
	if store.OpenStore == nil {
		return strings.TrimSpace(cn.RunGit("log", "-1", "--format=%an: %s", "--", rel).Stdout)
	}
	var got string
	err := cn.HistoryStore().Log(context.Background(), storage.LogAsk{Rel: rel, Max: 1}, func(c storage.Change) bool {
		subject, _, _ := strings.Cut(c.Message, "\n")
		got = c.Author + ": " + subject
		return false
	})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// x1HeadCommit: the last version's author and subject, a line each, then
// its Task: trailers' values (catchUpCommit of HEAD on git).
func x1HeadCommit(t *testing.T, cn *Content) string {
	t.Helper()
	if store.OpenStore == nil {
		return catchUpCommit(cn, "HEAD")
	}
	c, err := cn.HistoryStore().Change(context.Background(), storage.Version(storeHead(t, cn)))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(c.Message), "\n")
	out := []string{c.Author, lines[0]}
	for _, l := range lines[1:] {
		if v, ok := strings.CutPrefix(l, "Task: "); ok {
			out = append(out, v)
		}
	}
	return strings.Join(out, "\n")
}
