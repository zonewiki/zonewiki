package web

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"
	"testing"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// suiteOnSQLite: the wikis of web's tests are kept in the SQLite store
// (storetest.OpenerInUse()), in the build with the tag sqlitestore
// (suitestore_sqlite_test.go).
var suiteOnSQLite bool

// suiteStoreText: the file at path, in the wiki's folder, as the wiki's
// store holds it: read from the disk on git, from the store where the
// wiki is kept in another (suiteOnSQLite: a page through its pages, any
// other file through its files); "" where it isn't there. A read that
// fails otherwise fails the test: never taken for "not there" or
// "unchanged".
func suiteStoreText(t *testing.T, wk *wiki.Wiki, path string) string {
	t.Helper()
	text, err := suiteStoreRead(wk, path)
	if errors.Is(err, fs.ErrNotExist) {
		return ""
	}
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return text
}

// suiteStoreRead: suiteStoreText's read, with its error.
func suiteStoreRead(wk *wiki.Wiki, path string) (string, error) {
	if !suiteOnSQLite {
		b, err := os.ReadFile(path)
		return string(b), err
	}
	rel, ok := wk.Store.WikiRel(path)
	if !ok {
		return "", fmt.Errorf("no file of the wiki")
	}
	if slug, page := strings.CutSuffix(rel, ".md"); page {
		text, _, err := wk.Access.PageStore().Read(context.Background(), slug)
		return text, err
	}
	f, err := wk.Access.TaskFiles.Storage().Open(context.Background(), rel) // the wiki's files, as the task files read them
	if err != nil {
		return "", err
	}
	defer f.Close()
	b, err := io.ReadAll(f)
	return string(b), err
}

// suiteByHand: text put at path, in the wiki's folder, by a hand outside
// Zonewiki (wikitest.ByHand of its rel).
func suiteByHand(t *testing.T, wk *wiki.Wiki, path, text string) {
	t.Helper()
	rel, ok := wk.Store.WikiRel(path)
	if !ok {
		t.Fatalf("%s is no file of the wiki", path)
	}
	wikitest.ByHand(t, wk, rel, &text)
}

// suitePageNow: the page's text written by hand, at a later mtime each
// time on git (wikitest.WritePageNow), through ByHand where the wiki is
// kept in another store.
func suitePageNow(t *testing.T, wk *wiki.Wiki, slug, text string) {
	t.Helper()
	if !suiteOnSQLite {
		wikitest.WritePageNow(t, wk, slug, text)
		return
	}
	wikitest.ByHand(t, wk, slug+".md", &text)
}
