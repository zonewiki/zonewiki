// A test's wiki that is changed while a door answers from its listing of
// the pages: once every page is listed, before the answer is put together.

package wikitest

import (
	"context"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"zonewiki/internal/embeds"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki"
)

// afterListDo: what is to run once at the next hook, nil for nothing.
type afterListDo struct{ do atomic.Pointer[func()] }

// run: what was to run, run and forgotten.
func (a *afterListDo) run() {
	if do := a.do.Swap(nil); do != nil {
		(*do)()
	}
}

// AfterList: a wiki of these pages (New), and next, which has do run once
// while the next request that lists the pages and then counts the links
// between them is answered. On the SQLite store at the end of its listing
// (List); on git, whose stores no test can wrap, a little later: when the
// counts read main/afterlist, a page next writes anew so that the cache of
// titles lacks it. That cache is filled by a first request, the caller's.
// The test fails where do runs with no listing of the pages begun since next.
// did says whether do ran. Not parallel: the store's opener is the
// process's.
func AfterList(t *testing.T, pages map[string]string) (wk *wiki.Wiki, next func(do func()) (did func() bool)) {
	t.Helper()
	at := &afterListDo{}
	if before := storetest.OpenerInUse(); before != nil {
		o := *before
		o.Open = func(db string, rules storage.NameRules, sync bool) (storage.Store, error) {
			s, err := before.Open(db, rules, sync)
			if err != nil {
				return nil, err
			}
			return afterListStore{s, at}, nil
		}
		storetest.UseStore(&o)
		t.Cleanup(func() { storetest.UseStore(before) })
		wk = New(t, pages)
	} else {
		wk = New(t, pages)
		kinds := wk.Pages.Kinds.All()
		for i, k := range kinds {
			if k.Name() == "tasks" {
				kinds[i] = afterListKind{k, at}
			}
		}
		wk.Pages.Kinds = embeds.Of(kinds...)
	}
	n := 0
	return wk, func(do func()) func() bool {
		t.Helper()
		if !storetest.KeptWhole() {
			n++
			text := fmt.Sprintf("# After list %d\n\n[[tasks: %s]]\n", n, afterListArgs)
			ByHand(t, wk, "main/afterlist.md", &text)
		}
		walks := wk.Access.PageWalks.Load()
		listed := func() {
			if wk.Access.PageWalks.Load() == walks {
				t.Error("AfterList: what was to run after the listing ran before it")
			}
			do()
		}
		at.do.Store(&listed)
		return func() bool { return at.do.Load() == nil }
	}
}

// afterListStore: a store that runs at's once a listing of every page ended.
type afterListStore struct {
	storage.Store
	at *afterListDo
}

// List: the store's listing, and what was to run after it.
func (s afterListStore) List(ctx context.Context, in storage.Scope, see func(storage.PageInfo) bool) error {
	err := s.Store.List(ctx, in, see)
	s.at.run()
	return err
}

// Close: the store under it closed, which closes a wiki's store (io.Closer).
func (s afterListStore) Close() error { return s.Store.(interface{ Close() error }).Close() }

// afterListArgs: the args of the embed in main/afterlist, which tell its text
// from any other's.
const afterListArgs = "list=mine search=afterlist"

// afterListKind: the kind of embed "tasks", which runs at's when the text of
// main/afterlist is read for the cache of titles.
type afterListKind struct {
	embeds.Kind
	at *afterListDo
}

// Refs: the kind's own, once what was to run at main/afterlist's text ran.
func (k afterListKind) Refs(args string) []embeds.Ref {
	if strings.TrimSpace(args) == afterListArgs {
		k.at.run()
	}
	return k.Kind.Refs(args)
}
