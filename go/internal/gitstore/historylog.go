// The git store's history, its versions (storage.History, B6.4a1): where
// the repository is and how git runs in it (historyGit), Head, Log and
// Change, read from one parser of git log -z (logParse). The files of a
// version and what is not yet in one are historyread.go's. Written beside
// the wiki store's own git code (internal/store), which moves onto it in
// B6.4a2.

package gitstore

import (
	"bufio"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/storage"
)

// historyTimeout: how long one git of the history may run where ctx has
// no deadline of its own (a deadline of ctx's wins: the last change's scan
// sets a longer one).
const historyTimeout = 60 * time.Second

// versionRE: what the store hands git as a version: a commit's id or its
// start, never an option, a range or a ref's name.
var versionRE = regexp.MustCompile(`^[0-9a-f]{4,64}$`)

// handedRE: a version as a person or an assistant hands one in
// (VersionForm): a commit's id or its start of at least 7 digits, the
// short form ShortVersion shows.
var handedRE = regexp.MustCompile(`^[0-9a-f]{7,64}$`)

// VersionForm: storage.History's VersionForm: a commit's id, or its
// start of 7 hex digits or more.
func (s *Store) VersionForm(v string) bool { return handedRE.MatchString(v) }

// historyGit: git run in the wiki's repository with input on its stdin
// and env added; an error, and no git run, where the wiki's folder has no
// .git (never "no history").
func (s *Store) historyGit(ctx context.Context, input string, env []string, args ...string) (gitrepo.Result, error) {
	repo, call, err := s.historyRepo(ctx)
	if err != nil {
		return gitrepo.Result{}, err
	}
	call.Input, call.Env = input, env
	return repo.Run(ctx, call, args...), nil
}

// historyRepo: the wiki's repository and the call a history git runs
// with: historyTimeout, or no limit of its own where ctx has a deadline.
func (s *Store) historyRepo(ctx context.Context) (gitrepo.Repo, gitrepo.Call, error) {
	if err := ctx.Err(); err != nil {
		return gitrepo.Repo{}, gitrepo.Call{}, err
	}
	if _, err := os.Lstat(filepath.Join(s.root, ".git")); err != nil {
		// %v: a .git that isn't there is no file that isn't there.
		return gitrepo.Repo{}, gitrepo.Call{}, fmt.Errorf("gitstore: the wiki's repository: %v", err)
	}
	call := gitrepo.Call{Timeout: historyTimeout}
	if _, ok := ctx.Deadline(); ok {
		call.Timeout = 30 * 24 * time.Hour
	}
	// Git is handed the wiki's repository and work tree outright (root is
	// absolute, Open), so it looks for no repository: a .git it can't
	// read (a damaged HEAD) is an error, never a repository around the
	// wiki found by walking up. Not GIT_CEILING_DIRECTORIES: git ignores
	// a relative entry and splits a path at its ':'.
	env := []string{"GIT_DIR=" + filepath.Join(s.root, ".git"), "GIT_WORK_TREE=" + s.root}
	return gitrepo.Repo{Dir: s.root, Env: env}, call, nil
}

// gitFailed: the error of a git that failed.
func gitFailed(what string, r gitrepo.Result) error {
	return fmt.Errorf("gitstore: git %s failed (exit %d): %s", what, r.Code, strings.TrimSpace(r.Stderr))
}

// Head: the commit HEAD is at; "" with nil where the repository has no
// commit yet (HEAD names a branch not made, and no ref is there).
func (s *Store) Head(ctx context.Context) (storage.Version, error) {
	r, err := s.historyGit(ctx, "", nil, "rev-parse", "--verify", "-q", "HEAD^{commit}")
	if err != nil {
		return "", err
	}
	if sha := strings.TrimSpace(r.Stdout); r.Code == 0 && sha != "" {
		return storage.Version(sha), nil
	}
	if r.Code == 1 {
		sym, err := s.historyGit(ctx, "", nil, "symbolic-ref", "-q", "HEAD")
		if err != nil {
			return "", err
		}
		refs, err := s.historyGit(ctx, "", nil, "for-each-ref", "--count=1")
		if err != nil {
			return "", err
		}
		if sym.Code == 0 && refs.Code == 0 && strings.TrimSpace(refs.Stdout) == "" {
			return "", nil
		}
	}
	return "", gitFailed("rev-parse HEAD", r)
}

