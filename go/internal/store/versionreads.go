// What a version holds and did, read for the layers above from the git
// store's History (storage.History), as the store's own git read it
// before (B6.4a2b): the files versions changed or moved (FilesOf one's,
// CommitsChanges and CommitsRenames many at once, RenamedTo), a file's
// latest versions (HistoryOf); a version's diff is content's
// (content/versions.go). Each asks within GitTimeout (history) and
// answers ok false (or an error, or none where its callers took none for
// "couldn't say" before) where the history couldn't say.

package store

import (
	"errors"
	"slices"
	"strings"
	"zonewiki/internal/history"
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

// CommitsChanges: the files each of the commits shas changed, by sha (a
// rename a deletion and an addition, as FilesOf lists them): of a merge
// those it changed against each of its parents, each file once. A commit
// the history didn't answer for (an id it doesn't know, an empty commit;
// every commit where the history couldn't say) has none: its files
// aren't known, and whoever asks what it says is told in Zonewiki's words
// (PastSeer.split).
// Tests' alone: no code of Zonewiki calls it. Its versions are in the
// history's own form (storage.VersionForm); others are not asked.
func (st *Store) CommitsChanges(shas []string) map[string][]FileChange {
	out := map[string][]FileChange{}
	if !st.changesOf(shas, false, func(c storage.Change) {
		if files := FilesOf(c); len(files) > 0 {
			out[string(c.ID)] = files
		}
	}) {
		return map[string][]FileChange{}
	}
	return out
}

// CommitsRenames: what each of the commits shas renamed, old → new path,
// as the history finds moves (of a merge none); none for a commit the
// history didn't answer for, or that isn't in its form (not asked), and
// none at all where it couldn't say.
func (st *Store) CommitsRenames(shas []string) map[string]map[string]string {
	got := map[string]map[string]string{}
	if !st.changesOf(shas, true, func(c storage.Change) {
		if len(c.Parents) > 1 {
			return
		}
		for _, f := range c.Files {
			if f.How != storage.Moved {
				continue
			}
			if got[string(c.ID)] == nil {
				got[string(c.ID)] = map[string]string{}
			}
			got[string(c.ID)][f.From] = f.Rel
		}
	}) {
		return map[string]map[string]string{}
	}
	return got
}

// changesOf: see with each of the versions shas (in the history's own
// form, storage.VersionForm: git's sha, the SQLite store's number; others
// not asked) the history knows, by its whole id, read together (moves
// found or not); false where the history couldn't say, though some were
// seen.
func (st *Store) changesOf(shas []string, moves bool, see func(c storage.Change)) bool {
	if len(shas) == 0 {
		return true
	}
	h, ctx, cancel, err := st.history()
	if err != nil {
		return false
	}
	defer cancel()
	var ids []storage.Version
	for _, sha := range shas {
		if storage.VersionForm(h, sha) {
			ids = append(ids, storage.Version(sha))
		}
	}
	if len(ids) == 0 {
		return true
	}
	return h.Changes(ctx, ids, storage.ChangesAsk{Moves: moves}, func(c storage.Change) bool { see(c); return true }) == nil
}

// RenamedTo: which file commit sha renamed to make rel (the history's
// moves; "": none), and the lines the rename added and deleted (0 for a
// binary file); an error where the history couldn't say.
// Tests' alone: no code of Zonewiki calls it. Its versions are in the
// history's own form (storage.VersionForm); others are not asked.
func (st *Store) RenamedTo(sha, rel string) (added, deleted int, old string, err error) {
	h, ctx, cancel, err := st.history()
	if err != nil {
		return 0, 0, "", err
	}
	defer cancel()
	if !storage.VersionForm(h, sha) {
		return 0, 0, "", errors.New("not a commit: " + sha)
	}
	var c storage.Change
	err = h.Log(ctx, storage.LogAsk{Rel: rel, Upto: storage.Version(sha), Max: 1, Files: true, Moves: true, Lines: true}, func(got storage.Change) bool {
		c = got
		return false
	})
	if err != nil || !strings.HasPrefix(string(c.ID), sha) {
		return 0, 0, "", err
	}
	for _, f := range c.Files {
		if f.Rel == rel && f.How == storage.Moved {
			return max(f.Added, 0), max(f.Deleted, 0), f.From, nil
		}
	}
	return 0, 0, "", nil
}

// versionsOf: the ids of the versions ask picks, newest first; an error
// where the history couldn't say.
func (st *Store) versionsOf(ask storage.LogAsk) (ids []string, err error) {
	h, ctx, cancel, err := st.history()
	if err != nil {
		return nil, err
	}
	defer cancel()
	err = h.Log(ctx, ask, func(c storage.Change) bool {
		ids = append(ids, string(c.ID))
		return true
	})
	if err != nil {
		return nil, err
	}
	return ids, nil
}

// lastCommitsOf: the n latest commits that changed the file (relative to
// the wiki), newest first; not across renames; none where the history
// couldn't say (the undo then finds none of its commits the file's last).
func (st *Store) lastCommitsOf(rel string, n int) []string {
	if n < 1 {
		return nil
	}
	ids, _ := st.versionsOf(storage.LogAsk{Rel: rel, Max: n})
	return ids
}

// HistoryOf: the last n commits that changed rel, as lastCommitsOf gives
// them, from h; a nil history asks the history.
// Tests' alone: no code of Zonewiki calls it, and it takes git's ids
// (history.ShaRE), no other store's.
func (st *Store) HistoryOf(h history.FileHistory, rel string, n int) []string {
	if h == nil {
		return st.lastCommitsOf(rel, n)
	}
	last := h[rel]
	return last[:min(n, len(last))]
}
