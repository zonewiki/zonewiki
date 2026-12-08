// A page's versions as its history shows them (Version history in
// docs/spec/rendering.md): what a commit did to the page in words
// (VersionLabel, which reads Zonewiki's own commit messages by kind), a
// version's place in the page's log, its text, path and diff, and
// whether the newest is what the page holds.

package wiki

import (
	"path/filepath"
	"strings"

	"zonewiki/internal/commitwords"
)

// VersionLabel: what a commit did to the page, in words: Zonewiki's own commit
// messages read alike in a list, so they are named by kind (the labels of
// the commit wordings, commitwords.HistoryLabel); others as written.
func VersionLabel(e GitEntry, entries []GitEntry) string {
	msg := CommitWhat(e.Msg, e.CommitMark)
	label, ok := commitwords.HistoryLabel(msg, e.Path, func(sha string) (string, bool) {
		if i := VersionIndex(entries, sha); i >= 0 {
			return entries[i].Time, true
		}
		return "", false
	})
	if !ok {
		return msg
	}
	return label
}

// VersionIndex: the entry of sha (a prefix), -1 when none.
func VersionIndex(entries []GitEntry, sha string) int {
	for i, e := range entries {
		if strings.HasPrefix(e.Sha, sha) {
			return i
		}
	}
	return -1
}

// VersionText: the text of the version sha (a prefix) of a page (path,
// its entries: PageLog): its file as that commit has it, or, for the
// commit that deleted it, the text it deleted (deleted true). ok false for
// a sha none of entries is: a version from before the page came into its
// space answers as one it never had.
func (wk *Wiki) VersionText(path string, entries []GitEntry, sha string) (text string, deleted, ok bool) {
	i := VersionIndex(entries, sha)
	if i < 0 {
		return "", false, false
	}
	at := wk.VersionPath(path, entries, sha)
	if text, ok = wk.GitShow(entries[i].Sha, at); ok {
		return text, false, true
	}
	text, ok = wk.GitShow(entries[i].Sha+"^", at)
	return text, true, ok
}

// VersionPath: the file's path at a commit: before a rename it had another name.
func (wk *Wiki) VersionPath(path string, entries []GitEntry, sha string) string {
	if i := VersionIndex(entries, sha); i >= 0 {
		return filepath.Join(wk.Cfg.Data, filepath.FromSlash(entries[i].Path))
	}
	return path
}

// VersionDiff: what the version sha of a page (path, its entries) changed.
func (wk *Wiki) VersionDiff(path string, entries []GitEntry, sha string) (string, bool) {
	paths := []string{wk.VersionPath(path, entries, sha)}
	if i := VersionIndex(entries, sha); i >= 0 && i+1 < len(entries) {
		paths = append(paths, filepath.Join(wk.Cfg.Data, filepath.FromSlash(entries[i+1].Path)))
	}
	return wk.gitDiff(sha, paths...)
}

// IsCurrent: the newest commit is what the page holds now (no edits on
// disk since, not deleted).
func (wk *Wiki) IsCurrent(path string, entries []GitEntry) bool {
	if len(entries) == 0 || !Exists(path) {
		return false
	}
	old, ok := wk.GitShow(entries[0].Sha, wk.VersionPath(path, entries, entries[0].Sha))
	text, err := ReadText(path)
	return ok && err == nil && old == text
}
