// Package routertest: the reverse of the router's prefix adapter, for
// its tests: a store seen with its rels below a folder, so the storage
// kits, which name top-level rels, run unchanged over a store under that
// folder (Through: Above(prefix, under(prefix, st))), in each store's
// own tests, with that store's own ways of making and breaking one.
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
// the wiki's.
func Through(prefix string, st storage.Store) storage.Store {
	return Above(prefix, router.Renamed(st, router.Below(prefix)))
}

// ThroughRules: the rules a store under Through is opened on: r, a kit's,
// asked through the wiki's names and back.
func ThroughRules(prefix string, r storage.NameRules) storage.NameRules {
	return AboveRules(prefix, r).Below(prefix)
}

// ThroughHooks: the hooks a store under Through is opened with: h, a
// kit's, handed what Through hands out.
func ThroughHooks(prefix string, h storage.Hooks) storage.Hooks {
	return router.Below(prefix).Hooks(AboveHooks(prefix, h))
}

// Above: st, a store seen with the wiki's rels, seen with those below
// prefix (not ""): a rel is asked of st as prefix/rel, and what st hands
// out below prefix comes out without it.
func Above(prefix string, st storage.Store) storage.Store { return router.Renamed(st, above(prefix)) }

// AboveHooks: h, a kit's hooks, as a store seen with the wiki's rels
// calls them (to be handed to router's under hooks in turn).
func AboveHooks(prefix string, h storage.Hooks) storage.Hooks { return above(prefix).Hooks(h) }

// AboveRules: r, a kit's rules of the rels below prefix, as the wiki's
// rules: a rel below prefix asks r without it, any other is refused.
// So rules.Below(prefix) of them is r again, asked through both.
func AboveRules(prefix string, r storage.NameRules) storage.NameRules {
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