// resolve: the commit v names, whole; ErrNoVersion where it names none
// (git's quiet exit 1) or names an object that is no commit (a tree's or
// a blob's id), another error where git failed.
func (s *Store) resolve(ctx context.Context, v storage.Version) (string, error) {
	if !versionRE.MatchString(string(v)) {
		return "", fmt.Errorf("%q: %w", v, storage.ErrNoVersion)
	}
	r, err := s.historyGit(ctx, "", nil, "rev-parse", "--verify", "-q", "--end-of-options", string(v)+"^{commit}")
	switch {
	case err != nil:
		return "", err
	case r.Code == 0:
		return strings.TrimSpace(r.Stdout), nil
	case r.Code == 1 && strings.TrimSpace(r.Stderr) == "":
		return "", fmt.Errorf("%q: %w", v, storage.ErrNoVersion)
	}
	kind, err := s.historyGit(ctx, "", nil, "cat-file", "-t", "--end-of-options", string(v))
	if err == nil && kind.Code == 0 && strings.TrimSpace(kind.Stdout) != "commit" {
		return "", fmt.Errorf("%q is a %s: %w", v, strings.TrimSpace(kind.Stdout), storage.ErrNoVersion)
	}
	return "", gitFailed("rev-parse", r)
}

// inLine: ErrNoVersion where the commit a is not head or in head's
// history, nil where it is, another error where git failed. merge-base
// fails too where a's own object or one before it is gone, as after a
// power cut, though head's history is whole: that one is then walked
// (lineOf), and only where it can't be is it git's failure.
func (s *Store) inLine(ctx context.Context, a, head string) error {
	r, err := s.historyGit(ctx, "", nil, "merge-base", "--is-ancestor", a, head)
	if err != nil {
		return err
	} else if r.Code == 0 {
		return nil
	}
	if r.Code != 1 || strings.TrimSpace(r.Stderr) != "" {
		line, err := lineOf(head, func(args ...string) (gitrepo.Result, error) { return s.historyGit(ctx, "", nil, args...) })
		if err != nil {
			return gitFailed("merge-base", r)
		} else if line[strings.TrimSuffix(a, "^{commit}")] {
			return nil
		}
	}
	return fmt.Errorf("%s is not in %s's line: %w", a, head, storage.ErrNoVersion)
}

// lineOf: the ids of head and of every commit in its history, walked by one
// git of run, from the commits themselves: a commit graph may still name
// one whose object is gone. An error where a commit of it can't be read.
func lineOf(head string, run func(args ...string) (gitrepo.Result, error)) (map[string]bool, error) {
	r, err := run("-c", "core.commitGraph=false", "rev-list", head)
	if err != nil {
		return nil, err
	} else if r.Code != 0 {
		return nil, gitFailed("rev-list", r)
	}
	line := map[string]bool{}
	for id := range strings.Lines(r.Stdout) {
		line[strings.TrimSpace(id)] = true
	}
	return line, nil
}

// fullID: v is a commit's whole id (SHA-1's or SHA-256's), which git
// is handed as it is: no resolve before (a short one resolves first, so
// an ambiguous start is told), only after a git of it failed (failedOn).
func fullID(v storage.Version) bool {
	return (len(v) == 40 || len(v) == 64) && versionRE.MatchString(string(v))
}

// failedOn: the error of a git that failed (err) on the ids vs, handed it
// unresolved: resolve's ErrNoVersion where one of them names no commit,
// else err, git's failure (never "no version" where they all are).
func (s *Store) failedOn(ctx context.Context, err error, vs ...storage.Version) error {
	for _, v := range vs {
		if _, rerr := s.resolve(ctx, v); errors.Is(rerr, storage.ErrNoVersion) {
			return rerr
		}
	}
	return err
}

// pin: the commit v names, whole: where v is a full id, v^{commit}
// (unchecked: added to *unchecked, for failedOn), which git fails on
// where v names a tree or a blob (git's log of a tree itself walks no
// commit, exit 0); else resolve's.
func (s *Store) pin(ctx context.Context, v storage.Version, unchecked *[]storage.Version) (string, error) {
	if fullID(v) {
		*unchecked = append(*unchecked, v)
		return string(v) + "^{commit}", nil
	}
	return s.resolve(ctx, v)
}

// logRevs: the revisions a log walks, up to upto (the newest: Head) or
// before before, after after; none (and nil) where there is nothing to
// walk (no commit yet, before the first); unchecked: the full ids among
// them no git has yet found a commit (failedOn, where the log fails).
func (s *Store) logRevs(ctx context.Context, upto, after, before storage.Version) (revs []string, unchecked []storage.Version, err error) {
	if before != "" && upto != "" {
		return nil, nil, errors.New("gitstore: a log asked with both Upto and Before")
	}
	var head string
	if top := cmp.Or(before, upto); top != "" {
		head, err = s.pin(ctx, top, &unchecked)
	} else {
		var v storage.Version
		v, err = s.Head(ctx)
		head = string(v)
	}
	if err != nil || head == "" {
		return nil, nil, err
	}
	revs = []string{head}
	if before != "" {
		if revs, err = s.parentsOf(ctx, head); err != nil {
			return nil, nil, s.failedOn(ctx, err, unchecked...)
		} else if len(revs) == 0 {
			return nil, nil, nil // before the first
		}
		unchecked = nil // git found before's parents: a commit
	}
	if after != "" {
		top := unchecked
		a, err := s.pin(ctx, after, &unchecked)
		if err != nil {
			return nil, nil, err
		}
		if err := s.inLine(ctx, a, head); err != nil {
			if !errors.Is(err, storage.ErrNoVersion) {
				// Only of the top: head's history can't be walked, so after's
				// commit, if gone, may be the one it breaks off at.
				err = s.failedOn(ctx, err, top...)
			}
			return nil, nil, err
		}
		unchecked = nil // inLine found both commits
		revs = append(revs, "^"+a)
	}
	return revs, unchecked, nil
}

