// A version's label and place in a page's log (VersionLabel,
// VersionIndex); the wiki's versions.go reads the versions.

package history

import (
	"strings"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/storage"
)

// VersionLabel: what a commit did to the page, in words: Zonewiki's own commit
// messages read alike in a list, so they are named by kind (the labels of
// the commit wordings, commitwords.HistoryLabel); others as written. The
// editor's save says "Update" or "Save" of a page it makes too (one begun
// from a link to it): the version that made the page reads Created.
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
	if e.Created && (commitwords.PageUpdated.StartsLike(msg) || commitwords.PageSaved.StartsLike(msg)) {
		return "Created"
	}
	return label
}

// VersionIndex: the entry of sha, its whole id or, of a git commit's
// (storage.ShortVersion cuts it), a start of it; -1 when none. Another
// store's id is only ever whole, so 1 is never taken for 12.
func VersionIndex(entries []GitEntry, sha string) int {
	for i, e := range entries {
		id := string(e.Sha.ID)
		if sha != "" && (id == sha || e.Sha.ID.Short() != id && strings.HasPrefix(id, sha)) {
			return i
		}
	}
	return -1
}

// ShortID: a version's id still carried as a string (a page door's,
// Shared.PageVersion; a page's last commit, LastCommit) as a person is
// shown it (storage.ShortVersion): a git commit's whole id cut to 7, any
// other as it is. Printing alone: the id is never handed on from here.
func ShortID(id string) string { return storage.Version(id).Short() }
