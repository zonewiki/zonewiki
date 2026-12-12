// A version's diff as a page's history shows it (Version history in
// docs/spec/rendering.md): what its commit did to the page. Its text,
// path and whether it is current are content's (content/versions.go).

package store

import (
	"path/filepath"
	"zonewiki/internal/history"
)

// versionPath: the file's path at a commit: before a rename it had
// another name (content's VersionPath, for VersionDiff).
func (st *Store) versionPath(path string, entries []GitEntry, sha string) string {
	if i := history.VersionIndex(entries, sha); i >= 0 {
		return filepath.Join(st.Cfg.Data, filepath.FromSlash(entries[i].Path))
	}
	return path
}

// VersionDiff: what the version sha of a page (path, its entries) changed.
func (st *Store) VersionDiff(path string, entries []GitEntry, sha string) (string, bool) {
	paths := []string{st.versionPath(path, entries, sha)}
	if i := history.VersionIndex(entries, sha); i >= 0 && i+1 < len(entries) {
		paths = append(paths, filepath.Join(st.Cfg.Data, filepath.FromSlash(entries[i+1].Path)))
	}
	return st.gitDiff(sha, paths...)
}
