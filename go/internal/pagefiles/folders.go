// A folder's listing as its asker finds it (FolderList, FolderPage):
// its types, a page's summary line and the pages' order; the listing
// itself is package wiki's folders.go.

package pagefiles

import (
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
// (PageSummary) and when it was last changed on disk.
type FolderPage struct {
	Slug, Title, Summary string
	Edited               time.Time
}

// SortFolderPages: the folder's index first, then by title A–Z, or by
// last edit, newest first (byEdit), a tie by title.
func SortFolderPages(pages []FolderPage, index string, byEdit bool) {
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

// PageSummary: the line a folder shows under a page's title: its
// frontmatter's tldr, or else the first line of its text below the title
// that is no heading, fence, table, rule or embed, without its markdown,
// at most 200 characters.
func PageSummary(content string) string {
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
