// The last-change table (design-6c 8, D6): each page's last commit in the
// old history, written by the format beside the new .zone's files, since
// the first commit of each space's new repository is Zonewiki's and names
// nobody who wrote its pages. The pages read it back where a page's last
// commit is its repository's first (pages/lastchange.go).

package reformat

import (
	"encoding/json"
	"path"

	"zonewiki/internal/history"
	"zonewiki/internal/storage"
)

// LastChanges: the last-change table of the old wiki: of each of pages
// (the old head's pages, old rels) the plan lays out, its last commit in
// the old history, a file a space (history.LastChangeDir/<key>.json, the
// name as the stage's state/ and .zone hold it) keyed by the page's rel
// inside its space's store, with the first commit the stage gave that
// space's repository (firstShas by key: history.LastChangeTable's Root);
// a space none of whose pages has one, or without a first commit, writes
// no file. log calls see with the old history's versions newest first,
// each with its files, until see says no more; its error is returned. A
// merge is no page's last change, and a page whose last change in the
// history removed it has none, as the pages' own scan reads them
// (scanLastCommits).
func LastChanges(pl *Plan, pages []string, firstShas map[string]string, log func(see func(storage.Change) bool) error) (map[string][]byte, error) {
	type at struct{ key, inner string }
	want := map[string]at{} // old rel -> its space's key and its rel there
	for _, rel := range pages {
		if key, _, inner, ok := pl.moved(rel); ok {
			want[rel] = at{key, inner}
		}
	}
	tables := map[string]map[string]history.LastChange{}
	names := map[string]string{}
	err := log(func(c storage.Change) bool {
		if len(c.Parents) > 1 {
			return len(want) > 0
		}
		var last *history.LastChange
		for _, f := range c.Files {
			to, ok := want[f.Rel]
			if !ok {
				continue
			}
			delete(want, f.Rel) // seen: older commits of it are no news
			if f.How == storage.Removed {
				continue
			}
			if last == nil {
				row := history.LastChangeOf(history.LastCommitOf(c, names))
				last = &row
			}
			if tables[to.key] == nil {
				tables[to.key] = map[string]history.LastChange{}
			}
			tables[to.key][to.inner] = *last
		}
		return len(want) > 0
	})
	if err != nil {
		return nil, err
	}
	files := make(map[string][]byte, len(tables))
	for key, rows := range tables {
		root := firstShas[key]
		if root == "" {
			continue // no repository of its own to bind the rows to
		}
		b, err := json.Marshal(history.LastChangeTable{Root: root, Pages: rows})
		if err != nil {
			return nil, err
		}
		files[LastChangeFile(key)] = append(b, '\n')
	}
	return files, nil
}

// LastChangeFile: the last-change table's file of the store key, as .zone
// holds it.
func LastChangeFile(key string) string { return path.Join(history.LastChangeDir, key+".json") }