// parentsOf: the commit sha's parents (none for the first).
func (s *Store) parentsOf(ctx context.Context, sha string) ([]string, error) {
	r, err := s.historyGit(ctx, "", nil, "rev-parse", sha+"^@")
	if err != nil {
		return nil, err
	} else if r.Code != 0 {
		return nil, gitFailed("rev-parse", r)
	}
	return strings.Fields(r.Stdout), nil
}

// logFormat: a commit as logParse reads it: a record mark, then id,
// parents, author, email, time, the author's time (in seconds, and
// strict ISO 8601 in its offset) and message, each ended by a NUL.
const logFormat = "--format=%x1e%H%x00%P%x00%an%x00%ae%x00%ct%x00%at%x00%aI%x00%B%x00"

// logConfig: what a history git runs with whatever the repository's
// config says: no mailmap (a name's commits are its own, as written), no
// replace refs, a root commit's files shown, no log that follows a file.
var logConfig = []string{"-c", "log.mailmap=false", "-c", "log.showRoot=true", "-c", "log.follow=false", "--no-replace-objects"}

// Log: storage.History's Log; none, no error, where the wiki's folder
// has no repository and none was set up (Options.NoRepository).
func (s *Store) Log(ctx context.Context, ask storage.LogAsk, see func(storage.Change) bool) error {
	if ask.Rel == "" && ask.In.Empty() {
		return ctx.Err()
	}
	if err := s.logAskOK(ask); err != nil {
		return err
	}
	if none, err := s.opts.noRepository(); none || err != nil {
		return err // none: no version to see
	}
	revs, unchecked, err := s.logRevsOf(ctx, ask)
	if err != nil || len(revs) == 0 {
		return err
	}
	if ask.Lines && ask.Author == "" {
		return s.logCounted(ctx, ask, revs, unchecked, see)
	}
	ids, stop, err := s.logAuthors(ctx, ask, revs, unchecked)
	if stop {
		return err
	}
	var countErr error
	counted, see, err := s.logLines(ctx, ask, revs, unchecked, ids, see, &countErr)
	if err != nil {
		return err
	}
	args, env, in, apart := logArgs(ask, revs)
	keep := logKeeper(ask, in, counted.lines, see)
	var mergeErr error
	if apart {
		keep = s.mergesRead(ctx, ask.Moves, keep, &mergeErr)
	}
	keep, short := authorsKept(ask, ids, apart, keep)
	if logErr := s.logStream(ctx, env, keep, args...); logErr != nil {
		return s.logFailed(ctx, logErr, revs, unchecked)
	}
	return cmp.Or(mergeErr, countErr, short())
}

// logCounted: Log of ask over revs where Lines are counted and no Author is
// asked (a page's history), in two gits: the count's log is the only one
// that walks (lineCounts), the changes are read by the ids it gave (logOf:
// a merge's files with them).
func (s *Store) logCounted(ctx context.Context, ask storage.LogAsk, revs []string, unchecked []storage.Version, see func(storage.Change) bool) error {
	var countErr error
	counted, see, err := s.logLines(ctx, ask, revs, unchecked, nil, see, &countErr)
	if err != nil {
		return err
	}
	if err := s.logOf(ctx, counted.ids, ask.Moves, logKeeper(ask, ask.In, counted.lines, see)); err != nil {
		return err
	}
	return countErr
}

// logRevsOf: logRevs of ask's versions; HEAD itself where none pins the
// log (one git: Head only where it failed, logFailed), but for Lines of an
// Author, whose gits all walk the one commit Head gave.
func (s *Store) logRevsOf(ctx context.Context, ask storage.LogAsk) ([]string, []storage.Version, error) {
	if ask.Upto == "" && ask.After == "" && ask.Before == "" && !(ask.Lines && ask.Author != "") {
		return []string{"HEAD"}, nil, nil
	}
	return s.logRevs(ctx, ask.Upto, ask.After, ask.Before)
}

// logFailed: the error of Log's git log over revs that failed (err): told
// apart where it read nothing, by Head where revs is HEAD (headFailed),
// else by the ids unchecked (failedOn).
func (s *Store) logFailed(ctx context.Context, err error, revs []string, unchecked []storage.Version) error {
	switch {
	case !errors.Is(err, errNoneRead):
		return err
	case revs[0] == "HEAD":
		return s.headFailed(ctx, err)
	}
	return s.failedOn(ctx, err, unchecked...)
}

