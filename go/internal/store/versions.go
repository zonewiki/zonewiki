// A page's versions as its history shows them (Version history in
// docs/spec/rendering.md): what a commit did to the page in words
// (VersionLabel, which reads Zonewiki's own commit messages by kind), a
// version's place in the page's log, its text, path and diff, and
// whether the newest is what the page holds.

package store

import (
	"path/filepath"
	"zonewiki/internal/history"
	"zonewiki/internal/pagefiles"
)

// VersionText: the text of the version sha (a prefix) of a page (path,
// its entries: PageLog): its file as that commit has it, or, for the
// commit that deleted it, the text it deleted (deleted true). ok false for
// a sha none of entries is: a version from before the page came into its
// space answers as one it never had.
func (st *Store) VersionText(path string, entries []GitEntry, sha string) (text string, deleted, ok bool) {
	i := history.VersionIndex(entries, sha)
	if i < 0 {
		return "", false, false
	}
	at := st.VersionPath(path, entries, sha)
	if text, ok = st.GitShow(entries[i].Sha, at); ok {
		return text, false, true
	}
	text, ok = st.GitShow(entries[i].Sha+"^", at)
	return text, true, ok
}

// VersionPath: the file's path at a commit: before a rename it had another name.
func (st *Store) VersionPath(path string, entries []GitEntry, sha string) string {
	if i := history.VersionIndex(entries, sha); i >= 0 {
		return filepath.Join(st.Cfg.Data, filepath.FromSlash(entries[i].Path))
	}
	return path
}

// VersionDiff: what the version sha of a page (path, its entries) changed.
func (st *Store) VersionDiff(path string, entries []GitEntry, sha string) (string, bool) {
	paths := []string{st.VersionPath(path, entries, sha)}
	if i := history.VersionIndex(entries, sha); i >= 0 && i+1 < len(entries) {
		paths = append(paths, filepath.Join(st.Cfg.Data, filepath.FromSlash(entries[i+1].Path)))
	}
	return st.gitDiff(sha, paths...)
}

// IsCurrent: the newest commit is what the page holds now (no edits on
// disk since, not deleted).
func (st *Store) IsCurrent(path string, entries []GitEntry) bool {
	if len(entries) == 0 || !pagefiles.Exists(path) {
		return false
	}
	old, ok := st.GitShow(entries[0].Sha, st.VersionPath(path, entries, entries[0].Sha))
	text, err := pagefiles.ReadText(path)
	return ok && err == nil && old == text
}
