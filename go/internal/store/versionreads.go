// What a version holds and did, read for the layers above from the git
// store's History (storage.History), as the store's own git read it
// before (B6.4a2b): a file as a version has it (GitShow, GitBlob), the
// files versions changed or moved (FilesOf one's, CommitsChanges and
// CommitsRenames many at once, RenamedTo), the latest versions (LatestShas,
// NewestFirst), a file's latest versions (HistoryOf, HistorySince,
// OldestCommit); a version's diff is content's (content/versions.go). Each asks
// within GitTimeout (history) and answers ok false (or an error, or none
// where its callers took none for "couldn't say" before) where the
// history couldn't say.

package store

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"zonewiki/internal/history"
	"zonewiki/internal/storage"
)

// historyAt: the wiki's history (history), and the version rev
// (commitRev's) names in it (versionOf); ok false where rev names none
// or the history couldn't say. cancel ends ctx; nil where ok is false.
func (st *Store) historyAt(rev string) (h storage.History, ctx context.Context, v storage.Version, cancel context.CancelFunc, ok bool) {
	if !commitRev(rev) {
		return nil, nil, "", nil, false
	}
	h, ctx, cancel, err := st.history()
	if err != nil {
		return nil, nil, "", nil, false
	}
	if v, ok = versionOf(ctx, h, rev); !ok {
		cancel()
		return nil, nil, "", nil, false
	}
	return h, ctx, v, cancel, true
}

// GitShow: a file (its path) as the commit sha (commitRev's) has it, its
// line ends "\n"; ok false where it hasn't, or the history couldn't say.
// Tests' alone: no code of Zonewiki calls it, and it takes git's ids
// (history.ShaRE), no other store's.
func (st *Store) GitShow(sha, path string) (string, bool) {
	rel, ok := st.WikiRel(path)
	if !ok {
		return "", false
	}
	h, ctx, v, cancel, ok := st.historyAt(sha)
	if !ok {
		return "", false
	}
	defer cancel()
	text, err := h.TextAt(ctx, v, rel)
	return text, err == nil
}

// GitBlob: the file rel (relative to the wiki) as a commit has it, byte
// for byte (ok false when it hasn't, or the history couldn't say): an
// upload put back as it was. Not GitShow, which makes line ends "\n".
// Tests' alone: no code of Zonewiki calls it, and it takes git's ids
// (history.ShaRE), no other store's.
func (st *Store) GitBlob(sha, rel string) ([]byte, bool) {
	h, ctx, v, cancel, ok := st.historyAt(sha)
	if !ok {
		return nil, false
	}
	defer cancel()
	f, err := h.OpenAt(ctx, v, rel)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	b, err := io.ReadAll(f)
	return b, err == nil
}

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

// HistorySince: for every file, the commits from oldest (it included; ""
// or one with no parent: from the first) to HEAD that changed it, newest
// first. A file's lastCommitsOf(rel, n) is its first n here as long as
// every commit asked about is in the range; ok false when the range holds
// a merge, which a log limited to a path simplifies and a plain one
// doesn't (then ask file by file: HistoryOf), when oldest isn't in HEAD's
// line, or the history couldn't say.
// Tests' alone: no code of Zonewiki calls it, and it takes git's ids
// (history.ShaRE), no other store's.
func (st *Store) HistorySince(oldest string) (history.FileHistory, bool) {
	h, ctx, cancel, err := st.history()
	if err != nil {
		return nil, false
	}
	defer cancel()
	ask := storage.LogAsk{In: storage.Whole(), Files: true}
	if oldest != "" {
		c, err := h.Change(ctx, storage.Version(oldest))
		switch {
		case err == nil && len(c.Parents) > 0:
			ask.After = c.Parents[0]
		case err != nil && !errors.Is(err, storage.ErrNoVersion):
			return nil, false
		}
	}
	fh, merge := history.FileHistory{}, false
	err = h.Log(ctx, ask, func(c storage.Change) bool {
		if merge = len(c.Parents) > 1; merge {
			return false
		}
		for _, f := range c.Files {
			fh[f.Rel] = append(fh[f.Rel], string(c.ID))
		}
		return true
	})
	if err != nil || merge {
		return nil, false
	}
	return fh, true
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

// OldestCommit: of commits on HEAD's line, the one furthest from HEAD
// (the most versions after it); one the history doesn't know there, or
// couldn't say of, is passed over.
// Tests' alone: no code of Zonewiki calls it. Its versions are in the
// history's own form (storage.VersionForm); others are not asked.
func (st *Store) OldestCommit(shas []string) string {
	h, _, cancel, err := st.history()
	if err != nil {
		return ""
	}
	cancel()
	oldest, far := "", -1
	for _, sha := range shas {
		if !storage.VersionForm(h, sha) {
			continue
		}
		if ids, err := st.versionsOf(storage.LogAsk{In: storage.Whole(), After: storage.Version(sha)}); err == nil && len(ids) > far {
			oldest, far = sha, len(ids)
		}
	}
	return oldest
}

// LatestShas: the wiki's n latest commits, by sha; none where the history
// couldn't say (no undo offered).
// Tests' alone: no code of Zonewiki calls it, and it takes git's ids
// (history.ShaRE), no other store's.
func (st *Store) LatestShas(n int) map[string]bool {
	out := map[string]bool{}
	if n < 1 {
		return out
	}
	ids, _ := st.versionsOf(storage.LogAsk{In: storage.Whole(), Max: n})
	for _, id := range ids {
		out[id] = true
	}
	return out
}

// NewestFirst: where each of the wiki's n latest commits stands among
// them, newest first, children before their parents (the history's
// order); none where the history couldn't say.
// Tests' alone: no code of Zonewiki calls it, and it takes git's ids
// (history.ShaRE), no other store's.
func (st *Store) NewestFirst(n int) map[string]int {
	at := map[string]int{}
	if n < 1 {
		return at
	}
	ids, _ := st.versionsOf(storage.LogAsk{In: storage.Whole(), Max: n})
	for i, id := range ids {
		at[id] = i
	}
	return at
}