// headFailed: what a log of HEAD that failed having read nothing (failed)
// tells: none, no error, where the repository has no commit yet (Head
// ""); else failed, or Head's own error.
func (s *Store) headFailed(ctx context.Context, failed error) error {
	head, err := s.Head(ctx)
	switch {
	case err != nil:
		return err
	case head == "":
		return nil
	}
	return failed
}

// mergesRead: keep, handed each merge with its files against each parent
// (Changes: git's -m, each file once), which a log that chose its versions
// by git's simplified history gave none; a read that fails stops the walk,
// its error in *failed.
func (s *Store) mergesRead(ctx context.Context, moves bool, keep func(storage.Change) bool, failed *error) func(storage.Change) bool {
	return func(c storage.Change) bool {
		if len(c.Parents) > 1 {
			if *failed = s.Changes(ctx, []storage.Version{c.ID}, storage.ChangesAsk{Moves: moves}, func(m storage.Change) bool {
				c.Files = m.Files
				return true
			}); *failed != nil {
				return false
			}
		}
		return keep(c)
	}
}

// movesCounted: see, handed each change with the lines of its move to or
// from rel counted as git counts a rename (moveLines; a log of rel alone
// counts it as all added); a count that fails stops the walk, its error
// in *failed.
func (s *Store) movesCounted(ctx context.Context, env []string, rel string, see func(storage.Change) bool, failed *error) func(storage.Change) bool {
	return func(c storage.Change) bool {
		for i, f := range c.Files {
			if f.How != storage.Moved || (f.Rel != rel && f.From != rel) || len(c.Parents) == 0 {
				continue
			}
			if c.Files[i].Added, c.Files[i].Deleted, *failed = s.moveLines(ctx, env, string(c.Parents[0]), string(c.ID), f); *failed != nil {
				return false
			}
		}
		return see(c)
	}
}

// moveLines: the lines the move f added and deleted from the commit
// parent to id, as git's rename detection counts them (-1 where binary;
// 0 where git finds no rename between the two names).
func (s *Store) moveLines(ctx context.Context, env []string, parent, id string, f storage.FileChange) (added, deleted int, err error) {
	args := append(append([]string{}, logConfig...), "diff-tree", "--no-textconv", "--no-ext-diff", "-M", "-r", "--numstat", "-z", "--end-of-options", parent, id, "--", f.From, f.Rel)
	r, err := s.historyGit(ctx, "", env, args...)
	if err != nil {
		return 0, 0, err
	} else if r.Code != 0 {
		return 0, 0, gitFailed("diff-tree --numstat", r)
	}
	// -z: a rename is "added\tdeleted\t\0old\0new\0".
	toks := strings.Split(r.Stdout, "\x00")
	for i := 0; i+2 < len(toks); i++ {
		if cols := strings.SplitN(toks[i], "\t", 3); len(cols) == 3 && cols[2] == "" && toks[i+1] == f.From && toks[i+2] == f.Rel {
			return count(cols[0]), count(cols[1]), nil
		}
	}
	return 0, 0, nil
}

// logKeeper: what Log hands see of each commit git gives: only those that
// changed something in in (where no Rel was asked; for Whole() each, one
// that changed no file too, as git's log of everything lists it), lines
// counted, files dropped where not asked, until see answers false or Max
// were handed.
func logKeeper(ask storage.LogAsk, in storage.Scope, lines map[string]map[string]int, see func(storage.Change) bool) func(storage.Change) bool {
	seen := 0
	// Whole() alone, nothing left out: a Scope is compared by its value.
	whole := reflect.DeepEqual(ask.In, storage.Whole())
	return func(c storage.Change) bool {
		if ask.Rel == "" && !whole && !changesIn(c, in, ask.Fold) {
			return true
		}
		if lines != nil {
			countLines(&c, lines[string(c.ID)], ask.Rel)
		}
		if !ask.Files && !ask.Lines {
			c.Files = nil
		}
		seen++
		return see(c) && (ask.Max == 0 || seen < ask.Max)
	}
}

// askOK: nil where a history question about the file rel, or with rel ""
// the scope in, may be read: rel clean (the store's rules' CleanRel), in valid for
// any stored file; else an error that is storage.ErrBadScope.
func (s *Store) askOK(rel string, in storage.Scope) error {
	if rel != "" && !s.rules.CleanRel(rel) {
		return fmt.Errorf("%w: the file %q", storage.ErrBadScope, rel)
	} else if rel == "" {
		return in.Valid(s.rules, storage.AnyFile)
	}
	return nil
}

// logAskOK: nil where Log may read ask (askOK), and counts Lines of one
// file alone.
func (s *Store) logAskOK(ask storage.LogAsk) error {
	if err := s.askOK(ask.Rel, ask.In); err != nil {
		return err
	}
	if ask.Lines && ask.Rel == "" {
		return fmt.Errorf("gitstore: lines counted for a part of the wiki: %w", errors.ErrUnsupported)
	}
	return nil
}

