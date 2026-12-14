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
// history (git's log of HEAD~1), its subject: x2Log's second line.
func x2Before(t *testing.T, cn *Content) string {
	t.Helper()
	lines := strings.Split(x2Log(t, cn), "\n")
	if len(lines) < 2 || lines[1] == "" {
		t.Fatal("no version before the last")
	}
	_, subject, _ := strings.Cut(lines[1], " ")
	return subject
}

// x2Under: the rels the wiki's store holds under any of the folders (each
// ending in "/"); none on git, whose files a test looks for on disk. A
// listing that fails fails the test, never "none there".
func x2Under(t *testing.T, cn *Content, folders ...string) []string {
	t.Helper()
	if store.OpenStore == nil {
		return nil
	}
	var got []string
	err := cn.FileStore().Entries(context.Background(), storage.Whole(), func(e storage.Entry) bool {
		for _, f := range folders {
			if strings.HasPrefix(e.Rel, f) {
				got = append(got, e.Rel)
			}
		}
		return true
	})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// x2Log: the wiki's history as git log --format="%an %s" gives it, newest
// first, each version's author and subject on a line of its own, followed
// back by first parents from the last.
func x2Log(t *testing.T, cn *Content) string {
	t.Helper()
	if store.OpenStore == nil {
		return cn.RunGit("log", "--format=%an %s").Stdout
	}
	var out strings.Builder
	for v := storage.Version(storeHead(t, cn)); v != ""; {
		c, err := cn.HistoryStore().Change(context.Background(), v)
		if err != nil {
			t.Fatal(err)
		}
		subject, _, _ := strings.Cut(c.Message, "\n")
		out.WriteString(c.Author + " " + subject + "\n")
		v = ""
		if len(c.Parents) > 0 {
			v = c.Parents[0]
		}
	}
	return out.String()
}

// x2OffDisk: the files at rels, which a test wrote on disk and took into
// the store (storeMirror), taken off the disk where the store isn't git's:
// that store's wiki has no files there.
func x2OffDisk(t *testing.T, cn *Content, rels ...string) {
	t.Helper()
	if store.OpenStore == nil {
		return
	}
	for _, rel := range rels {
		if err := os.Remove(filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))); err != nil {
			t.Fatal(err)
		}
	}
}
