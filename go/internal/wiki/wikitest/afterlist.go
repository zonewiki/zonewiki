// A test's wiki that is changed while a door answers from its listing of
// the pages: once every page is listed, before the answer is put together.

package wikitest

import (
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"zonewiki/internal/embeds"
	"zonewiki/internal/wiki"
)

// AfterList: a wiki of these pages (New), and next, which has do run once
// while the next request that lists the pages and then counts the links
// between them is answered: when the counts read main/afterlist, a page
// next writes anew so that the cache of titles lacks it. That cache is
// filled by a first request, the caller's. So a change between the
// listing's end and the counts' start isn't what a test sees by it. The
// test fails where do runs with no listing of the pages begun since next.
// did says whether do ran.
func AfterList(t *testing.T, pages map[string]string) (wk *wiki.Wiki, next func(do func()) (did func() bool)) {
	t.Helper()
	wk = New(t, pages)
	at := &atomic.Pointer[func()]{}
	kinds := wk.Pages.Kinds.All()
	for i, k := range kinds {
		if k.Name() == "tasks" {
			kinds[i] = afterListKind{k, at}
		}
	}
	wk.Pages.Kinds = embeds.Of(kinds...)
	n := 0
	return wk, func(do func()) func() bool {
		t.Helper()
		n++
		text := fmt.Sprintf("# After list %d\n\n[[tasks: %s]]\n", n, afterListArgs)
		ByHand(t, wk, "main/afterlist.md", &text)
		walks := wk.Access.PageWalks.Load()
		listed := func() {
			if wk.Access.PageWalks.Load() == walks {
				t.Error("AfterList: what was to run after the listing ran before it")
			}
			do()
		}
		at.Store(&listed)
		return func() bool { return at.Load() == nil }
	}
}

// afterListArgs: the args of the embed in main/afterlist, which tell its text
// from any other's.
const afterListArgs = "list=mine search=afterlist"

// afterListKind: the kind of embed "tasks", which runs once what at holds
// when the text of main/afterlist is read for the cache of titles.
type afterListKind struct {
	embeds.Kind
	at *atomic.Pointer[func()]
}

// Refs: the kind's own, once what was to run at main/afterlist's text ran.
func (k afterListKind) Refs(args string) []embeds.Ref {
	if strings.TrimSpace(args) == afterListArgs {
		if do := k.at.Swap(nil); do != nil {
			(*do)()
		}
	}
	return k.Kind.Refs(args)
}