// logArgs: the git log of ask over revs, the environment it runs with,
// the scope its versions are picked by (changesIn; Folded for Fold), and
// whether a merge's files are read apart (mergesRead): where the log has
// paths and files are read. Its versions are those of git's simplified
// history, as git's log of the paths lists them: -m (any --diff-merges
// that shows a merge's files) on the walk makes git walk the whole
// history, listing a merge that left the paths as one parent made them,
// and that parent's line's other versions (git 2.56). Without paths both
// walk the same, and -m reads the files in the one git.
func logArgs(ask storage.LogAsk, revs []string) (args, env []string, in storage.Scope, apart bool) {
	var paths []string
	switch in = ask.In; {
	case ask.Rel != "":
		paths = []string{"--", ask.Rel}
	case ask.Fold:
		env, in = []string{"GIT_LITERAL_PATHSPECS=0"}, in.Folded()
		paths = pathspecs(ask.In, ":(icase,literal)")
	default:
		env = []string{"GIT_LITERAL_PATHSPECS=0"}
		paths = logPathspecs(ask.In)
	}
	args = append(append([]string{}, logConfig...), "log", "-z", "--date-order", logFormat)
	if ask.Files || ask.Lines || ask.Rel == "" {
		args = append(args, "--name-status", moves(ask.Moves))
		if apart = len(paths) > 0; !apart {
			args = append(args, "--diff-merges=separate")
		}
		if ask.Files || ask.Lines {
			args = append(args, "--full-diff")
		}
	}
	args = append(append(append(args, logPicks(ask)...), "--end-of-options"), revs...)
	return append(args, paths...), env, in, apart
}

// logPathspecs: "--" and a pathspec for each of in's folders: a folder
// read deep whole, one read flat its direct files alone (so a page's log
// walks only its folder's files, not all below it); none where a part
// is the whole wiki. Magic, so git runs with GIT_LITERAL_PATHSPECS=0.
func logPathspecs(in storage.Scope) []string {
	out := []string{"--"}
	for _, f := range in.Folders() {
		switch {
		case f.Deep && f.Folder == "":
			return nil
		case f.Deep:
			out = append(out, ":(literal)"+f.Folder)
		case f.Folder == "":
			out = append(out, ":(glob)*")
		default:
			out = append(out, ":(glob)"+globEscape(f.Folder)+"/*")
		}
	}
	return out
}

// globEscape: name as git's glob pathspec matches it literally: its \,
// *, ? and [ escaped.
func globEscape(name string) string {
	var b strings.Builder
	for i := 0; i < len(name); i++ {
		if strings.IndexByte(`\*?[`, name[i]) >= 0 {
			b.WriteByte('\\')
		}
		b.WriteByte(name[i])
	}
	return b.String()
}

// authorsIDs: the commits of revs (since ask's Since) that ask's Author
// wrote or co-wrote, by two git rev-lists, as git ands an --author with a
// --grep: those whose author's address is the user's (Zonewiki's, or the
// one it wrote from 2026-10-27 to 10-31), and those whose message holds
// the user's name and address, in any case, as each co-writer's trailer
// git reads does, however it is spaced or folded (one that only quotes
// them too: LogAsk.Author). An error,
// errNoneRead in it, where either failed (logFailed tells a repository
// without a commit from a failure). In --date-order as Log's git walks: with
// a Since another order finds commits behind an older one, which that log
// leaves out.
func (s *Store) authorsIDs(ctx context.Context, ask storage.LogAsk, revs []string) (map[string]bool, error) {
	ids := map[string]bool{}
	for _, picks := range [][]string{
		{"--author=<" + ask.Author + "@zone>", "--author=<" + ask.Author + "@leaf>"},
		{"--regexp-ignore-case", "--grep=" + ask.Author + " <" + ask.Author + "@zone>"},
	} {
		args := append(append(append(append([]string{}, logConfig...), "rev-list", "--date-order", "--fixed-strings"), picks...), logPicks(ask)...)
		r, err := s.historyGit(ctx, "", nil, append(append(args, "--end-of-options"), revs...)...)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", errNoneRead, err)
		} else if r.Code != 0 {
			return nil, fmt.Errorf("%w: %w", errNoneRead, gitFailed("rev-list", r))
		}
		for _, id := range strings.Fields(r.Stdout) {
			ids[id] = true
		}
	}
	return ids, nil
}

// logAuthors: the commits Log of ask over revs may hand out by its
// Author (authorsIDs); nil where it asks none. stop where the Author has
// none, or they couldn't be read (with the error logFailed makes of it:
// none for a repository with no commit yet): the log isn't read, never
// read as one of every author's.
func (s *Store) logAuthors(ctx context.Context, ask storage.LogAsk, revs []string, unchecked []storage.Version) (ids map[string]bool, stop bool, err error) {
	if ask.Author == "" {
		return nil, false, nil
	}
	if ids, err = s.authorsIDs(ctx, ask, revs); err != nil {
		return nil, true, s.logFailed(ctx, err, revs, unchecked)
	}
	return ids, len(ids) == 0, nil
}

