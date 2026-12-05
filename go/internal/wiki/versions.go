// A page's versions as its history shows them (Version history in
// docs/spec/rendering.md): what a commit did to the page in words
// (VersionLabel, which reads Zonewiki's own commit messages by kind), a
// version's place in the page's log, its text, path and diff, and
// whether the newest is what the page holds.

package wiki

import (
	"path/filepath"
	"regexp"
	"strings"
)

var (
	editedRE   = regexp.MustCompile(`^(?:Update|Save) \S+$`)
	createdRE  = regexp.MustCompile(`^Create \S+$`)
	deletedRE  = regexp.MustCompile(`^Delete \S+$`)
	renamedRE  = regexp.MustCompile(`^Rename (\S+) to (\S+)$`)
	promotedRE = regexp.MustCompile(`^Promote (\S+) to (\S+)$`)
	appendedRE = regexp.MustCompile(`^Append (\S+) to (\S+)$`)
	restoredRE = regexp.MustCompile(`^Restore \S+ to ([0-9a-f]{7,40})$`)
	undoneRE   = regexp.MustCompile(`^Undo ([0-9a-f]{7,40}): `)
	undoneNRE  = regexp.MustCompile(`^Undo (\d+) changes: `)
)

// VersionLabel: what a commit did to the page, in words: Zonewiki's own commit
// messages read alike in a list, so they are named by kind; others as written.
func VersionLabel(e GitEntry, entries []GitEntry) string {
	msg := CommitWhat(e.Msg, e.CommitMark)
	switch {
	case editedRE.MatchString(msg):
		return "Edited"
	case createdRE.MatchString(msg):
		return "Created"
	case deletedRE.MatchString(msg):
		return "Deleted"
	case msg == "Initial import":
		return "Imported"
	}
	if m := renamedRE.FindStringSubmatch(msg); m != nil {
		switch e.Path {
		case m[2] + ".md":
			return "Renamed from “" + m[1] + "”"
		case m[1] + ".md":
			return "Renamed to “" + m[2] + "”" // the old name's last version
		}
		return "Link updated (“" + m[1] + "” renamed)"
	}
	if m := promotedRE.FindStringSubmatch(msg); m != nil {
		switch e.Path {
		case m[2] + ".md":
			return "Moved from Notes"
		case m[1] + ".md":
			return "Moved to the wiki as “" + m[2] + "”"
		}
		return "Link updated (a note moved to the wiki)"
	}
	if m := appendedRE.FindStringSubmatch(msg); m != nil {
		switch e.Path {
		case m[2] + ".md":
			return "Note appended"
		case m[1] + ".md":
			return "Appended to “" + m[2] + "”"
		}
		return "Link updated (a note appended to a page)"
	}
	if m := restoredRE.FindStringSubmatch(msg); m != nil {
		for _, old := range entries {
			if strings.HasPrefix(old.Sha, m[1]) {
				return "Restored the version of " + old.Time
			}
		}
		return "Restored an older version"
	}
	if m := undoneRE.FindStringSubmatch(msg); m != nil {
		for _, old := range entries {
			if strings.HasPrefix(old.Sha, m[1]) {
				return "Undid the change of " + old.Time
			}
		}
		return "Undid a change"
	}
	if m := undoneNRE.FindStringSubmatch(msg); m != nil {
		return "Undid " + m[1] + " changes"
	}
	return msg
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
