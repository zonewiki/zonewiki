// A folder's listing (docs/spec/navigation.md, The folder view): the
// pages in a folder the request finds, and its subfolders with how many
// of those each holds, read from the page list the search modal reads.

package wiki

import (
	"os"
	"path"
	"sort"
	"strings"
	"time"
	"zonewiki/internal/mdtext"
)

// FolderAsk: what ListFolder is asked for: the whole subtree's pages, not
// only those straight in the folder (Deep), sorted by last edit, newest
// first, not by title (ByEdit).
type FolderAsk struct{ Deep, ByEdit bool }

// FolderList: a folder as its asker finds it (ListFolder).
type FolderList struct {
	Folder  string      // the folder, "" for the wiki's top
	Folders []Subfolder // A–Z
	Pages   []FolderPage
}

// Subfolder: a folder in a listed one, by its name and path, with the
// pages its asker finds in it and below.
type Subfolder struct {
	Name, Path string
	Pages      int
}

// FolderPage: a listed page: its title, the line that says what it is
// (pageSummary) and when it was last changed on disk.
type FolderPage struct {
	Slug, Title, Summary string
	Edited               time.Time
}

// ListFolder: the folder's pages that rq finds (HiddenPage: sharing mode
// too) and that are in the space whose folder holds it, so the main
// space's top leaves spaces/ out and spaces/ itself is none; its index
// first, the others by title or as ask says. Subfolders come from those
// pages alone, so no folder's name or count comes from a page hidden from
// rq. ok false where rq finds nothing there: a folder that isn't, or
// whose every page is hidden, alike.
func (wk *Wiki) ListFolder(rq *Req, folder string, ask FolderAsk) (FolderList, bool) {
	out := FolderList{Folder: folder}
	prefix := folder + "/"
	if folder == "" {
		prefix = ""
	}
	space := wk.PlaceOf(prefix + "x")
	counts := map[string]int{}
	for _, p := range rq.PageFiles(wk) {
		rest, in := strings.CutPrefix(p.Slug, prefix)
		if !in || !space.Lists(wk.PlaceOf(p.Slug)) || wk.HiddenPage(rq, p.Slug) {
			continue
		}
		sub, _, deeper := strings.Cut(rest, "/")
		if deeper {
			counts[sub]++
			if !ask.Deep {
				continue
			}
		}
		if page, ok := wk.folderPage(p); ok {
			out.Pages = append(out.Pages, page)
		}
	}
	for name, n := range counts {
		out.Folders = append(out.Folders, Subfolder{Name: name, Path: prefix + name, Pages: n})
	}
	sort.Slice(out.Folders, func(i, j int) bool { return out.Folders[i].Name < out.Folders[j].Name })
	sortFolderPages(out.Pages, prefix+"index", ask.ByEdit)
	return out, len(out.Pages)+len(out.Folders) > 0
}

// FoundFolder: the deepest of the folder dir and the folders it is in
// where rq finds a page, as ListFolder finds it (of that folder's space,
// HiddenPage not); ok false for none. It walks those folders alone, not
// the wiki's page list (a new page's editor asks it), up to the first page
// found. dir "" is the wiki's top: a page of the main space found anywhere.
func (wk *Wiki) FoundFolder(rq *Req, dir string) (found string, ok bool) {
	for f := dir; f != "."; f = path.Dir(f) {
		space := wk.PlaceOf(path.Join(f, "x"))
		wk.walkPages(f, func(p PageFile) bool {
			ok = space.Lists(wk.PlaceOf(p.Slug)) && !wk.HiddenPage(rq, p.Slug)
			return !ok
		}, nil)
		if ok || f == "" {
			return f, ok
		}
	}
	return "", false
}

// folderPage: p as a folder lists it; ok false for a page gone meanwhile.
func (wk *Wiki) folderPage(p PageFile) (FolderPage, bool) {
	st, err := os.Stat(p.Path)
	if err != nil {
		return FolderPage{}, false
	}
	e := wk.pageMetaEntryOf(p.Path, p.Slug)
	return FolderPage{Slug: p.Slug, Title: e.title, Summary: wk.folderSummary(p, e), Edited: st.ModTime()}, true
}

// folderSummary: e's summary, worked out from p's file when e has none yet
// and kept in the cache's entry, as long as that is still e (the same
// mtime) and the file wasn't changed since it was read: a summary of older
// text never goes on a newer entry. A file that can't be read gives none,
// kept nowhere.
func (wk *Wiki) folderSummary(p PageFile, e pageMetaEntry) string {
	if e.summarized {
		return e.summary
	}
	b, err := os.ReadFile(p.Path)
	if err != nil {
		return ""
	}
	summary := strings.Clone(pageSummary(Newlines(strings.ToValidUTF8(string(b), "�"))))
	st, err := os.Stat(p.Path)
	if err != nil || !st.ModTime().Equal(e.mtime) {
		return summary
	}
	wk.metaMu.Lock()
	defer wk.metaMu.Unlock()
	if cached, ok := wk.metaCache[p.Slug]; ok && cached.mtime.Equal(e.mtime) {
		cached.summary, cached.summarized = summary, true
		wk.metaCache[p.Slug] = cached
	}
	return summary
}

// sortFolderPages: the folder's index first, then by title A–Z, or by
// last edit, newest first (byEdit), a tie by title.
func sortFolderPages(pages []FolderPage, index string, byEdit bool) {
	sort.SliceStable(pages, func(i, j int) bool {
		a, b := pages[i], pages[j]
		switch {
		case (a.Slug == index) != (b.Slug == index):
			return a.Slug == index
		case byEdit && !a.Edited.Equal(b.Edited):
			return a.Edited.After(b.Edited)
		}
		return strings.ToLower(a.Title) < strings.ToLower(b.Title)
	})
}

// pageSummary: the line a folder shows under a page's title: its
// frontmatter's tldr, or else the first line of its text below the title
// that is no heading, fence, table, rule or embed, without its markdown,
// at most 200 characters.
func pageSummary(content string) string {
	meta, body := mdtext.ParseFrontmatter(content)
	if meta.Tldr != "" {
		return mdtext.RunePrefix(meta.Tldr, 200)
	}
	for _, line := range strings.Split(mdtext.StripH1(body), "\n") {
		line = strings.TrimSpace(line)
		line = strings.TrimSpace(strings.TrimLeft(line, "->*+ "))
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "```") || strings.HasPrefix(line, "~~~") ||
			strings.HasPrefix(line, "|") || strings.HasPrefix(line, "[[tasks:") || strings.HasPrefix(line, "$$") {
			continue
		}
		return mdtext.RunePrefix(mdtext.PlainHeading(line), 200)
	}
	return ""
}
