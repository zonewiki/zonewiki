// What a version holds and did, read for the layers above from the git
// store's History (storage.History), as the store's own git read it
// before (B6.4a2b): a file as a version has it (GitShow, GitBlob), the
// files a version changed or moved (CommitChanges, CommitsChanges,
// CommitsRenames, RenamedTo), the latest versions (LatestShas,
// NewestFirst), a file's latest versions (HistoryOf, HistorySince,
// OldestCommit) and a version's diff (gitDiff, GitDiffRange). Each asks
// within GitTimeout (history) and answers ok false (or an error, or none
// where its callers took none for "couldn't say" before) where the
// history couldn't say.

package store

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"zonewiki/internal/history"
	"zonewiki/internal/storage"
)

// historyAt: the wiki's history (history), and the version rev
// (commitRev's) names in it (versionOf); ok false where rev names none
// or the history couldn't say. cancel ends ctx; nil where ok is false.
func (st *Store) historyAt(rev string) (h storage.History, ctx context.Context, v storage.Version, cancel context.CancelFunc, ok bool) {
	if !commitRev(rev) {
		return nil, nil, "", nil, false
	}
	h, ctx, cancel, err := st.history()
	if err != nil {
		return nil, nil, "", nil, false
	}
	if v, ok = versionOf(ctx, h, rev); !ok {
		cancel()
		return nil, nil, "", nil, false
	}
	return h, ctx, v, cancel, true
}

// GitShow: a file (its path) as the commit sha (commitRev's) has it, its
// line ends "\n"; ok false where it hasn't, or the history couldn't say.
func (st *Store) GitShow(sha, path string) (string, bool) {
	rel, ok := st.WikiRel(path)
	if !ok {
		return "", false
	}
	h, ctx, v, cancel, ok := st.historyAt(sha)
	if !ok {
		return "", false
	}
	defer cancel()
	text, err := h.TextAt(ctx, v, rel)
	return text, err == nil
}

// GitBlob: the file rel (relative to the wiki) as a commit has it, byte
// for byte (ok false when it hasn't, or the history couldn't say): an
// upload put back as it was. Not GitShow, which makes line ends "\n".
func (st *Store) GitBlob(sha, rel string) ([]byte, bool) {
	h, ctx, v, cancel, ok := st.historyAt(sha)
	if !ok {
		return nil, false
	}
	defer cancel()
	f, err := h.OpenAt(ctx, v, rel)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	b, err := io.ReadAll(f)
	return b, err == nil
}

// filesOf: c's files as the store's callers take them, as git lists them
// without finding renames: a move a removal of its old name and an
// addition of its new one, each file once (a merge's: the first parent's
// word on it), in the order of their names (a merge's: by parent).
func filesOf(c storage.Change) []FileChange {
	var out []FileChange
	listed := map[string]bool{}
	add := func(rel string, how storage.How) {
		if !listed[rel] {
			listed[rel] = true
			out = append(out, FileChange{Path: rel, Kind: byte(how)})
		}
	}
	for _, f := range c.Files {
		if f.How == storage.Moved {
			add(f.From, storage.Removed)
			f.How = storage.Added
		}
		add(f.Rel, f.How)
	}
	if len(c.Parents) < 2 {
		slices.SortStableFunc(out, func(a, b FileChange) int { return strings.Compare(a.Path, b.Path) })
	}
	return out
}

// CommitChanges: every file the commit changed, with how (a rename is a
// deletion and an addition; a merge changed none); none where the history
// couldn't say (its callers refuse a commit of no files).
func (st *Store) CommitChanges(sha string) []FileChange {
	h, ctx, v, cancel, ok := st.historyAt(sha)
	if !ok {
		return nil
	}
	defer cancel()
	c, err := h.Change(ctx, v)
	if err != nil || len(c.Parents) > 1 {
		return nil
	}
	return filesOf(c)
}

// CommitsChanges and CommitsRenames keep their one git for all the
// commits until B6.4b1b: storage.History reads one Change a call, and a
// page history asks for every version of the page (400 versions: 12 ms
// in one git, 5 s one Change at a time).

