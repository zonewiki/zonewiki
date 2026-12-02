// Package wikitest gives the tests of the packages above the wiki (package
// main's: the tools, the web, the commands) a wiki of their own, made as
// the wiki package's own tests make theirs (wiki.NewWikiIn). A test file
// can't be imported, so this is a package; the wiki's tests can't import
// it (it imports the wiki), so they have their testWiki.
package wikitest

import (
	"testing"
	"zonewiki/internal/wiki"
)

// New gives the test a wiki of its own: a fresh folder with these pages
// (slug → text; pages under secret/ are not for sharing), and a new Wiki
// with its config pointed at it and its settings, which it returns.
// When the test ends, what that wiki still had running has ended.
func New(t testing.TB, pages map[string]string) *wiki.Wiki {
	t.Helper()
	wk, err := wiki.NewWikiIn(t.TempDir(), pages, "noshare = #noshare, secret/\n")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(wk.Settle)
	return wk
}
