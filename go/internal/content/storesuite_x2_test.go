package content

import (
	"context"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// x2Older: the page file rel made older than the pages at newer, as a
// list by last edit orders them: on git its mtime set to at; on a store
// that keeps the time of a version, each of newer landed again by hand
// after it (a newline added, so it is a change).
func x2Older(t *testing.T, cn *Content, rel string, at time.Time, newer ...string) {
	t.Helper()
	if store.OpenStore == nil {
		if err := os.Chtimes(filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)), at, at); err != nil {
			t.Fatal(err)
		}
		return
	}
	for _, n := range newer {
		text, ok := storeRead(cn, n)
		if !ok {
			t.Fatalf("%s can't be read", n)
		}
		storeByHand(t, cn, n, storeText(text+"\n"))
	}
}

// x2Glob: the files of the wiki that match pattern (absolute, as
// filepath.Glob takes it), sorted as Glob sorts them: on git Glob's
// answer; on another store the rels its files hold that match.
func x2Glob(t *testing.T, cn *Content, pattern string) []string {
	t.Helper()
	if store.OpenStore == nil {
		got, err := filepath.Glob(pattern)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	rel := storeRel(cn, pattern)
	var got []string
	err := cn.FileStore().Entries(context.Background(), storage.Whole(), func(e storage.Entry) bool {
		if ok, _ := path.Match(rel, e.Rel); ok {
			got = append(got, filepath.Join(cn.Cfg.Data, filepath.FromSlash(e.Rel)))
		}
		return true
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(got)
	return got
}

// x2Before: the message of the version before the last in the wiki's
// history (git's log of HEAD~1).
func x2Before(t *testing.T, cn *Content) string {
	t.Helper()
	ctx := context.Background()
	last, err := cn.HistoryStore().Change(ctx, storage.Version(storeHead(t, cn)))
	if err != nil || len(last.Parents) == 0 {
		t.Fatalf("the last version: %v, %d parents", err, len(last.Parents))
	}
	c, err := cn.HistoryStore().Change(ctx, last.Parents[0])
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(c.Message)
}
