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
// store keeps for itself: not empty, no leading "/", no backslash, no
// empty, "." or ".." part, and not in .zone or .git. Every store refuses
// any other name, whatever its NameRules say.
func CleanRel(rel string) bool {
	if rel == "" || strings.HasPrefix(rel, "/") || strings.ContainsRune(rel, '\\') || path.Clean(rel) != rel {
		return false
	}
	first, _, _ := strings.Cut(rel, "/")
	if first == ".zone" || first == ".git" {
		return false
	}
	for part := range strings.SplitSeq(rel, "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	return true
}
