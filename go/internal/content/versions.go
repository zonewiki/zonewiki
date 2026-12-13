// A page's versions as its history shows them (Version history in
// docs/spec/rendering.md), read from the wiki's history
// (storage.History's TextAt): a version's text and path, and whether the
// newest is what the page holds; what a version changed (VersionDiff),
// and a page's changes over several versions (DiffRange).

package content

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"zonewiki/internal/history"
	"zonewiki/internal/oplog"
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

// VersionDiff: what the version sha (a prefix) of a page (path, its
// entries: PageLog) changed in it: its file at that commit against its
// name before, where the commit moved it, so a move is seen as one. ok
// false for a sha none of entries is, and where the history couldn't
// give it (logged).
func (cn *Content) VersionDiff(ctx context.Context, path string, entries []history.GitEntry, sha string) (string, bool) {
	i := history.VersionIndex(entries, sha)
	if i < 0 {
		return "", false
	}
	to := cn.VersionPath(path, entries, sha)
	from := to
	if i+1 < len(entries) {
		from = filepath.Join(cn.Cfg.Data, filepath.FromSlash(entries[i+1].Path))
	}
	return cn.diffOf(ctx, storage.DiffAsk{To: storage.Version(entries[i].Sha)}, from, to)
}

// DiffRange: what changed in a page from the commit from to the commit
// to, as one patch: its file then (fromPath) against its file at to
// (toPath), which a move in between makes two names; ok false where the
// history couldn't give it (logged).
func (cn *Content) DiffRange(ctx context.Context, from, to, fromPath, toPath string) (string, bool) {
	return cn.diffOf(ctx, storage.DiffAsk{From: storage.Version(from), To: storage.Version(to)}, fromPath, toPath)
}

// diffOf: the history's diff ask of the files at fromPath and toPath (in
// the wiki's folder), trimmed; ok false where the history couldn't give
// it, said in the log.
func (cn *Content) diffOf(ctx context.Context, ask storage.DiffAsk, fromPath, toPath string) (string, bool) {
	var ok, ok2 bool
	ask.FromRel, ok = cn.WikiRel(fromPath)
	ask.ToRel, ok2 = cn.WikiRel(toPath)
	if !ok || !ok2 {
		return "", false
	}
	h, err := cn.wikiHistory()
	if err == nil {
		var d string
		if d, err = h.Diff(ctx, ask); err == nil {
			return strings.TrimSpace(d), true
		}
	}
	oplog.Logf("the diff of %s at %s couldn't be read: %v", ask.ToRel, ask.To, err)
	return "", false
}

// TextBefore: the text of the file rel as the version v has it, "" where
// v has no such file (storage.ErrNotExist: nothing before); an error
// where the history couldn't read it (a damaged object, git failing) or
// the store keeps none, never "" in its place.
func (cn *Content) TextBefore(v, rel string) (string, error) {
	h, err := cn.wikiHistory()
	if err != nil {
		return "", err
	}
	text, err := h.TextAt(context.Background(), storage.Version(v), rel)
	if errors.Is(err, storage.ErrNotExist) {
		return "", nil
	}
	return text, err
}
