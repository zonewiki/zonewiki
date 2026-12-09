// The page paths: SafePath, the file a slug names when it is a page the
// wiki may open, and the walk of the wiki's pages (IterPages, SortedPages)
// that skips what SafePath refuses. Access's: who sees what is asked of
// the files they say are pages.

package access

import (
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
)

// SafePath is the page's file when it is inside the wiki and not in a
// folder IterPages skips (_assets, _tasks, .leaf, .git …: no pages there,
// so no route reads or writes a .md file there); "" otherwise.
//
// It is the file the slug names and no other, so that what a route opens
// is what PlaceOf judged (the slug, cleaned): nothing on the way to it is
// a symlink (a link would take a shared page's name to another user's
// page, or out of the wiki: a link is no page, as IterPages skips it), and
// the file system reads the name as it is written: no '\', which Windows
// takes for a folder's end, no name ending in '.' or ' ', which it drops,
// no ':' and none of its devices' names (pagefiles.PagePart), and no short 8.3 name or other case that it would find
// another folder by (the path resolved is the path asked for).
//
// Nor for a "~" anywhere but first in a user's folder in spaces/
// (UserMarkPlaced), where mdtext.ToSlug keeps it and nowhere else, and for
// a name with a control character or a backslash
// (mdtext.BadNameRune) or a double quote at its start: a line break in a
// name started a commit message's next line, where git reads trailers
// ("Assistant: Claude"), and git quotes such a name where it lists files
// (cleanPath hides it).
func (ac *Access) SafePath(slug string) string {
	if strings.HasPrefix(slug, "/") || strings.HasPrefix(slug, `"`) || strings.ContainsFunc(slug, mdtext.BadNameRune) {
		return ""
	}
	clean := path.Clean(slug)
	if !place.UserMarkPlaced(clean) {
		return ""
	}
	parts := strings.Split(clean, "/")
	for i, part := range parts {
		if part == ".." || !pagefiles.PagePart(part) || i < len(parts)-1 && (strings.HasPrefix(part, "_") || strings.HasPrefix(part, ".")) {
			return ""
		}
	}
	target := filepath.Join(ac.WikiRoot(), filepath.FromSlash(clean+".md"))
	if pagefiles.ResolvePath(target) != target {
		return ""
	}
	// A link that leads nowhere resolves to itself: a write would go through it.
	if st, err := os.Lstat(target); err == nil && st.Mode()&fs.ModeSymlink != 0 {
		return ""
	}
	return target
}

// WikiRoot: the wiki's folder, its symlinks followed (cfg.Data is so from
// the start, but a test may set another), which SafePath finds pages in;
// kept in wikiRoots.
func (ac *Access) WikiRoot() string {
	ac.wikiRoots.Lock()
	defer ac.wikiRoots.Unlock()
	if ac.wikiRoots.data != ac.Cfg.Data || ac.wikiRoots.root == "" {
		ac.wikiRoots.data, ac.wikiRoots.root = ac.Cfg.Data, pagefiles.ResolvePath(ac.Cfg.Data)
	}
	return ac.wikiRoots.root
}

// IterPages lists every page, skipping _* folders (assets, the tasks) and
// hidden ones (.zone, .git), which it doesn't walk into, and what SafePath
// opens no page by: a symlink (to a file or a folder; whoever reads the
// list reads its files), a name the file system wouldn't read as written,
// a "~" anywhere but first in a user's folder (UserMarkPlaced).
func (ac *Access) IterPages() []pagefiles.PageFile {
	ac.PageWalks.Add(1)
	var out []pagefiles.PageFile
	ac.WalkPages("", func(p pagefiles.PageFile) bool { out = append(out, p); return true }, nil)
	return out
}

// WalkPages: IterPages' walk, each page handed to page, which answers
// false to end it; and, when marked isn't nil, what it skips for a "~"
// alone (UserMarkPlaced) handed to marked, by its path as on disk: a
// page's file, or a folder's (with "/") that holds a page, nothing in it
// besides (StrayMarks). A folder under ("" none) keeps it to the pages in
// that folder and below, going into no other, the folders it is in judged
// as on the whole walk.
func (ac *Access) WalkPages(under string, page func(pagefiles.PageFile) bool, marked func(rel string)) {
	root := ac.Cfg.Data
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == root || d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			return pagefiles.WalkPagesFolder(p, rel, d.Name(), under, marked)
		}
		return pagefiles.WalkPagesFile(p, rel, d.Name(), under, page, marked)
	})
}

// SortedPages: every page of the wiki (IterPages), by slug, whoever may see
// it: what shows them to someone asks first (CanSee).
func (ac *Access) SortedPages() []pagefiles.PageFile { return pagefiles.SortPages(ac.IterPages()) }
