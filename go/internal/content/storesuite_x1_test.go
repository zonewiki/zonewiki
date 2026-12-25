package content

import (
	"context"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
)

// The x1 piece's helpers for content's tests on either store (beside
// accesstest's): drafts, and the last versions read back.

// x1Draft: user's draft of the page rel (a page "# P"): on git the file
// written and its writer noted (NoteDraft), as a write that doesn't land
// yet does; on the SQLite store, which keeps its drafts' writers itself,
// a draft landed as user's.
func x1Draft(t *testing.T, cn *Content, rel, user string) {
	t.Helper()
	if !storetest.KeptWhole() {
		accesstest.WritePage(t, cn.Access, rel)
		cn.NoteDraft(filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)), user)
		return
	}
	accesstest.LandDraft(t, cn.Access, rel, user, "# P\n")
}

// x1Last: "author: subject" of the last version that changed the wiki
// rel (git log -1 --format=%an: %s in its store's repository on git; its
// store's history elsewhere).
func x1Last(t *testing.T, cn *Content, rel string) string {
	t.Helper()
	if !storetest.KeptWhole() {
		key, inner := r5StoreOf(t, cn, rel)
		return strings.TrimSpace(storetest.GitIn(t, cn.Store, key, "log", "-1", "--format=%an: %s", "--", inner).Stdout)
	}
	var got string
	err := cn.r5History().Log(context.Background(), storage.LogAsk{Rel: rel, Max: 1}, func(c storage.Change) bool {
		subject, _, _ := strings.Cut(c.Message, "\n")
		got = c.Author + ": " + subject
		return false
	})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// x1ReadAll: the bytes of rel in files.
func x1ReadAll(files storage.Files, rel string) ([]byte, error) {
	f, err := files.Open(context.Background(), rel)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(f)
}

// x1NothingAfter: the wiki's history holds nothing after head but hand
// edits (accesstest.LandByHand's versions, "By hand", on a store that makes
// one of each): on git, head is its last commit still.
func x1NothingAfter(t *testing.T, cn *Content, head string) bool {
	t.Helper()
	v := storage.Version(accesstest.Head(t, cn.Access))
	for string(v) != head {
		c, err := cn.r5History().Change(context.Background(), v)
		if err != nil {
			t.Fatal(err)
		}
		if !storetest.KeptWhole() || c.Message != "By hand" || len(c.Parents) == 0 {
			return false
		}
		v = c.Parents[0]
	}
	return true
}
