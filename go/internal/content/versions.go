// A page's versions as its history shows them (Version history in
// docs/spec/rendering.md), read from the wiki's history
// (storage.History's TextAt): a version's text and path, and whether the
// newest is what the page holds. A version's diff is still the store's
// (VersionDiff).

package content

import (
	"context"
	"errors"
	"path/filepath"
	"zonewiki/internal/history"
	"zonewiki/internal/storage"
)

// VersionText: the text of the version sha (a prefix) of a page (path,
// its entries: PageLog): its file as that commit has it, or, for the
// commit that deleted it, the text it deleted (deleted true). ok false
// for a sha none of entries is (a version from before the page came into
// its space answers as one it never had), or a version with no text at
// its path nor before it. Only the history's "not in that version"
// (storage.ErrNotExist) reads as deleted in it: any other failure to read
// it (git failing, a damaged object) is an error, never the version
// before shown in its place.
func (cn *Content) VersionText(ctx context.Context, path string, entries []history.GitEntry, sha string) (text string, deleted, ok bool, err error) {
	i := history.VersionIndex(entries, sha)
	if i < 0 {
		return "", false, false, nil
	}
	h, has := storage.HistoryOf(cn.PageStore())
	if !has {
		return "", false, false, errors.New("the wiki's store keeps no history")
	}
	v, rel := storage.Version(entries[i].Sha), entries[i].Path
	text, err = h.TextAt(ctx, v, rel)
	if err == nil {
		return text, false, true, nil
	}
	if !errors.Is(err, storage.ErrNotExist) {
		return "", false, false, err
	}
	c, err := h.Change(ctx, v)
	if err != nil {
		return "", false, false, err
	}
	if len(c.Parents) == 0 {
		return "", false, false, nil
	}
	text, err = h.TextAt(ctx, c.Parents[0], rel)
	if errors.Is(err, storage.ErrNotExist) {
		return "", false, false, nil
	}
	if err != nil {
		return "", false, false, err
	}
	return text, true, true, nil
}

// VersionPath: the file's path at a commit: before a rename it had another name.
func (cn *Content) VersionPath(path string, entries []history.GitEntry, sha string) string {
	if i := history.VersionIndex(entries, sha); i >= 0 {
		return filepath.Join(cn.Cfg.Data, filepath.FromSlash(entries[i].Path))
	}
	return path
}

// IsCurrent: the newest commit is what the page slug holds now (no edits
// on disk since, not deleted); false where the history or the page
// couldn't be read (it only decides where the newest version's link
// leads).
func (cn *Content) IsCurrent(ctx context.Context, slug string, entries []history.GitEntry) bool {
	if len(entries) == 0 {
		return false
	}
	h, has := storage.HistoryOf(cn.PageStore())
	if !has {
		return false
	}
	text, err := cn.readPage(ctx, slug)
	if err != nil {
		return false
	}
	old, err := h.TextAt(ctx, storage.Version(entries[0].Sha), entries[0].Path)
	return err == nil && old == text
}