// CommitsChanges: the files each of the commits shas changed, by sha, from
// one git (diff-tree --stdin; -z: a commit's sha, then each file's letter
// and name): of a merge those it changed against each of its parents
// (-m), each file once. A commit git didn't answer for (a failed call, an
// empty commit) has none: its files aren't known, and whoever asks what
// it says is told in Zonewiki's words (PastSeer.split).
func (st *Store) CommitsChanges(shas []string) map[string][]FileChange {
	out := map[string][]FileChange{}
	if len(shas) == 0 {
		return out
	}
	r := st.RunGitIn(history.GitTimeout, strings.Join(shas, "\n")+"\n", "diff-tree", "--stdin", "--root", "-m", "-r", "--name-status", "--no-renames", "-z")
	if r.Code != 0 {
		return out
	}
	parts := strings.Split(r.Stdout, "\x00")
	sha := ""
	listed := map[string]map[string]bool{} // by sha, its files listed
	for i := 0; i < len(parts); i++ {
		switch p := strings.TrimSpace(parts[i]); {
		case p == "":
		case history.ShaRE.MatchString(p) && len(p) >= 40:
			sha = p
			if listed[sha] == nil {
				listed[sha] = map[string]bool{}
			}
		case i+1 < len(parts) && sha != "":
			if path := parts[i+1]; !listed[sha][path] {
				listed[sha][path] = true
				out[sha] = append(out[sha], FileChange{Path: path, Kind: p[0]})
			}
			i++
		}
	}
	return out
}

// CommitsRenames: what each of the commits shas renamed, old → new path,
// as git finds renames against a commit's first parent, asked of one git
// (the commits on its standard input); none for a commit git didn't
// answer, or that isn't a commit's id (not asked).
func (st *Store) CommitsRenames(shas []string) map[string]map[string]string {
	got := map[string]map[string]string{}
	var asked []string
	for _, sha := range shas {
		if history.ShaRE.MatchString(sha) {
			asked = append(asked, sha)
		}
	}
	if len(asked) == 0 {
		return got
	}
	out := st.ownDiff(strings.Join(asked, "\n")+"\n", "diff-tree", "--no-textconv", "--no-ext-diff", "--stdin", "--root", "-M", "-r", "--name-status", "-z").Stdout
	f := strings.Split(strings.TrimSuffix(out, "\x00"), "\x00")
	at := ""
	for i := 0; i < len(f); i++ {
		switch p := strings.TrimSpace(f[i]); {
		case history.ShaRE.MatchString(p) && len(p) >= 40: // the commit
			at = p
		case strings.HasPrefix(p, "R") && i+2 < len(f) && at != "":
			if got[at] == nil {
				got[at] = map[string]string{}
			}
			got[at][f[i+1]] = f[i+2]
			i += 2
		default:
			i++
		}
	}
	return got
}

// RenamedTo: which file commit sha renamed to make rel (the history's
// moves; "": none), and the lines the rename added and deleted (0 for a
// binary file); an error where the history couldn't say.
func (st *Store) RenamedTo(sha, rel string) (added, deleted int, old string, err error) {
	if !history.ShaRE.MatchString(sha) {
		return 0, 0, "", errors.New("not a commit: " + sha)
	}
	h, ctx, cancel, err := st.history()
	if err != nil {
		return 0, 0, "", err
	}
	defer cancel()
	var c storage.Change
	err = h.Log(ctx, storage.LogAsk{Rel: rel, Upto: storage.Version(sha), Max: 1, Files: true, Moves: true, Lines: true}, func(got storage.Change) bool {
		c = got
		return false
	})
	if err != nil || !strings.HasPrefix(string(c.ID), sha) {
		return 0, 0, "", err
	}
	for _, f := range c.Files {
		if f.Rel == rel && f.How == storage.Moved {
			return max(f.Added, 0), max(f.Deleted, 0), f.From, nil
		}
	}
	return 0, 0, "", nil
}

// versionsOf: the ids of the versions ask picks, newest first; an error
// where the history couldn't say.
func (st *Store) versionsOf(ask storage.LogAsk) (ids []string, err error) {
	h, ctx, cancel, err := st.history()
	if err != nil {
		return nil, err
	}
	defer cancel()
	err = h.Log(ctx, ask, func(c storage.Change) bool {
		ids = append(ids, string(c.ID))
		return true
	})
	if err != nil {
		return nil, err
	}
	return ids, nil
}

// lastCommitsOf: the n latest commits that changed the file (relative to
// the wiki), newest first; not across renames; none where the history
// couldn't say (the undo then finds none of its commits the file's last).
func (st *Store) lastCommitsOf(rel string, n int) []string {
	if n < 1 {
		return nil
	}
	ids, _ := st.versionsOf(storage.LogAsk{Rel: rel, Max: n})
	return ids
}

