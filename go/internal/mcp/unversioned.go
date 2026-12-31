// What a write's answer says where git ignores a file it writes
// (.gitignore): nothing written there is in a version, so no answer may
// promise one, or a way back (Every write is a version in
// docs/spec/mcp.md).

package mcp

import (
	"fmt"
	"slices"
	"strings"
	"zonewiki/internal/oplog"
	"zonewiki/internal/shared"
)

// unversioned: the files of a write that git ignores (Shared.GitIgnored),
// or that git couldn't say it (unknown), and those an undo took away that
// git didn't track (lost: Undone.Lost). The zero one: every change is in
// a version, or the wiki keeps no history and promises none.
type unversioned struct {
	files   []string
	lost    []string
	unknown bool
}

// unversionedOf: files and err, git's answer (Shared.GitIgnored and what
// asks it), as an answer tells it.
func unversionedOf(files []string, err error) unversioned {
	if err != nil {
		oplog.Logf("whether git ignores what a tool wrote: %v", err)
	}
	return unversioned{files: files, unknown: err != nil}
}

// unversionedWritten: which of the files rels, written under ph, git
// ignores. Its commit answers for each it took; git is asked, once, only of
// the rest (ignored, or written as they were).
func (tl *Tools) unversionedWritten(ph shared.PagesHeld, rels ...string) unversioned {
	return unversionedOf(tl.wk.Shared.GitIgnored(slices.DeleteFunc(slices.Clone(rels), ph.InVersion)...))
}

// unversionedPages: unversionedWritten of the pages slugs.
func (tl *Tools) unversionedPages(ph shared.PagesHeld, slugs ...string) unversioned {
	rels := make([]string, len(slugs))
	for i, slug := range slugs {
		rels[i] = slug + ".md"
	}
	return tl.unversionedWritten(ph, rels...)
}

// unversionedDelete: whether git had the page slug, deleted under ph: its
// commit names the page, but for one git ignores or one in a git repository
// of its own (any other text not in git yet was committed first), of which
// git can tell nothing any more.
func unversionedDelete(ph shared.PagesHeld, slug string) unversioned {
	if rel := slug + ".md"; !ph.InVersion(rel) {
		return unversioned{files: []string{rel}}
	}
	return unversioned{}
}

// unversionedMoves: unversionedPages of where a folder's pages went.
func (tl *Tools) unversionedMoves(ph shared.PagesHeld, moves [][2]string) unversioned {
	to := make([]string, len(moves))
	for i, m := range moves {
		to[i] = m[1]
	}
	return tl.unversionedPages(ph, to...)
}

// and: what u or v tells.
func (u unversioned) and(v unversioned) unversioned {
	return unversioned{files: append(slices.Clone(u.files), v.files...), lost: append(slices.Clone(u.lost), v.lost...), unknown: u.unknown || v.unknown}
}

// none: every file is in a version, so far as the wiki keeps any.
func (u unversioned) none() bool { return len(u.files)+len(u.lost) == 0 && !u.unknown }

// commits: said (", in one commit") where that is true of every file; ""
// where one is in no commit or git couldn't say, which note tells.
func (u unversioned) commits(said string) string {
	if u.none() {
		return said
	}
	return ""
}

// unversionedShown: this many files are named, the rest counted.
const unversionedShown = 10

// note: the line a write's answer ends with; "" for none.
func (u unversioned) note() string {
	said := ""
	if len(u.lost) > 0 {
		said = "\nNote: git doesn't track " + shownFiles(u.lost) + ", so undoing this undo doesn't bring back what it took away there."
	}
	switch {
	case u.unknown:
		return said + "\nNote: git couldn't say whether it ignores what was written, so it isn't known whether a version of it is kept."
	case len(u.files) == 0:
		return said
	}
	return said + "\nNote: git ignores " + shownFiles(u.files) + " (.gitignore), so Zonewiki keeps no version of what is written there: " +
		"text overwritten or deleted there can't be brought back."
}

// shownFiles: files named, those past unversionedShown counted.
func shownFiles(files []string) string {
	shown := strings.Join(files[:min(len(files), unversionedShown)], ", ")
	if more := len(files) - unversionedShown; more > 0 {
		shown += fmt.Sprintf(" and %d more", more)
	}
	return shown
}

// deleted: what delete_page says of a way back. seen: who deletes sees the
// page's history (SeesPast), else (an admin outside the main space, of the
// wiki's guide) Deleted Pages doesn't show it to them.
func (u unversioned) deleted(seen bool) string {
	switch {
	case len(u.files) > 0:
		return " Its text can't be restored: git ignores the page (.gitignore), or it lies in a git repository of its own, so Zonewiki kept no version of that text."
	case !seen:
		return " It can be restored from Deleted Pages (the wiki's history) only by who is in the main space."
	}
	return " It can be restored from Deleted Pages (the wiki's history)."
}
