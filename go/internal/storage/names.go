// The name rules a store holds on every method: what a page's slug may be,
// handed to the store when it is opened (NameRules), and the rule every
// store holds beside them, whatever they say (CleanRel).

package storage

import (
	"path"
	"strings"
)

// NameRules: what a page's slug and a file's rel may be, handed to a store
// when it is opened, so that it applies exactly what the wiki applies
// above it (access's name rules) and the two cannot drift. A nil rule
// refuses every name. The store applies them on every method: a name they
// refuse is not there to a read and no page of a listing.
type NameRules struct {
	Page func(slug string) bool
	File func(rel string) bool
}

// folderProbe: the page name a folder is judged by: a folder passes where
// a page directly in it could (FolderOK).
const folderProbe = "page"

// PageOK: slug is a clean rel (CleanRel) and Page accepts it.
func (r NameRules) PageOK(slug string) bool {
	return CleanRel(slug) && r.Page != nil && r.Page(slug)
}

// FolderOK: folder ("" the top) is one a page may lie in: the top, or a
// clean rel such that a page directly in it passes Page (no "_" or "."
// folder on the way, a "~" only where the users' folders have it).
func (r NameRules) FolderOK(folder string) bool {
	return folder == "" || r.PageOK(folder+"/"+folderProbe)
}

// CleanRel: rel is a clean slash path inside the wiki and not in what the
// store or the file system keeps for itself: not empty, no leading "/", no
// backslash, no empty, "." or ".." part, and no part that is .zone or .git
// (at any depth: a repository below the top is git's too) or a file
// system's own folder (fsFolders), in any case (a file system that folds
// case reads .GIT as .git). Every store refuses any other name, whatever
// its NameRules say: a folder of these is never walked into, nor read.
func CleanRel(rel string) bool {
	if rel == "" || strings.HasPrefix(rel, "/") || strings.ContainsRune(rel, '\\') || path.Clean(rel) != rel {
		return false
	}
	for part := range strings.SplitSeq(rel, "/") {
		if part == "" || part == "." || part == ".." || strings.EqualFold(part, ".zone") || strings.EqualFold(part, ".git") || fsFolder(part) {
			return false
		}
	}
	return true
}

// fsFolders: the folders a file system makes for itself at its top, which
// a wiki's folder (or one in it) that is a file system's top holds and the
// server may not list (lost+found is root's): no page lies in them.
var fsFolders = []string{"lost+found", "System Volume Information", "$RECYCLE.BIN"}

// fsFolder: part is one of fsFolders, in any case.
func fsFolder(part string) bool {
	for _, f := range fsFolders {
		if strings.EqualFold(part, f) {
			return true
		}
	}
	return false
}