// logLines: for a Log that counts Lines, its versions counted
// (lineCounts, of ids alone where an Author picks them) and see handed
// each change with its move's lines counted (movesCounted, a count that
// fails in *failed); none and see itself where it counts none, or where
// the repository has no commit yet (logFailed).
func (s *Store) logLines(ctx context.Context, ask storage.LogAsk, revs []string, unchecked []storage.Version, ids map[string]bool,
	see func(storage.Change) bool, failed *error) (lineCount, func(storage.Change) bool, error) {
	if !ask.Lines {
		return lineCount{}, see, nil
	}
	ownText, err := s.countEnv(ctx)
	if err != nil {
		return lineCount{}, nil, err
	}
	counted, err := s.lineCounts(ctx, ownText, revs, ask, ids)
	if err != nil {
		return lineCount{}, see, s.logFailed(ctx, err, revs, unchecked)
	}
	return counted, s.movesCounted(ctx, ownText, ask.Rel, see, failed), nil
}

// authorsKept: keep, handed only the commits of ids (authorsIDs of ask; nil:
// every commit); the others are passed over, the walk going on. short, asked
// once the log is read, is an error where it gave fewer than ids and keep
// didn't end it, as logOf's: a commit the search found is never "none by
// them". A log of paths leaves out the commits beside them: no error.
func authorsKept(ask storage.LogAsk, ids map[string]bool, paths bool, keep func(storage.Change) bool) (kept func(storage.Change) bool, short func() error) {
	if ids == nil {
		return keep, func() error { return nil }
	}
	came, ended := 0, false
	kept = func(c storage.Change) bool {
		if !ids[string(c.ID)] {
			return true
		}
		came++
		ended = !keep(c)
		return !ended
	}
	return kept, func() error {
		if ended || paths || ask.Rel != "" || came == len(ids) {
			return nil
		}
		return fmt.Errorf("gitstore: git log gave %d of the %d commits by %s", came, len(ids), ask.Author)
	}
}

// logPicks: git log's flags for ask's Since (its Author is picked by
// authorsIDs: git ors no author with a line of the message).
func logPicks(ask storage.LogAsk) []string {
	var args []string
	if !ask.Since.IsZero() {
		args = append(args, "--since="+strconv.FormatInt(ask.Since.Unix(), 10))
	}
	return args
}

// moves: git's flag for finding moves, or not.
func moves(find bool) string {
	if find {
		return "-M"
	}
	return "--no-renames"
}

// pathspecs: "--" and the folders in's parts lie in (its Prefixes), each
// with magic before it; none where a part is the whole wiki or its top
// (the log is then read whole and changesIn decides).
func pathspecs(in storage.Scope, magic string) []string {
	out := []string{"--"}
	for _, pre := range in.Prefixes() {
		if pre == "" {
			return nil
		}
		out = append(out, magic+strings.TrimSuffix(pre, "/"))
	}
	return out
}

// changesIn: c changed a file (or moved one from a rel) in (folded: in is
// Folded, each rel compared in lower case, and a file at a folder's own
// name counts as in it, as the :(icase,literal) pathspec git was given
// matches it: rel+"/" is what Under(rel) covers).
func changesIn(c storage.Change, in storage.Scope, folded bool) bool {
	covers := func(rel string) bool {
		if folded {
			rel = storage.FoldRel(rel)
		}
		return rel != "" && (in.Covers(rel) || folded && in.Covers(rel+"/"))
	}
	for _, f := range c.Files {
		if covers(f.Rel) || covers(f.From) {
			return true
		}
	}
	return false
}

// errNoneRead: in the error of a git log that failed having given no
// commit (none read), which a log of an id unresolved, or of HEAD, then
// tells apart (failedOn, headFailed).
var errNoneRead = errors.New("gitstore: git log gave no commit")

// logStream: git log with args, each commit read (logParse) handed to
// keep until it answers false; an error where git failed, though some
// were handed, errNoneRead in it where none was read. The last commit,
// read at git's end, is handed only once git exited 0: git may have died
// within it, its files cut short.
func (s *Store) logStream(ctx context.Context, env []string, keep func(storage.Change) bool, args ...string) error {
	return s.logStreamIn(ctx, "", env, keep, args...)
}

