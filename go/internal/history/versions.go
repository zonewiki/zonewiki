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

// VersionIndex: the entry of sha, its whole id or, of a git commit's
// (storage.ShortVersion cuts it), a start of it; -1 when none. Another
// store's id is only ever whole, so 1 is never taken for 12.
func VersionIndex(entries []GitEntry, sha string) int {
	for i, e := range entries {
		if sha != "" && (e.Sha == sha || storage.ShortVersion(storage.Version(e.Sha)) != e.Sha && strings.HasPrefix(e.Sha, sha)) {
			return i
		}
	}
	return -1
}
