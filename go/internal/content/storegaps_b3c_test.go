package content

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
)

// Content's tests can't import wikitest (it imports wiki, which imports
// content): its helpers of B6.8b3, for content, are these.

// b3cOnDiskOnly: the test skipped where the wiki is kept in a store other
// than git's (store.OpenStore), since what it looks at only a disk or git
// has (why); wikitest.OnDiskOnly's way.
func b3cOnDiskOnly(t testing.TB, why string) {
	t.Helper()
	if store.OpenStore != nil {
		t.Skip("only a wiki kept as files on disk has it: " + why)
	}
}

// b3cNotYet: the test skipped where the wiki is kept in a store other
// than git's, since Zonewiki doesn't yet do there what it checks (why:
// the gap, and who owes it); wikitest.NotYetOnSQLite's way.
func b3cNotYet(t testing.TB, why string) {
	t.Helper()
	if store.OpenStore != nil {
		t.Skip("not yet on this store: " + why)
	}
}

// b3cLand: texts (rel to text; nil removes) landed as user's version with
// message through the wiki's store, whichever keeps it; wikitest.LandTexts'
// way, in place of files written on disk and committed by path.
func b3cLand(t testing.TB, cn *Content, user, message string, texts map[string]*string) string {
	t.Helper()
	rels := make([]string, 0, len(texts))
	for rel := range texts {
		rels = append(rels, rel)
	}
	slices.Sort(rels)
	writes := make([]storage.Write, 0, len(rels))
	for _, rel := range rels {
		writes = append(writes, storage.Write{Rel: rel, Text: texts[rel]})
	}
	cn.PageStore()
	sha, err := cn.Land(store.Landing{User: user, Message: message, Writes: writes})
	if err != nil {
		t.Fatal(err)
	}
	return sha
}

// b3cRead: the text at rel as the wiki's store holds it (a page's
// through its pages, a file's through its files); false where it can't
// be read.
func b3cRead(t testing.TB, cn *Content, rel string) (string, bool) {
	t.Helper()
	ctx := context.Background()
	if slug, ok := strings.CutSuffix(rel, ".md"); ok {
		text, _, err := cn.PageStore().Read(ctx, slug)
		return text, err == nil
	}
	f, err := cn.FileStore().Open(ctx, rel)
	if err != nil {
		return "", false
	}
	defer f.Close()
	b, err := io.ReadAll(f)
	return string(b), err == nil
}

// b3cHead: the version the wiki's history holds last.
func b3cHead(t testing.TB, cn *Content) string {
	t.Helper()
	v, err := cn.HistoryStore().Head(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return string(v)
}

// b3cText: a pointer to text, for b3cLand.
func b3cText(text string) *string { return &text }

// b3cFileOf: the text of the file at path, in the wiki's folder, as the
// wiki's store holds it ("" where it can't be read).
func b3cFileOf(t testing.TB, cn *Content, path string) string {
	t.Helper()
	rel, err := filepath.Rel(cn.Cfg.Data, path)
	if err != nil {
		t.Fatal(err)
	}
	text, _ := b3cRead(t, cn, filepath.ToSlash(rel))
	return text
}

// b3cByHandAt: text put at path, in the wiki's folder, as a hand does it
// (foldersByHand).
func b3cByHandAt(t *testing.T, cn *Content, path, text string) {
	t.Helper()
	rel, err := filepath.Rel(cn.Cfg.Data, path)
	if err != nil {
		t.Fatal(err)
	}
	foldersByHand(t, cn, filepath.ToSlash(rel), text)
}

// b3cOneAfter: the wiki's history holds one version after head, as its
// last: its parent is head.
func b3cOneAfter(t testing.TB, cn *Content, head string) bool {
	t.Helper()
	c, err := cn.HistoryStore().Change(context.Background(), storage.Version(b3cHead(t, cn)))
	if err != nil {
		t.Fatal(err)
	}
	return len(c.Parents) == 1 && string(c.Parents[0]) == head
}

// b3cHeadFiles: the rels the last version of the wiki's history changed,
// sorted.
func b3cHeadFiles(t testing.TB, cn *Content) []string {
	t.Helper()
	c, err := cn.HistoryStore().Change(context.Background(), storage.Version(b3cHead(t, cn)))
	if err != nil {
		t.Fatal(err)
	}
	var rels []string
	for _, f := range c.Files {
		rels = append(rels, f.Rel)
	}
	slices.Sort(rels)
	return rels
}

// b3cHas: the wiki's store holds a file at path, in the wiki's folder.
func b3cHas(t testing.TB, cn *Content, path string) bool {
	t.Helper()
	rel, err := filepath.Rel(cn.Cfg.Data, path)
	if err != nil {
		t.Fatal(err)
	}
	_, ok := b3cRead(t, cn, filepath.ToSlash(rel))
	return ok
}

// b3cByHand: text put at rel (nil: removed) as a hand does it, outside
// Zonewiki: wikitest.ByHand's way (foldersByHand, which only writes).
func b3cByHand(t *testing.T, cn *Content, rel string, text *string) {
	t.Helper()
	if text != nil {
		foldersByHand(t, cn, rel, *text)
		return
	}
	if store.OpenStore == nil {
		if err := os.Remove(filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))); err != nil {
			t.Fatal(err)
		}
		return
	}
	all := func(string) bool { return true }
	s, err := store.OpenStore.Open(filepath.Join(cn.Cfg.Data, store.DBName), storage.NameRules{Page: all, File: all}, false)
	if err != nil {
		t.Fatal(err)
	}
	defer s.(io.Closer).Close()
	if _, err := s.Land(context.Background(), storage.Landing{Message: "By hand", Writes: []storage.Write{{Rel: rel}}}); err != nil {
		t.Fatal(err)
	}
}

// b3cTasksByHand: tasks put in the task file at path, in the wiki's
// folder, as a hand does it (b3cByHandAt).
func b3cTasksByHand(t *testing.T, cn *Content, path string, tasks ...*access.Task) {
	t.Helper()
	text, err := taskmodel.Encode(tasks)
	if err != nil {
		t.Fatal(err)
	}
	b3cByHandAt(t, cn, path, text)
}

// b3cShort: a version's id cut to n, as a short sha is; an id shorter
// than n (a store that counts its versions) whole.
func b3cShort(v string, n int) string { return v[:min(n, len(v))] }

// b3cRoot: the first version of the wiki's history, followed back from
// its last.
func b3cRoot(t testing.TB, cn *Content) string {
	t.Helper()
	v := storage.Version(b3cHead(t, cn))
	for {
		c, err := cn.HistoryStore().Change(context.Background(), v)
		if err != nil {
			t.Fatal(err)
		}
		if len(c.Parents) == 0 {
			return string(v)
		}
		v = c.Parents[0]
	}
}
