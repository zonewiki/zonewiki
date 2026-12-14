// Where the guides are, as the store lists them: the guides in a folder
// (GuidesIn), the folders holding one (GuidedFolders), and the names the
// guide readings give their files (GuideFile, GuidePull), for what the
// MCP tools give of them (mcpguides.go); what a guide is, access's
// guides.go.

package content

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
	"zonewiki/internal/storage"
)

// GuidesIn: the slugs of the guides directly in folder ("" the top): a
// folder's AGENTS.md or CLAUDE.md in any case, at the top the page
// wiki-guide first (access.GuideAtTop), the others sorted; pages the
// store lists (a link is none). An error where it couldn't list them all,
// never "no guide"; none, and no error, for a folder not there.
func (cn *Content) GuidesIn(folder string) ([]string, error) {
	var first, files []string
	err := cn.PageStore().Names(context.Background(), storage.In(folder), func(slug string) bool {
		name := path.Base(slug) + ".md"
		switch {
		case folder == "" && strings.EqualFold(name, access.GuideSlug+".md"):
			first = append(first, slug)
		case access.GuideFiles[strings.ToLower(name)]:
			files = append(files, slug)
		}
		return true
	})
	if err != nil {
		return nil, err
	}
	slices.Sort(first)
	slices.Sort(files)
	return append(first, files...), nil
}

// GuidedFolders: the folders holding a guide of their own (GuidesIn), the
// top ("") first, the others in the order a walk of the folders meets
// them. An error where the store couldn't list every page, with what it
// found where it is a storage.Skipped (a folder it couldn't read: a list
// shown keeps what it was handed), none with any other.
func (cn *Content) GuidedFolders() ([]string, error) {
	seen := map[string]bool{}
	err := cn.PageStore().Names(context.Background(), storage.Whole(), func(slug string) bool {
		folder, name := "", slug
		if i := strings.LastIndex(slug, "/"); i >= 0 {
			folder, name = slug[:i], slug[i+1:]
		}
		if access.GuideFiles[strings.ToLower(name)+".md"] || folder == "" && access.GuideAtTop(name+".md") {
			seen[folder] = true
		}
		return true
	})
	if err != nil && !storage.OnlySkipped(err) {
		return nil, err
	}
	return slices.SortedFunc(maps.Keys(seen), func(a, b string) int {
		return slices.Compare(strings.Split(a, "/"), strings.Split(b, "/"))
	}), err
}

// GuideFile: the name the guide readings (access.GuideReading) give the
// page slug's file: in the wiki's folder, whether or not a file is there.
func (cn *Content) GuideFile(slug string) string {
	return filepath.Join(cn.WikiRoot(), filepath.FromSlash(slug)+".md")
}

// GuidePull: the file a line "@spec" in the guide file pulls in
// (access.PullTarget), and the page it is (its slug); not ok where the
// line pulls nothing or nothing that could be a page's file.
func (cn *Content) GuidePull(file, spec string) (target, slug string, ok bool) {
	root := cn.WikiRoot()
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
func (cn *Content) GuideText(slug string) (text string, there bool, err error) {
	text, _, err = cn.PageStore().Read(context.Background(), slug)
	switch {
	case errors.Is(err, storage.ErrNotExist) || storage.NoPageFile(err):
		return "", false, nil
	case err != nil:
		return "", false, err
	}
	return text, true, nil
}