// logStreamIn: logStream, input on git's stdin.
func (s *Store) logStreamIn(ctx context.Context, input string, env []string, keep func(storage.Change) bool, args ...string) error {
	repo, call, err := s.historyRepo(ctx)
	if err != nil {
		return err
	}
	call.Input, call.Env = input, env
	var parseErr error
	var last *storage.Change
	read := false
	r := repo.Stream(ctx, call, func(out io.Reader) bool {
		var stopped bool
		last, stopped, parseErr = logParse(out, func(c storage.Change) bool { read = true; return keep(c) })
		return stopped
	}, args...)
	switch {
	case r.Code != 0 && !read && last == nil && parseErr == nil:
		return fmt.Errorf("%w: %w", errNoneRead, gitFailed("log", r))
	case r.Code != 0: // before parseErr: it says why the output was cut
		return gitFailed("log", r)
	case parseErr != nil:
		return parseErr
	case last != nil:
		keep(*last)
	}
	return ctx.Err()
}

// logParse: the commits of git log -z with logFormat (and --name-status,
// -m: a merge once a parent, read as one, each file once), each handed to
// keep but the last, read at the output's end, which is returned
// unhanded (whole only if git exited 0); stopped where keep answered
// false. An output that ends within a field, or a reader that fails, is an
// error (logField).
func logParse(out io.Reader, keep func(storage.Change) bool) (last *storage.Change, stopped bool, err error) {
	br := bufio.NewReaderSize(out, 64<<10)
	next := func() (string, error) { return logField(br) }
	var cur *storage.Change
	for {
		tok, err := next()
		switch {
		case errors.Is(err, io.EOF):
			return cur, false, nil
		case err != nil:
			return nil, false, fmt.Errorf("gitstore: git log's output: %w", err)
		case strings.HasPrefix(tok, "\x1e"):
			c, err := logCommit(tok[1:], next)
			if err != nil {
				return nil, false, err
			}
			if cur != nil && cur.ID == c.ID {
				continue // a merge's next parent
			}
			if cur != nil && !keep(*cur) {
				return nil, true, nil
			}
			cur = &c
		case strings.TrimLeft(tok, "\n") != "":
			if cur == nil {
				return nil, false, fmt.Errorf("gitstore: git log gave a file before a commit: %q", tok)
			}
			fc, err := logFile(strings.TrimLeft(tok, "\n"), next)
			if err != nil {
				return nil, false, err
			}
			if !hasFile(cur.Files, fc.Rel) {
				cur.Files = append(cur.Files, fc)
			}
		}
	}
}

// logField: the next field of git log -z, without the NUL git ends each
// with; io.EOF at the output's end, another error where it ends before a
// field's NUL.
func logField(br *bufio.Reader) (string, error) {
	tok, err := br.ReadString(0)
	if errors.Is(err, io.EOF) && tok != "" {
		err = io.ErrUnexpectedEOF
	}
	return strings.TrimSuffix(tok, "\x00"), err
}

// logCommit: the commit id, its other fields read by next (logFormat's).
func logCommit(id string, next func() (string, error)) (storage.Change, error) {
	var f [7]string
	for i := range f {
		var err error
		if f[i], err = next(); err != nil {
			return storage.Change{}, fmt.Errorf("gitstore: git log ended within a commit: %w", err)
		}
	}
	secs, err := strconv.ParseInt(f[3], 10, 64)
	if err != nil {
		return storage.Change{}, fmt.Errorf("gitstore: git log's time %q", f[3])
	}
	c := storage.Change{ID: storage.Version(id), Author: f[1], Email: f[2], At: time.Unix(secs, 0), AuthorAt: authorTime(f[4], f[5]), Message: f[6]}
	if c.AuthorAt.IsZero() {
		c.AuthorAt = c.At
	}
	for _, p := range strings.Fields(f[0]) {
		c.Parents = append(c.Parents, storage.Version(p))
	}
	return c, nil
}

// authorTime: a commit's author's time from git's %at (secs) and %aI
// (iso): in its offset; in UTC where git wrote an offset it can't keep
// (+9999, which imported history has, makes iso "+99:99"); the zero time
// where the commit has no author's time (git writes the format's letters
// then), which logCommit takes as the commit's own. Never an error: one
// odd commit leaves every log through it readable.
func authorTime(secs, iso string) time.Time {
	if t, err := time.Parse(time.RFC3339, iso); err == nil {
		return t
	}
	if n, err := strconv.ParseInt(secs, 10, 64); err == nil {
		return time.Unix(n, 0).UTC()
	}
	return time.Time{}
}

// logFile: a file's change of --name-status -z, its status read, its
// path (a move's and a copy's two) by next.
func logFile(status string, next func() (string, error)) (storage.FileChange, error) {
	fc, paths := storage.FileChange{How: storage.Changed}, 1
	switch status[0] {
	case 'A':
		fc.How = storage.Added
	case 'C': // a copy: its source first
		fc.How, paths = storage.Added, 2
	case 'D':
		fc.How = storage.Removed
	case 'R':
		fc.How, paths = storage.Moved, 2
	}
	var p [2]string
	for i := range paths {
		var err error
		if p[i], err = next(); err != nil {
			return fc, fmt.Errorf("gitstore: git log ended within a file's change: %w", err)
		}
	}
	fc.Rel = p[paths-1]
	if fc.How == storage.Moved {
		fc.From = p[0]
	}
	return fc, nil
}

