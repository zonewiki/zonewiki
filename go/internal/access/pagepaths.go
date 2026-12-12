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
	"slices"
	"strings"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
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
	clean, ok := safeSlug(slug)
	if !ok {
		return ""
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

// safeSlug: SafePath's name rules, which ask nothing of the disk: slug
// cleaned, and whether a page may have that name. The store holds the
// wiki's pages to them on every method (pageRules), and keeps the disk's
// rules itself.
func safeSlug(slug string) (string, bool) {
	if strings.HasPrefix(slug, "/") || strings.HasPrefix(slug, `"`) || strings.ContainsFunc(slug, mdtext.BadNameRune) {
		return "", false
	}
	clean := path.Clean(slug)
	if !place.UserMarkPlaced(clean) {
		return "", false
	}
	parts := strings.Split(clean, "/")
	for i, part := range parts {
		if part == ".." || !pagefiles.PagePart(part) || i < len(parts)-1 && (strings.HasPrefix(part, "_") || strings.HasPrefix(part, ".")) {
			return "", false
		}
	}
	return clean, true
}

// pageRules: the name rules the wiki's store holds its pages to
// (PageStore): safeSlug's, for a page's slug and a file's rel alike.
var pageRules = storage.NameRules{Page: slugOK, File: slugOK}

// slugOK: safeSlug accepts slug.
func slugOK(slug string) bool { _, ok := safeSlug(slug); return ok }

// PageStore: the wiki's pages as its store keeps them (store.OpenPages),
// held to the name rules SafePath holds a slug to (pageRules) on every
// method: what content reads a page's text and lists the pages by.
func (ac *Access) PageStore() storage.Pages { return ac.Store.OpenPages(pageRules) }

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
// as on the whole walk. One of the whole wiki is counted (PageWalks).
func (ac *Access) WalkPages(under string, page func(pagefiles.PageFile) bool, marked func(rel string)) {
	if under == "" {
		ac.PageWalks.Add(1)
	}
	ac.walkPages(under, func(string) bool { return false }, page, marked, nil)
}

// WalkMainPages: WalkPages' walk of the pages in the main space's folder,
// going into no space's: not into spaces/ (HoldsFolders), where PlaceOf
// says no page is the main space's. Not counted as a walk of the whole
// wiki.
func (ac *Access) WalkMainPages(page func(pagefiles.PageFile) bool) {
	ac.walkPages("", HoldsFolders, page, nil, nil)
}

// walkPages: WalkPages, going into no folder skip names (by its path in
// the wiki), and when temp isn't nil each regular file in the folders it
// goes into whose name is a temp file's (atomicfile.IsTemp) handed to it
// by its path (StartWalk).
func (ac *Access) walkPages(under string, skip func(rel string) bool, page func(pagefiles.PageFile) bool, marked func(rel string), temp func(p string)) {
	root := ac.Cfg.Data
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == root || d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		rel, _ := filepath.Rel(root, p)
		rel = filepath.ToSlash(rel)
		if d.IsDir() && skip(rel) {
			return filepath.SkipDir
		}
		if d.IsDir() {
			return pagefiles.WalkPagesFolder(p, rel, d.Name(), under, marked)
		}
		if temp != nil && d.Type().IsRegular() && atomicfile.IsTemp(d.Name()) {
			temp(p)
			return nil
		}
		return pagefiles.WalkPagesFile(p, rel, d.Name(), under, page, marked)
	})
}

// StartWalk: the start's one walk of the wiki (counted as WalkPages'):
// StrayMarks, and the paths of the temp files in the folders IterPages
// goes into (atomicfile.IsTemp: regular files, no link, nothing in a
// hidden or Zonewiki's own folder), for the start to take away those of
// writes a kill cut off (SweepAtStart).
func (ac *Access) StartWalk() (marks, temps []string) {
	ac.PageWalks.Add(1)
	ac.walkPages("", func(string) bool { return false }, func(pagefiles.PageFile) bool { return true },
		func(rel string) { marks = append(marks, rel) }, func(p string) { temps = append(temps, p) })
	slices.Sort(marks)
	return marks, temps
}

// SortedPages: every page of the wiki (IterPages), by slug, whoever may see
// it: what shows them to someone asks first (CanSee).
func (ac *Access) SortedPages() []pagefiles.PageFile { return pagefiles.SortPages(ac.IterPages()) }
