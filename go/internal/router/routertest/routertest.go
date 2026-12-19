// Package routertest: the reverse of the router's prefix adapter, for
// its tests: a store seen with its rels below a folder, so the storage
// kits, which name top-level rels, run unchanged over a store under that
// folder (Through: under(prefix, st) seen with above's names), in each
// store's own tests, with that store's own ways of making and breaking
// one.
//
// What such a run catches: a name Below's own functions (Names' Inner,
// Folder, Rel) lose or don't take back, which above.Rel's panic names. It
// doesn't catch a field missed in renamed.go's shared plumbing (landed,
// change, rels, entries): both directions run that same code, so a field
// it leaves untranslated going out to the wiki is left so coming back,
// and the round trip still matches. Only router's field table guards those
// (TestUnderTranslatesEachRelField, TestUnderListsEveryRelField).
package routertest

import (
	"fmt"
	"strings"
	"zonewiki/internal/router"
	"zonewiki/internal/storage"
)

// Through: st, a store opened on ThroughRules and ThroughHooks, as the
// router's prefix adapter of prefix (not "") hands it out, seen again
// with the rels below prefix: a kit's rels make the round trip through
// the wiki's. Under gives st back. St's test hooks (storagetest's
// PlacingFailer, TaskLandingNoter, TaskLandingFolders) are handed on as
// they are, so the kits' parts that need them run: the round trip ends
// in st's own rels, so the rels they take and give are the kit's.
func Through(prefix string, st storage.Store) storage.Store {
	through := &passed{renamed: router.Renamed(Wiki(prefix, st), above(prefix)).(renamed), under: st}
	if h, ok := st.(testHooks); ok {
		return &passedHooked{through, h}
	}
	switch st.(type) {
	case interface{ FailPlacing(string) }, interface{ NoteLanding() func() []string }, interface{ FoldersBelow(string) []string }:
		panic(fmt.Sprintf("routertest: %T has some of storagetest's hooks, not all three: hand them on (testHooks)", st))
	}
	return through
}

// Wiki: st, a store opened on rules.Below(prefix), as the router's prefix
// adapter of prefix hands it to the wiki: with the wiki's rels.
func Wiki(prefix string, st storage.Store) storage.Store {
	return router.Renamed(st, router.Below(prefix))
}

// passed: a store Through handed out.
type passed struct {
	renamed
	under storage.Store
}

// renamed: what router.Renamed hands out, a store and its grep.
type renamed interface {
	storage.Store
	storage.Grepper
}

// Under: the store under through, a store Through handed out.
func Under(through any) storage.Store {
	if h, ok := through.(*passedHooked); ok {
		return h.under
	}
	return through.(*passed).under
}

// testHooks: storagetest's hooks of a store under test, which the
// git store has, all three.
type testHooks interface {
	FailPlacing(rel string)
	NoteLanding() func() []string
	FoldersBelow(under string) []string
}

// passedHooked: a store Through handed out, with st's test hooks.
type passedHooked struct {
	*passed
	h testHooks
}

// FailPlacing: st's own (storagetest.PlacingFailer), rel the kit's.
func (p *passedHooked) FailPlacing(rel string) { p.h.FailPlacing(rel) }

// NoteLanding: st's own (storagetest.TaskLandingNoter), the rels it
// notes the kit's.
func (p *passedHooked) NoteLanding() func() []string { return p.h.NoteLanding() }

// FoldersBelow: st's own (storagetest.TaskLandingFolders), under and the
// folders it gives the kit's rels.
func (p *passedHooked) FoldersBelow(under string) []string { return p.h.FoldersBelow(under) }

// ThroughRules: the rules a store under Through is opened on: r, a kit's,
// asked through the wiki's names and back, at the top or below it as r
// is (BelowTop): the kits' runs at the top skip lost+found as before.
func ThroughRules(prefix string, r storage.NameRules) storage.NameRules {
	through := aboveRules(prefix, r).Below(prefix)
	through.BelowTop = r.BelowTop
	return through
}

// ThroughHooks: the hooks a store under Through is opened with: h, a
// kit's, handed what Through hands out.
func ThroughHooks(prefix string, h storage.Hooks) storage.Hooks {
	return router.Below(prefix).Hooks(above(prefix).Hooks(h))
}

// aboveRules: r, a kit's rules of the rels below prefix, as the wiki's
// rules: a rel below prefix asks r without it, any other is refused.
// So rules.Below(prefix) of them is r again, asked through both.
func aboveRules(prefix string, r storage.NameRules) storage.NameRules {
	above := func(rule func(string) bool) func(string) bool {
		if rule == nil {
			return nil
		}
		return func(rel string) bool {
			inner, ok := strings.CutPrefix(rel, prefix+"/")
			return ok && rule(inner)
		}
	}
	return storage.NameRules{Page: above(r.Page), File: above(r.File)}
}

// above: the names of a store seen with the wiki's rels, seen with those
// below prefix: the reverse of the router's.
func above(prefix string) router.Names {
	return router.Names{
		Inner: func(rel string) (string, bool) { return prefix + "/" + rel, rel != "" },
		Folder: func(folder string) (string, bool) {
			if folder == "" {
				return prefix, true
			}
			return prefix + "/" + folder, true
		},
		Rel: func(wiki string) string {
			if wiki == prefix {
				return ""
			}
			if inner, ok := strings.CutPrefix(wiki, prefix+"/"); ok {
				return inner
			}
			// A rel the router let out untranslated, the store's own:
			// the kit would see the name it asked of and pass.
			panic(fmt.Sprintf("routertest: %q came out of the router, not below %q: a name it doesn't translate", wiki, prefix))
		},
		Scope: func(in storage.Scope, folded bool) (storage.Scope, bool) {
			if folded {
				in = in.Folded()
			}
			return scopeAbove(prefix, in)
		},
	}
}

// scopeAbove: in with prefix before each folder and each rel it leaves
// out; false for a scope of no part.
func scopeAbove(prefix string, in storage.Scope) (storage.Scope, bool) {
	var out storage.Scope
	for _, f := range in.Folders() {
		folder := prefix
		if f.Folder != "" {
			folder += "/" + f.Folder
		}
		part := storage.In(folder)
		if f.Deep {
			part = storage.Under(folder)
		}
		but := make([]string, len(f.But))
		for i, b := range f.But {
			but[i] = prefix + "/" + b
		}
		if len(but) > 0 {
			part = part.But(but...)
		}
		out = out.And(part)
	}
	return out, !out.Empty()
}
