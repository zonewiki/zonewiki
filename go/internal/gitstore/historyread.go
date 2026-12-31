// The git store's history, the files of its versions (storage.History,
// B6.4a1): a file as a version has it (TextAt, OpenAt; many at once,
// TextsAt; judged by ls-tree where git can't give it: missing apart from
// damaged), a diff, what the
// versions took away (Deleted), and what is not yet in a version
// (Unversioned). The versions themselves are historylog.go's.

package gitstore

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/storage"
)

// TextAt: storage.History's TextAt.
func (s *Store) TextAt(ctx context.Context, v storage.Version, rel string) (string, error) {
	b, err := s.blobAt(ctx, v, rel)
	return pagefiles.Newlines(string(b)), err
}

// TextsAt: storage.History's TextsAt, from one git cat-file --batch, read
// as it comes; a file whose name has a line break is asked by itself, as
// the batch takes one a line.
func (s *Store) TextsAt(ctx context.Context, ask []storage.At, see func(i int, text string, err error) bool) error {
	var lines strings.Builder
	for _, a := range ask {
		if s.inBatch(a) {
			lines.WriteString(batchLine(a) + "\n")
		}
	}
	repo, call, err := s.historyRepo(ctx)
	if err != nil {
		return err
	}
	stopped := false
	answers := func(out *bufio.Reader) error {
		for i, a := range ask {
			var text string
			var fileErr error
			if s.inBatch(a) {
				var err error
				if text, fileErr, err = s.batchText(ctx, out, a); err != nil {
					return err
				}
			} else {
				text, fileErr = s.TextAt(ctx, a.Version, a.Rel)
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			if stopped = !see(i, text, fileErr); stopped {
				return nil
			}
		}
		return nil
	}
	if lines.Len() == 0 { // nothing to ask a batch
		return answers(nil)
	}
	call.Input = lines.String()
	var readErr error
	r := repo.Stream(ctx, call, func(out io.Reader) bool {
		readErr = answers(bufio.NewReader(out))
		return stopped
	}, append(append([]string{}, logConfig...), "cat-file", "--batch")...)
	if r.Code != 0 {
		return gitFailed("cat-file --batch", r)
	}
	return readErr
}

// inBatch: a can be asked in a line of cat-file --batch: a file a version
// can have (atRule), nothing in its name that ends the line for git: a line
// break, a "\r" before one, a NUL.
func (s *Store) inBatch(a storage.At) bool {
	return s.atRule(a.Version, a.Rel) == nil && !strings.ContainsAny(a.Rel, "\n\r\x00")
}

// batchLine: a as cat-file --batch is asked for it.
func batchLine(a storage.At) string { return string(a.Version) + "^{commit}:" + a.Rel }

// batchText: the next answer of a cat-file --batch, a's: its text; or
// fileErr, why git has none (missing: not there apart from damaged). err
// where out ended, or said what no answer to a is: nothing after it can be
// told apart then.
func (s *Store) batchText(ctx context.Context, out *bufio.Reader, a storage.At) (text string, fileErr, err error) {
	line, err := out.ReadString('\n')
	if err != nil {
		return "", nil, fmt.Errorf("gitstore: cat-file --batch ended before %q in %s: %w", a.Rel, a.Version, err)
	}
	line = strings.TrimSuffix(line, "\n")
	none := func() error {
		return s.missing(ctx, string(a.Version), a.Rel, fmt.Errorf("cat-file said %q", line))
	}
	f := strings.Split(line, " ")
	if line == batchLine(a)+" missing" || line == batchLine(a)+" ambiguous" || len(f) == 2 && versionRE.MatchString(f[0]) && f[1] == "submodule" {
		return "", none(), nil
	}
	// "<id> <type> <size>", the object's bytes and a line break: a folder's
	// tree too, whose bytes are passed over.
	size := int64(-1)
	if len(f) == 3 && versionRE.MatchString(f[0]) {
		if n, err := strconv.ParseInt(f[2], 10, 64); err == nil {
			size = n
		}
	}
	if size < 0 {
		return "", nil, fmt.Errorf("gitstore: cat-file --batch said %q for %q in %s", line, a.Rel, a.Version)
	}
	var b bytes.Buffer
	if _, err := io.CopyN(&b, out, size); err != nil {
		return "", nil, fmt.Errorf("gitstore: cat-file --batch ended within %q in %s: %w", a.Rel, a.Version, err)
	}
	if end, err := out.ReadByte(); err != nil || end != '\n' {
		return "", nil, fmt.Errorf("gitstore: cat-file --batch gave %q in %s another length than it said (%v)", a.Rel, a.Version, err)
	}
	if f[1] != "blob" {
		return "", none(), nil
	}
	return pagefiles.Newlines(b.String()), nil, nil
}

// OpenAt: storage.History's OpenAt.
func (s *Store) OpenAt(ctx context.Context, v storage.Version, rel string) (io.ReadCloser, error) {
	b, err := s.blobAt(ctx, v, rel)
	if err != nil {
		return nil, err
	}
	return io.NopCloser(bytes.NewReader(b)), nil
}

// blobAt: the bytes of rel as v has it (copyAt, into memory).
func (s *Store) blobAt(ctx context.Context, v storage.Version, rel string) ([]byte, error) {
	var buf bytes.Buffer
	if err := s.copyAt(ctx, v, rel, &buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// CopyAt: storage.History's CopyAt.
func (s *Store) CopyAt(ctx context.Context, v storage.Version, rel string, w io.Writer) error {
	return s.copyAt(ctx, v, rel, w)
}

// copyAt: the bytes of rel as v has it, streamed from git into w; where
// git can't give them, missing judges why; w's error as it is.
func (s *Store) copyAt(ctx context.Context, v storage.Version, rel string, w io.Writer) error {
	if err := s.atRule(v, rel); err != nil {
		return err
	}
	repo, call, err := s.historyRepo(ctx)
	if err != nil {
		return err
	}
	var readErr error
	r := repo.Stream(ctx, call, func(out io.Reader) bool {
		_, readErr = io.Copy(w, out)
		return false
	}, append(append([]string{}, logConfig...), "cat-file", "blob", "--end-of-options", string(v)+"^{commit}:"+rel)...)
	switch {
	case readErr != nil:
		return fmt.Errorf("gitstore: reading %q in %s: %w", rel, v, readErr)
	case r.Code == 0:
		return ctx.Err()
	}
	return s.missing(ctx, string(v), rel, gitFailed("cat-file", r))
}

// atRule: an error for a version or rel no file of a version can have.
func (s *Store) atRule(v storage.Version, rel string) error {
	if !versionRE.MatchString(string(v)) {
		return fmt.Errorf("%q: %w", v, storage.ErrNoVersion)
	}
	if !s.rules.CleanRel(rel) {
		return fmt.Errorf("%q: %w", rel, storage.ErrNotExist)
	}
	return nil
}

// SizeAt: storage.History's SizeAt (git cat-file, nothing read).
func (s *Store) SizeAt(ctx context.Context, v storage.Version, rel string) (int64, error) {
	_, size, err := s.blobOf(ctx, v, rel)
	return size, err
}

// SameAt: storage.History's SameAt: rel's blob in v against git's hash
// of the file on disk now (git hash-object, which reads it: nothing held
// in memory here).
func (s *Store) SameAt(ctx context.Context, v storage.Version, rel string) (bool, error) {
	id, _, err := s.blobOf(ctx, v, rel)
	if err != nil {
		return false, err
	}
	r, err := s.historyGit(ctx, "", nil, "hash-object", "--", rel)
	switch {
	case err != nil:
		return false, err
	case r.Code != 0:
		return false, gitFailed("hash-object", r)
	}
	return strings.TrimSpace(r.Stdout) == id, nil
}

// blobOf: the id and size of rel's blob as v has it (one cat-file
// --batch-check, nothing read); where git lists no blob, missing judges
// why.
func (s *Store) blobOf(ctx context.Context, v storage.Version, rel string) (id string, size int64, err error) {
	if err := s.atRule(v, rel); err != nil {
		return "", 0, err
	}
	if strings.ContainsAny(rel, "\n\r") { // one line a question: such a rel can't be asked
		return "", 0, fmt.Errorf("gitstore: %q in %s can't be asked of git", rel, v)
	}
	r, err := s.historyGit(ctx, string(v)+"^{commit}:"+rel+"\n", nil, append(append([]string{}, logConfig...), "cat-file", "--batch-check")...)
	switch {
	case err != nil:
		return "", 0, err
	case r.Code != 0:
		return "", 0, gitFailed("cat-file --batch-check", r)
	}
	// "<id> blob <size>", or "<what was asked> missing" (nothing, a folder's tree, a commit unknown)
	f := strings.Fields(r.Stdout)
	if len(f) != 3 || f[1] != "blob" || !versionRE.MatchString(f[0]) {
		return "", 0, s.missing(ctx, string(v), rel, fmt.Errorf("gitstore: git lists no blob %q in %s (%q)", rel, v, strings.TrimSpace(r.Stdout)))
	}
	if size, err = strconv.ParseInt(f[2], 10, 64); err != nil {
		return "", 0, fmt.Errorf("gitstore: the size of %q in %s: %w", rel, v, err)
	}
	return f[0], size, nil
}

// missing: why git couldn't give rel as v has it: ErrNoVersion where v
// names no commit, ErrNotExist where v's tree lists no file rel (git
// answers alike for both and for a blob gone from .git/objects, which
// ls-tree still lists), else failed, or ls-tree's own failure.
func (s *Store) missing(ctx context.Context, v, rel string, failed error) error {
	sha, err := s.resolve(ctx, storage.Version(v))
	if err != nil {
		return err
	}
	r, err := s.historyGit(ctx, "", nil, "ls-tree", "-z", "--end-of-options", sha, "--", rel)
	switch {
	case err != nil:
		return err
	case r.Code != 0:
		return gitFailed("ls-tree", r)
	}
	// "<mode> <type> <object>\t<path>\0"
	if f := strings.Fields(r.Stdout); len(f) < 2 || f[1] != "blob" {
		return fmt.Errorf("%q in %s: %w", rel, short(sha), storage.ErrNotExist)
	}
	return fmt.Errorf("gitstore: %q in %s is listed but can't be read (a damaged object?): %w", rel, short(sha), failed)
}

// short: storage.ShortVersion of a commit's id.
func short(sha string) string { return storage.ShortVersion(storage.Version(sha)) }

// Diff: storage.History's Diff, as git diffs (a committed .gitattributes
// left out: the empty tree's attributes).
func (s *Store) Diff(ctx context.Context, ask storage.DiffAsk) (string, error) {
	rels := []string{ask.FromRel}
	if ask.ToRel != "" && ask.ToRel != ask.FromRel {
		rels = append(rels, ask.ToRel)
	}
	for _, rel := range rels {
		if !s.rules.CleanRel(rel) {
			return "", fmt.Errorf("%w: the file %q", storage.ErrBadScope, rel)
		}
	}
	env, err := s.ownTextEnv(ctx)
	if err != nil {
		return "", err
	}
	if ask.To == "" && ask.From == "" {
		return s.unversionedDiff(ctx, env, rels[0])
	}
	args, err := s.diffArgs(ctx, ask)
	if err != nil {
		return "", err
	}
	r, err := s.historyGit(ctx, "", env, append(append(args, "--"), rels...)...)
	if err != nil {
		return "", err
	} else if r.Code != 0 {
		return "", gitFailed(args[0], r)
	}
	return r.Stdout, nil
}

// ownTextEnv: the environment of a git that diffs or counts the files'
// own text (Diff, Log's Lines): the attributes of no tree (the empty
// tree's, GIT_ATTR_SOURCE), so that a .gitattributes committed in the
// wiki ("*.md -diff") neither makes a diff "Binary files differ" nor its
// counts 0.
func (s *Store) ownTextEnv(ctx context.Context) ([]string, error) {
	tree, err := s.historyGit(ctx, "", nil, "hash-object", "-t", "tree", "--stdin")
	if err != nil {
		return nil, err
	} else if tree.Code != 0 {
		return nil, gitFailed("hash-object", tree)
	}
	return []string{"GIT_ATTR_SOURCE=" + strings.TrimSpace(tree.Stdout)}, nil
}

// emptyTrees: the empty tree's id by the length of a repository's ids,
// SHA-1's and SHA-256's.
var emptyTrees = map[int]string{
	40: "4b825dc642cb6eb9a060e54bf8d69288fbee4904",
	64: "6ef19b41225c5369f1c104d45d8d85efa9b057b53b14b4b9b939dd74decc5321",
}

// countEnv: ownTextEnv without a git of its own, for a page's history: the
// empty tree's id by the length of the id HEAD is at; asked of git where
// git's files don't tell that one (HeadID: no commit yet, reftable).
func (s *Store) countEnv(ctx context.Context) ([]string, error) {
	_, id := gitrepo.HeadID(filepath.Join(s.root, ".git"))
	if tree := emptyTrees[len(id)]; tree != "" {
		return []string{"GIT_ATTR_SOURCE=" + tree}, nil
	}
	return s.ownTextEnv(ctx)
}

// diffArgs: the git diff of ask's versions (From, To or both), as git
// diffs text whatever the repository's settings say.
func (s *Store) diffArgs(ctx context.Context, ask storage.DiffAsk) ([]string, error) {
	plain := []string{"--no-textconv", "--no-ext-diff", "--no-color", "-M", "--end-of-options"}
	var from, to string
	var err error
	if ask.From != "" {
		if from, err = s.resolve(ctx, ask.From); err != nil {
			return nil, err
		}
	}
	if ask.To != "" {
		if to, err = s.resolve(ctx, ask.To); err != nil {
			return nil, err
		}
	}
	switch {
	case to == "":
		return append(append([]string{"diff"}, plain...), from), nil
	case from == "":
		return append(append([]string{"show", "--format=", "--diff-merges=first-parent"}, plain...), to), nil
	}
	return append(append([]string{"diff"}, plain...), from, to), nil
}

// unversionedDiff: what changed in rel since the newest version (a file
// never versioned: all of it added); "" for nothing.
func (s *Store) unversionedDiff(ctx context.Context, env []string, rel string) (string, error) {
	status, err := s.historyGit(ctx, "", nil, "status", "--porcelain", "-z", "--untracked-files=all", "--", rel)
	if err != nil {
		return "", err
	} else if status.Code != 0 {
		return "", gitFailed("status", status)
	}
	if strings.HasPrefix(status.Stdout, "??") {
		// --no-index exits 1 where the files differ, as a new one always
		// does: an exit 1 with nothing is a failure.
		r, err := s.historyGit(ctx, "", env, "diff", "--no-textconv", "--no-ext-diff", "--no-color", "--no-index", "--", "/dev/null", rel)
		if err != nil {
			return "", err
		} else if r.Code != 0 && (r.Code != 1 || r.Stdout == "") {
			return "", gitFailed("diff --no-index", r)
		}
		return r.Stdout, nil
	}
	// diff-files, not diff: git diff writes back the index it refreshed.
	r, err := s.historyGit(ctx, "", env, "diff-files", "--no-textconv", "--no-ext-diff", "--no-color", "-p", "--", rel)
	if err != nil {
		return "", err
	} else if r.Code != 0 {
		return "", gitFailed("diff-files", r)
	}
	return r.Stdout, nil
}

// Deleted: storage.History's Deleted: the removals and moves away in
// HEAD's line (after After), newest first, moves as git finds them
// against each commit's first parent; a root commit's none.
func (s *Store) Deleted(ctx context.Context, ask storage.DeletedAsk, see func(storage.Removal) bool) error {
	if ask.Rel == "" && ask.In.Empty() {
		return ctx.Err()
	}
	if err := s.askOK(ask.Rel, ask.In); err != nil {
		return err
	}
	revs, _, err := s.logRevs(ctx, "", ask.After, "") // none unchecked: no Upto
	if err != nil || len(revs) == 0 {
		return err
	}
	rs, err := s.removals(ctx, ask, revs)
	if err != nil {
		return err
	}
	if ask.Texts {
		if err := s.removedTexts(ctx, rs); err != nil {
			return err
		}
	}
	for _, rm := range rs {
		if ask.Rel != "" && rm.To == "" {
			// Where it went, asked only of the removals see is handed.
			if rm.To, err = s.movedTo(ctx, rm.Version, rm.Rel); err != nil {
				return err
			}
		}
		if !see(rm) {
			return nil
		}
	}
	return nil
}

// removals: what the commits of revs took away of ask's file or scope,
// newest first; for one file, a move away as a removal with no To (a log
// of one file sees it so: Deleted asks movedTo of those it hands out). A scope's log has no pathspec: git
// finds a move only among the paths it reads, and one out of the scope
// would read as a removal with no destination.
func (s *Store) removals(ctx context.Context, ask storage.DeletedAsk, revs []string) ([]storage.Removal, error) {
	args := append(append([]string{}, logConfig...), "log", "-z", logFormat, "--name-status", "-M", "--diff-filter=DR", "--end-of-options")
	args = append(args, revs...)
	if ask.Rel != "" {
		args = append(args, "--", ask.Rel)
	}
	var rs []storage.Removal
	err := s.logStream(ctx, nil, func(c storage.Change) bool {
		for _, f := range c.Files {
			rm := storage.Removal{Version: c.ID, At: c.At, Rel: f.Rel}
			if f.How == storage.Moved {
				rm.Rel, rm.To = f.From, f.Rel
			}
			if len(c.Parents) > 0 && (ask.Rel != "" && rm.Rel == ask.Rel || ask.Rel == "" && ask.In.Covers(rm.Rel)) {
				rm.Parent = c.Parents[0]
				rs = append(rs, rm)
			}
		}
		return true
	}, args...)
	return rs, err
}

// movedTo: where the commit v moved rel, as git finds moves against its
// first parent; "" where it removed it.
func (s *Store) movedTo(ctx context.Context, v storage.Version, rel string) (string, error) {
	c, err := s.Change(ctx, v)
	if err != nil {
		return "", err
	}
	for _, f := range c.Files {
		if f.How == storage.Moved && f.From == rel {
			return f.Rel, nil
		}
	}
	return "", nil
}

// removedTexts: each removal's text as its Parent has it (TextsAt), or
// why it can't be read (TextErr). An error where git failed.
func (s *Store) removedTexts(ctx context.Context, rs []storage.Removal) error {
	ask := make([]storage.At, len(rs))
	for i, rm := range rs {
		ask[i] = storage.At{Version: rm.Parent, Rel: rm.Rel}
	}
	return s.TextsAt(ctx, ask, func(i int, text string, err error) bool {
		rs[i].Text, rs[i].TextErr = text, err
		return true
	})
}

// Unversioned: storage.History's Unversioned, as git status says it,
// each file's Writers from the drafts (Options.Drafts). Git goes past a
// folder it can't open with a warning alone (ask.Strict: unopened; of one
// file always an error: fileUntold).
func (s *Store) Unversioned(ctx context.Context, ask storage.UnversionedAsk) ([]storage.Unversioned, error) {
	if ask.Rel == "" && ask.In.Empty() {
		return nil, ctx.Err()
	}
	if err := s.askOK(ask.Rel, ask.In); err != nil {
		return nil, err
	}
	args := []string{"status", "--porcelain", "-z", "--untracked-files=all", "--no-renames"}
	if ask.Ignored {
		args = append(args, "--ignored=traditional") // each file, with --untracked-files=all; never one git tracks
	}
	if ask.Rel != "" {
		args = append(args, "--", ask.Rel)
	} else {
		args = append(args, pathspecs(ask.In, "")...)
	}
	r, err := s.historyGit(ctx, "", []string{"LC_ALL=C"}, args...) // git's own words, for grepWarned
	if err != nil {
		return nil, err
	} else if r.Code != 0 {
		return nil, gitFailed("status", r)
	}
	out := []storage.Unversioned{}
	for _, entry := range strings.Split(strings.TrimSuffix(r.Stdout, "\x00"), "\x00") {
		if u, ok := statusEntry(entry); ok && (ask.Rel == u.Rel || ask.Rel == "" && ask.In.Covers(u.Rel)) {
			u.Writers, u.Since = s.writerOf(u.Rel)
			out = append(out, u)
		}
	}
	if ask.Rel != "" {
		return out, s.fileUntold(ctx, ask.Rel, r.Stderr, len(out) > 0)
	}
	if ask.Strict {
		return out, unopened(r.Stderr, ask.In)
	}
	return out, nil
}

// fileUntold: an error where git status, asked of the file rel alone, listed
// it (listed) or nothing and by its words on stderr couldn't look at it, or
// for it: in a folder it can't open it looks for no new file, but still at
// each its index has.
func (s *Store) fileUntold(ctx context.Context, rel, stderr string, listed bool) error {
	for _, line := range strings.Split(stderr, "\n") {
		_, warned := grepWarned(line)
		if listed || !warned && !strings.HasPrefix(line, rel+": ") {
			continue
		}
		if warned {
			r, err := s.historyGit(ctx, "", nil, "ls-files", "-z", "--", rel)
			if err != nil {
				return err
			} else if r.Code != 0 {
				return gitFailed("ls-files", r)
			} else if r.Stdout == rel+"\x00" {
				continue
			}
		}
		return fmt.Errorf("gitstore: whether %s is as committed can't be told: %s", rel, line)
	}
	return nil
}

// gitWordRE: a line of git's that starts with its own word, not with a path.
var gitWordRE = regexp.MustCompile(`^(?:warning|error|hint): `)

// unopened: what git status's words on its stderr say it left out in in, as a
// storage.Skipped; nil for nothing, whatever else it says there (of an
// excludes file it can't read, say, which hides no file): the folders it
// couldn't open (grepWarned), and the tracked files it couldn't look at (in a
// folder it can list and not go into: "<path>: <why>", with no word before).
func unopened(stderr string, in storage.Scope) error {
	sk := &storage.Skipped{}
	for _, line := range strings.Split(stderr, "\n") {
		if dir, warned := grepWarned(line); warned && in.Enters(dir) {
			sk.Entries, sk.Folders = append(sk.Entries, line), append(sk.Folders, dir)
		} else if i := strings.LastIndex(line, ": "); i > 0 && !gitWordRE.MatchString(line) && in.Covers(line[:i]) {
			sk.Entries, sk.Files = append(sk.Entries, line), append(sk.Files, line[:i])
		}
	}
	if sk.Entries == nil {
		return nil
	}
	return sk
}

// writerOf: whose draft rel's unversioned text is, and since when, as
// the drafts the store was opened with say (none and the zero time:
// nobody noted, or no drafts kept). A noted file that can't be read is
// listed with no writer: one such file must not fail the listing of
// every other (KeepPendingPages, the Uncommitted view), and no commit's
// author is decided from it: Land reads DraftOf, whose error refuses
// the landing and is logged there (store's LandWrites; a store logs
// nothing itself).
func (s *Store) writerOf(rel string) ([]string, time.Time) {
	if s.opts.Drafts == nil {
		return nil, time.Time{}
	}
	writers, since, _ := s.opts.Drafts.DraftOf(s.root, rel)
	return writers, since
}

// statusEntry: an entry of git status --porcelain -z ("XY rel"); ok false
// for none.
func statusEntry(entry string) (storage.Unversioned, bool) {
	if len(entry) < 4 {
		return storage.Unversioned{}, false
	}
	u := storage.Unversioned{Rel: entry[3:], How: storage.Changed}
	switch x, y := entry[0], entry[1]; {
	case x == '!':
		u.How = storage.Ignored
	case x == '?':
		u.How = storage.Untracked
	case x == 'A':
		u.How = storage.Added
	case x == 'D' || y == 'D':
		u.How = storage.Removed
	}
	return u, true
}
