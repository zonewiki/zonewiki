// What a version did, as the layers above list it: the files a version
// changed (FilesOf), read of the history's Change. The readers of many
// versions at once and of a file's latest ones (CommitsChanges,
// CommitsRenames, RenamedTo, HistoryOf) went with R5: they read one
// history, and a wiki kept in several stores has one per store; whoever
// asks reads the history of the version's store (Access.HistoryIn).

package store

import (
	"slices"
	"strings"
	"zonewiki/internal/storage"
)

// FilesOf: c's files as the undo (content's undoFilesOf) and the store's
// callers take them, as git lists them without finding renames: a move a
// removal of its old name and an addition of its new one, so the undo
// sees a page moved; each file once (a merge's: the first parent's word
// on it), in the order of their names (a merge's: by parent).
func FilesOf(c storage.Change) []FileChange {
	var out []FileChange
	listed := map[string]bool{}
	add := func(rel string, how storage.How) {
		if !listed[rel] {
			listed[rel] = true
			out = append(out, FileChange{Path: rel, Kind: byte(how)})
		}
	}
	for _, f := range c.Files {
		if f.How == storage.Moved {
			add(f.From, storage.Removed)
			f.How = storage.Added
		}
		add(f.Rel, f.How)
	}
	if len(c.Parents) < 2 {
		slices.SortStableFunc(out, func(a, b FileChange) int { return strings.Compare(a.Path, b.Path) })
	}
	return out
}
