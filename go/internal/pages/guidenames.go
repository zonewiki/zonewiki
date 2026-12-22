// Where the guides are, as the store lists them: the guides in a folder
// (GuidesIn), the folders holding one (GuidedFolders), and the names the
// guide readings give their files (GuideFile, GuidePull), for what the
// MCP tools give of them (mcpguides.go); what a guide is, access's
// guides.go.

package pages

import (
	"context"
	"errors"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
)

// GuidesIn: the slugs of the guides directly in folder ("" the top): a
// folder's AGENTS.md or CLAUDE.md in any case, at the top the page
// wiki-guide first (access.GuideAtTop), the others sorted; pages the
// store lists (a link is none). An error where it couldn't list them all,
// never "no guide", but for pages it skipped that can be no guide
// (guidesSkipped); none, and no error, for a folder not there.
func (pg *Pages) GuidesIn(folder string) ([]string, error) {
	var first, files []string
	l := pg.Layout()
	err := pg.PageStore().Names(context.Background(), storage.In(folder), func(slug string) bool {
		switch guideKind(l, folder, slug) {
		case 1:
			first = append(first, slug)
		case 2:
			files = append(files, slug)
		}
		return true
	})
	if err != nil && guidesSkipped(l, folder, err) {
		return nil, err
	}
	slices.Sort(first)
	slices.Sort(files)
	return append(first, files...), nil
}

// guideKind: what the page slug in folder is of its guides (GuidesIn): 2
// a folder's guide file, 1 the wiki's guide page in the main space's
// folder under the layout l (the rest of access.GuideAtTop: the top under
// OneStore, main under SpaceStores), 0 none.
func guideKind(l place.StoreLayout, folder, slug string) int {
	name := path.Base(slug) + ".md"
	switch {
	case access.GuideFiles[strings.ToLower(name)]:
		return 2
	case folder == l.MainFolder() && access.GuideAtTop(name):
		return 1
	}
	return 0
}

// guidesSkipped: the listing of folder's pages that failed with err may
// have missed a guide: true but for the store's storage.Skipped itself
// naming only pages, by their slugs, that can be none (guideKind); a
// folder it couldn't go into, an entry it doesn't name, any other error
// may hide one.
func guidesSkipped(l place.StoreLayout, folder string, err error) bool {
	sk, ok := storage.SkippedOf(err)
	if !ok || len(sk.Folders) > 0 || len(sk.Pages) != len(sk.Entries) {
		return true
	}
	return slices.ContainsFunc(sk.Pages, func(slug string) bool { return guideKind(l, folder, slug) != 0 })
}

// GuidedFolders: the folders holding a guide of their own (GuidesIn), the
// main space's own (StoreLayout.MainFolder: the whole wiki's guides)
// first, the others in the order a walk of the folders meets them. Of a
// part of the wiki that couldn't be listed there are none, unread where
// user sees such a part (Req.PagesApart); a folder the store skipped is left
// out (logged). An error where nothing could be listed.
func (pg *Pages) GuidedFolders(user access.Asker) (folders []string, unread bool, err error) {
	pages, unlisted, err := (*shared.Req)(nil).PagesApart(pg.Shared)
	if err != nil {
		return nil, false, err
	}
	seen, l := map[string]bool{}, pg.Layout()
	for _, p := range pages {
		slug := p.Slug
		folder, name := "", slug
		if i := strings.LastIndex(slug, "/"); i >= 0 {
			folder, name = slug[:i], slug[i+1:]
		}
		if guideKind(l, folder, name) != 0 {
			seen[folder] = true
		}
	}
	folders = []string{}
	top := l.MainFolder()
	if seen[top] {
		folders = append(folders, top)
		delete(seen, top)
	}
	return slices.AppendSeq(folders, slices.Values(slices.SortedFunc(maps.Keys(seen), func(a, b string) int {
		return slices.Compare(strings.Split(a, "/"), strings.Split(b, "/"))
	}))), unlisted.SeenBy(user), nil
}

// GuideFile: the name the guide readings (access.GuideReading) give the
// page slug's file: in the wiki's folder, whether or not a file is there.
func (pg *Pages) GuideFile(slug string) string {
	return filepath.Join(pg.WikiRoot(), filepath.FromSlash(slug)+".md")
}

// GuidePull: the file a line "@spec" in the guide file pulls in
// (access.PullTarget), and the page it is (its slug); not ok where the
// line pulls nothing or nothing that could be a page's file.
func (pg *Pages) GuidePull(file, spec string) (target, slug string, ok bool) {
	root := pg.WikiRoot()
	target, ok = access.PullTarget(root, file, spec)
	if !ok {
		return "", "", false
	}
	rel, inside := pagefiles.RelInside(root, target)
	slug, md := strings.CutSuffix(filepath.ToSlash(rel), ".md")
	return target, slug, inside && md
}

// GuideText: the text of the guide or page slug a guide pulls in, read
// through the store; there false where it isn't there or the path can be
// no page's file (storage.NoPageFile: a folder in its place, a file on
// the way), never an error, so a line naming one stays as written. An
// error where the store couldn't read it.
func (pg *Pages) GuideText(slug string) (text string, there bool, err error) {
	text, _, err = pg.PageStore().Read(context.Background(), slug)
	switch {
	case errors.Is(err, storage.ErrNotExist) || storage.NoPageFile(err):
		return "", false, nil
	case err != nil:
		return "", false, err
	}
	return text, true, nil
}