// HistorySince: for every file, the commits from oldest (it included; ""
// or one with no parent: from the first) to HEAD that changed it, newest
// first. A file's lastCommitsOf(rel, n) is its first n here as long as
// every commit asked about is in the range; ok false when the range holds
// a merge, which a log limited to a path simplifies and a plain one
// doesn't (then ask file by file: HistoryOf), when oldest isn't in HEAD's
// line, or the history couldn't say.
func (st *Store) HistorySince(oldest string) (history.FileHistory, bool) {
	h, ctx, cancel, err := st.history()
	if err != nil {
		return nil, false
	}
	defer cancel()
	ask := storage.LogAsk{In: storage.Whole(), Files: true}
	if oldest != "" {
		c, err := h.Change(ctx, storage.Version(oldest))
		switch {
		case err == nil && len(c.Parents) > 0:
			ask.After = c.Parents[0]
		case err != nil && !errors.Is(err, storage.ErrNoVersion):
			return nil, false
		}
	}
	fh, merge := history.FileHistory{}, false
	err = h.Log(ctx, ask, func(c storage.Change) bool {
		if merge = len(c.Parents) > 1; merge {
			return false
		}
		for _, f := range c.Files {
			fh[f.Rel] = append(fh[f.Rel], string(c.ID))
		}
		return true
	})
	if err != nil || merge {
		return nil, false
	}
	return fh, true
}

// HistoryOf: the last n commits that changed rel, as lastCommitsOf gives
// them, from h; a nil history asks the history.
func (st *Store) HistoryOf(h history.FileHistory, rel string, n int) []string {
	if h == nil {
		return st.lastCommitsOf(rel, n)
	}
	last := h[rel]
	return last[:min(n, len(last))]
}

// OldestCommit: of commits on HEAD's line, the one furthest from HEAD
// (the most versions after it); one the history doesn't know there, or
// couldn't say of, is passed over.
func (st *Store) OldestCommit(shas []string) string {
	oldest, far := "", -1
	for _, sha := range shas {
		if !history.ShaRE.MatchString(sha) {
			continue
		}
		if ids, err := st.versionsOf(storage.LogAsk{In: storage.Whole(), After: storage.Version(sha)}); err == nil && len(ids) > far {
			oldest, far = sha, len(ids)
		}
	}
	return oldest
}

// LatestShas: the wiki's n latest commits, by sha; none where the history
// couldn't say (no undo offered).
func (st *Store) LatestShas(n int) map[string]bool {
	out := map[string]bool{}
	if n < 1 {
		return out
	}
	ids, _ := st.versionsOf(storage.LogAsk{In: storage.Whole(), Max: n})
	for _, id := range ids {
		out[id] = true
	}
	return out
}

// NewestFirst: where each of the wiki's n latest commits stands among
// them, newest first, children before their parents (the history's
// order); none where the history couldn't say.
func (st *Store) NewestFirst(n int) map[string]int {
	at := map[string]int{}
	if n < 1 {
		return at
	}
	ids, _ := st.versionsOf(storage.LogAsk{In: storage.Whole(), Max: n})
	for i, id := range ids {
		at[id] = i
	}
	return at
}

// gitDiff: what a commit changed in a file (paths: its path, and its name
// before the commit where the commit renamed it, so the rename is seen as
// one); ok false where the history couldn't say.
func (st *Store) gitDiff(sha string, paths ...string) (string, bool) {
	if len(paths) == 0 || len(paths) > 2 {
		return "", false
	}
	return st.diffOf(storage.DiffAsk{To: storage.Version(sha)}, sha, paths[len(paths)-1], paths[0])
}

// GitDiffRange: what changed in a page from the commit from to the commit
// to, as one patch: its file then (fromPath) against its file now
// (toPath), which a rename in between makes two names.
func (st *Store) GitDiffRange(from, to, fromPath, toPath string) (string, bool) {
	if !commitRev(from) {
		return "", false
	}
	return st.diffOf(storage.DiffAsk{From: storage.Version(from), To: storage.Version(to)}, to, fromPath, toPath)
}

// diffOf: the history's diff ask (its To the version rev names, its From
// that of ask's From where there is one) of the files at fromPath and
// toPath, trimmed; ok false where the history couldn't give it.
func (st *Store) diffOf(ask storage.DiffAsk, rev, fromPath, toPath string) (string, bool) {
	a, ok := st.WikiRel(fromPath)
	b, ok2 := st.WikiRel(toPath)
	if !ok || !ok2 {
		return "", false
	}
	h, ctx, v, cancel, ok := st.historyAt(rev)
	if !ok {
		return "", false
	}
	defer cancel()
	if ask.To = v; ask.From != "" {
		if ask.From, ok = versionOf(ctx, h, string(ask.From)); !ok {
			return "", false
		}
	}
	ask.FromRel, ask.ToRel = a, b
	d, err := h.Diff(ctx, ask)
	return strings.TrimSpace(d), err == nil
}