// hasFile: files has a change of rel.
func hasFile(files []storage.FileChange, rel string) bool {
	for _, f := range files {
		if f.Rel == rel {
			return true
		}
	}
	return false
}

// lineCount: the commits lineCounts counted, in its log's order, and the
// lines each added and deleted, by id, then by the path git counted them
// under ("+" and "-" before it; -1 where binary).
type lineCount struct {
	ids   []string
	lines map[string]map[string]int
}

// lineCounts: the lines each commit of revs added and deleted in ask's
// Rel, of its own text (env ownTextEnv's; no textconv nor external diff), from
// one git log --numstat of the Rel alone (never a whole commit's count),
// of the commits Log hands out: as ask picks them, in its order, at most
// its Max; with an Author, each of its commits (ids, authorsIDs: none
// where it has none), whatever Max. No merge counted (--diff-merges=off): a mode that counts one
// makes git walk the whole history, past the versions Log hands out
// (logArgs), so Max would stop it short of them. An error, errNoneRead in
// it (nothing was handed out), where git failed, whatever it gave.
func (s *Store) lineCounts(ctx context.Context, env, revs []string, ask storage.LogAsk, ids map[string]bool) (lineCount, error) {
	args := append(append([]string{}, logConfig...), "log", "-z", "--date-order", "--format=%x1e%H", "--numstat", "--no-textconv", "--no-ext-diff", "--diff-merges=off")
	input := ""
	switch {
	case ids != nil && len(ids) == 0:
		return lineCount{lines: map[string]map[string]int{}}, nil
	case ids != nil: // an Author's commits (authorsIDs), each counted, as git can't pick them
		args = append(args, "--no-walk=unsorted", "--stdin")
		revs, input = nil, strings.Join(slices.Collect(maps.Keys(ids)), "\n")+"\n"
	case ask.Max > 0:
		args = append(args, "--max-count="+strconv.Itoa(ask.Max))
	}
	args = append(append(args, logPicks(ask)...), "--end-of-options")
	r, err := s.historyGit(ctx, input, env, append(append(args, revs...), "--", ask.Rel)...)
	if err != nil {
		return lineCount{}, err
	} else if r.Code != 0 {
		return lineCount{}, fmt.Errorf("%w: %w", errNoneRead, gitFailed("log --numstat", r))
	}
	out := lineCount{lines: map[string]map[string]int{}}
	var id string
	toks := strings.Split(r.Stdout, "\x00")
	for i := 0; i < len(toks); i++ {
		tok := strings.TrimLeft(toks[i], "\n")
		if strings.HasPrefix(tok, "\x1e") {
			id = tok[1:]
			out.ids, out.lines[id] = append(out.ids, id), map[string]int{}
			continue
		}
		f := strings.SplitN(tok, "\t", 3)
		if len(f) != 3 || id == "" {
			continue
		}
		added, deleted := count(f[0]), count(f[1])
		out.lines[id]["+"+f[2]], out.lines[id]["-"+f[2]] = added, deleted
	}
	return out, nil
}

// count: a numstat's number, -1 for "-" (binary).
func count(s string) int {
	n, err := strconv.Atoi(s)
	if err != nil {
		return -1
	}
	return n
}

// countLines: the counts of rel's change in c (by its name, or its move's
// source) from counts (lineCounts' for c).
func countLines(c *storage.Change, counts map[string]int, rel string) {
	for i, f := range c.Files {
		if f.Rel != rel && f.From != rel {
			continue
		}
		for _, name := range []string{f.Rel, f.From} {
			if a, ok := counts["+"+name]; ok && name != "" {
				c.Files[i].Added, c.Files[i].Deleted = a, counts["-"+name]
				break
			}
		}
	}
}

// Change: storage.History's Change: the commit v, its files against each
// parent (a merge's each once), moves found.
// A full id is handed git log as it is, and resolved (failedOn) only
// where that failed or gave other than one commit.
func (s *Store) Change(ctx context.Context, v storage.Version) (storage.Change, error) {
	var unchecked []storage.Version
	sha, err := s.pin(ctx, v, &unchecked)
	if err != nil {
		return storage.Change{}, err
	}
	var got []storage.Change
	args := append(append([]string{}, logConfig...), "log", "-z", "--no-walk", logFormat,
		"--name-status", "--diff-merges=separate", "-M", "--end-of-options", sha)
	err = s.logStream(ctx, nil, func(c storage.Change) bool { got = append(got, c); return true }, args...)
	if err == nil && len(got) != 1 {
		err = fmt.Errorf("gitstore: git log gave %d commits for %s", len(got), sha)
	}
	if err != nil {
		return storage.Change{}, s.failedOn(ctx, err, unchecked...)
	}
	return got[0], nil
}
