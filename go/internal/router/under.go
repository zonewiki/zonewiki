// The prefix adapter: a store that holds one folder of the wiki, its
// names those below it, seen with the wiki's (design-router 1.2).

package router

import (
	"strings"
	"zonewiki/internal/storage"
)

// under: st, a store that holds the wiki's folder prefix, seen with the
// wiki's rels; st as it is for prefix "" (the one store of a wiki kept
// whole). st is to be opened on rules.Below(prefix) and Below(prefix)'s
// Hooks.
func under(prefix string, st storage.Store) storage.Store {
	if prefix == "" {
		return st
	}
	return Renamed(st, Below(prefix))
}

// Below: the names of a store that holds the wiki's folder prefix (not
// ""): a wiki rel below prefix is the store's without it, prefix itself
// the store's "" as a folder (no file of it); any other rel isn't the
// store's. Errors name prefix.
// Its Hooks are those the store is opened with.
func Below(prefix string) Names {
	return Names{
		Prefix: prefix,
		Inner: func(rel string) (string, bool) {
			inner, ok := strings.CutPrefix(rel, prefix+"/")
			return inner, ok && inner != ""
		},
		Folder: func(folder string) (string, bool) {
			if folder == prefix {
				return "", true
			}
			inner, ok := strings.CutPrefix(folder, prefix+"/")
			return inner, ok && inner != ""
		},
		Rel: func(inner string) string {
			if inner == "" {
				return prefix
			}
			return prefix + "/" + inner
		},
		Scope: func(in storage.Scope, folded bool) (storage.Scope, bool) {
			if folded {
				return in.Folded().Below(storage.FoldRel(prefix))
			}
			return in.Below(prefix)
		},
	}
}
