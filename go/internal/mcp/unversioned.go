// What a write's answer says where git ignores a file it writes
// (.gitignore): nothing written there is in a version, so no answer may
// promise one, or a way back (Every write is a version in
// docs/spec/mcp.md).

package mcp

import (
	"fmt"
	"slices"
	"strings"
	"zonewiki/internal/asker"
	"zonewiki/internal/oplog"
)

// unversioned: the files of a write that git ignores (Shared.GitIgnored),
// or that git couldn't say it (unknown). The zero one: every change is in
// a version, or the wiki keeps no history and promises none.
type unversioned struct {
	files   []string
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

// unversionedPages: which of the pages slugs git ignores, asked after a
// write (before a delete, which leaves nothing to ask of). One git.
func (tl *Tools) unversionedPages(slugs ...string) unversioned {
	rels := make([]string, len(slugs))
	for i, slug := range slugs {
		rels[i] = slug + ".md"
	}
	return unversionedOf(tl.wk.Shared.GitIgnored(rels...))
}

// unversionedMoves: unversionedPages of where a folder's pages went.
func (tl *Tools) unversionedMoves(moves [][2]string) unversioned {
	to := make([]string, len(moves))
	for i, m := range moves {
		to[i] = m[1]
	}
	return tl.unversionedPages(to...)
}

// and: what u or v tells.
func (u unversioned) and(v unversioned) unversioned {
	return unversioned{files: append(slices.Clone(u.files), v.files...), unknown: u.unknown || v.unknown}
}

// unversionedTags: what a tag's rename wrote that git ignores: the pages
// slugs and, where it changed tasks, the task files user writes in.
func (tl *Tools) unversionedTags(tasks int, slugs []string, user asker.Asker) unversioned {
	u := tl.unversionedPages(slugs...)
	if tasks > 0 {
		u = u.and(unversionedOf(tl.wk.Tasks.GitIgnoredWritable(user)))
	}
	return u
}

// none: every file is in a version, so far as the wiki keeps any.
func (u unversioned) none() bool { return len(u.files) == 0 && !u.unknown }

// commits: said (", in one commit") where that is true of every file; ""
// where one is in no commit or git couldn't say, which note tells.
func (u unversioned) commits(said string) string {
	if u.none() {
		return said
	}
	return ""
}

// unversionedShown: this many ignored files are named, the rest counted.
const unversionedShown = 10

// note: the line a write's answer ends with; "" for none.
func (u unversioned) note() string {
	switch {
	case u.unknown:
		return "\nNote: git couldn't say whether it ignores what was written, so it isn't known whether a version of it is kept."
	case len(u.files) == 0:
		return ""
	}
	shown := strings.Join(u.files[:min(len(u.files), unversionedShown)], ", ")
	if more := len(u.files) - unversionedShown; more > 0 {
		shown += fmt.Sprintf(" and %d more", more)
	}
	return "\nNote: git ignores " + shown + " (.gitignore), so Zonewiki keeps no version of what is written there: " +
		"text overwritten or deleted there can't be brought back."
}

// deleted: what delete_page says of a way back.
func (u unversioned) deleted() string {
	switch {
	case u.unknown:
		return " Whether it can be restored isn't known: git couldn't say whether it ignores the page."
	case len(u.files) > 0:
		return " Its text can't be restored: git ignores the page (.gitignore), so Zonewiki kept no version of that text."
	}
	return " It can be restored from Deleted Pages (the wiki's history)."
}
