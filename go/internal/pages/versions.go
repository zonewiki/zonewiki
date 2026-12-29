// A page's versions as its history shows them (Version history in
// docs/spec/rendering.md), read from the wiki's history
// (storage.History's TextAt): a version's text and path, and whether the
// newest is what the page holds; what a version changed (VersionDiff),
// and a page's changes over several versions (DiffRange).

package pages

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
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
func (pg *Pages) VersionText(ctx context.Context, path string, entries []history.GitEntry, sha string) (text string, deleted, ok bool, err error) {
	i := history.VersionIndex(entries, sha)
	if i < 0 {
		return "", false, false, nil
	}
	v, rel := entries[i].Sha.ID, entries[i].Path
	_, h, err := pg.HistoryOfRel(rel)
	if errors.Is(err, storage.ErrNotExist) {
		return "", false, false, nil // a file in no store: no version has it
	} else if err != nil {
		return "", false, false, err
	}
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
func (pg *Pages) VersionPath(path string, entries []history.GitEntry, sha string) string {
	if i := history.VersionIndex(entries, sha); i >= 0 {
		return filepath.Join(pg.Cfg.Data, filepath.FromSlash(entries[i].Path))
	}
	return path
}

// IsCurrent: the newest commit is what the page slug holds now (no edits
// on disk since, not deleted); an error where the history or the page
// couldn't be read, never false in its place, which says that the page has
// changes in no version. A page that isn't there, or a newest version that
// removed it, is false.
func (pg *Pages) IsCurrent(ctx context.Context, slug string, entries []history.GitEntry) (bool, error) {
	if len(entries) == 0 {
		return false, nil
	}
	current, err := pg.holdsVersion(ctx, slug, entries[0])
	if errors.Is(err, storage.ErrNotExist) {
		return false, nil
	}
	return current, err
}

// holdsVersion: whether the page slug's text is the version e's;
// storage.ErrNotExist where either has none.
func (pg *Pages) holdsVersion(ctx context.Context, slug string, e history.GitEntry) (bool, error) {
	_, h, err := pg.HistoryOfRel(e.Path)
	if err != nil {
		return false, err
	}
	text, err := pg.ReadPage(ctx, slug)
	if err != nil {
		return false, err
	}
	old, err := h.TextAt(ctx, e.Sha.ID, e.Path)
	return err == nil && old == text, err
}

// VersionDiff: what the version sha (a prefix) of a page (path, its
// entries: PageLog) changed in it: its file at that commit against its
// name before, where the commit moved it, so a move is seen as one. An
// error where the history couldn't give it, never "" in its place, which
// is a version that changed nothing; storage.ErrNoVersion for a sha none
// of entries is.
func (pg *Pages) VersionDiff(ctx context.Context, path string, entries []history.GitEntry, sha string) (string, error) {
	i := history.VersionIndex(entries, sha)
	if i < 0 {
		return "", storage.ErrNoVersion
	}
	to := pg.VersionPath(path, entries, sha)
	from := to
	if i+1 < len(entries) {
		from = filepath.Join(pg.Cfg.Data, filepath.FromSlash(entries[i+1].Path))
	}
	return pg.diffOf(ctx, storage.DiffAsk{To: entries[i].Sha.ID}, from, to)
}

// DiffRange: what changed in a page from the commit from to the commit
// to, as one patch: its file then (fromPath) against its file at to
// (toPath), which a move in between makes two names; an error where the
// history couldn't give it.
func (pg *Pages) DiffRange(ctx context.Context, from, to, fromPath, toPath string) (string, error) {
	return pg.diffOf(ctx, storage.DiffAsk{From: storage.Version(from), To: storage.Version(to)}, fromPath, toPath)
}

// diffOf: the history's diff ask of the files at fromPath and toPath (in
// the wiki's folder), trimmed; an error, which names the file, where the
// history couldn't give it.
func (pg *Pages) diffOf(ctx context.Context, ask storage.DiffAsk, fromPath, toPath string) (string, error) {
	var ok, ok2 bool
	ask.FromRel, ok = pg.WikiRel(fromPath)
	ask.ToRel, ok2 = pg.WikiRel(toPath)
	if !ok || !ok2 {
		return "", fmt.Errorf("the diff of %s: not a file of the wiki", toPath)
	}
	_, h, err := pg.HistoryOfRel(ask.ToRel) // FromRel's too: a move never leaves its store
	var d string
	if err == nil {
		d, err = h.Diff(ctx, ask)
	}
	if err != nil {
		return "", fmt.Errorf("the diff of %s at %s couldn't be read: %w", ask.ToRel, ask.To, err)
	}
	return strings.TrimSpace(d), nil
}

// TextBefore: the text of the file rel as the version v has it, "" where
// v has no such file (storage.ErrNotExist: nothing before); an error
// where the history couldn't read it (a damaged object, git failing),
// never "" in its place.
func (pg *Pages) TextBefore(v, rel string) (string, error) {
	_, h, err := pg.HistoryOfRel(rel)
	var text string
	if err == nil {
		text, err = h.TextAt(context.Background(), storage.Version(v), rel)
	}
	if errors.Is(err, storage.ErrNotExist) {
		return "", nil
	}
	return text, err
}
