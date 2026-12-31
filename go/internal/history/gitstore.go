// The pure part of the git store: log records and entries, files changed,
// grep hits, timeouts, path arguments, git's exclusions and the commit
// graph; packages gitstore, spacerepo and store run git with them.

package history

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
	"zonewiki/internal/storage"
)

// A git that hangs (a stale lock, a slow disk) must not hold its request
// forever: after this long it counts as failed, which every caller handles.
const GitTimeout = 60 * time.Second

// PathArgsCount and PathArgsBytes: the most paths, and bytes of them with
// their ends, that RunGitPaths hands git as arguments. Feeding git's
// standard input takes a goroutine, and with readers keeping the CPUs busy
// git waited on it under the commit's lock (git add 7 -> 16 ms on 2 CPUs).
// A page's or a task's commit names a handful of paths, a folder's move
// or a list's a few dozen; 32 KB is a sixtieth of the smallest usual
// ARG_MAX (2 MiB), leaving the environment its room.
const (
	PathArgsCount = 256
	PathArgsBytes = 32 << 10
)

// GitPathsCall: git's arguments for args and paths, and its standard
// input: the paths after "--" and no input up to PathArgsCount paths and
// PathArgsBytes bytes, past either --pathspec-from-file with the paths
// NUL-separated. Both read each path as a pathspec, so --literal-pathspecs
// in args (or Zonewiki's GIT_LITERAL_PATHSPECS) means the same for both.
func GitPathsCall(paths []string, args ...string) (argv []string, input string) {
	args = args[:len(args):len(args)]
	size := 0
	for _, p := range paths {
		size += len(p) + 1
	}
	if len(paths) <= PathArgsCount && size <= PathArgsBytes {
		return append(append(args, "--"), paths...), ""
	}
	return append(args, "--pathspec-from-file=-", "--pathspec-file-nul"), strings.Join(paths, "\x00") + "\x00"
}

// PathShare: the bytes of paths a share of RunGitShares holds at most, a
// tenth of the smallest ARG_MAX of a usual stack, leaving room for the
// environment.
const PathShare = 200 << 10

// HasGitDir: whether the wiki's folder has a .git (a folder, or a file or
// symlink naming the repository), false only where none is there. One
// that can't be looked at, or a symlink to nothing (an unmounted volume),
// is an error: git takes it for none and reads the folders above, and
// read as none it would hide the users the lost history had (StartKind).
func HasGitDir(data string) (bool, error) {
	git := filepath.Join(data, ".git")
	if _, err := os.Lstat(git); os.IsNotExist(err) {
		return false, nil
	}
	if _, err := os.Stat(git); err != nil {
		return false, fmt.Errorf("the wiki's %s is there but can't be read (%v): restore the repository it names", git, err)
	}
	return true, nil
}

// GitElsewhere: where the history of the folder dir is kept, where its
// .git is a link or a file naming it, as that says it (relative to dir
// where it says so); "" where .git is a folder there, or none is. An error
// where that can't be told. What goes with the folder asks it (a space
// deleted for good): HasGitDir says there is a history, not where.
func GitElsewhere(dir string) (string, error) {
	git := filepath.Join(dir, ".git")
	fi, err := os.Lstat(git)
	switch {
	case os.IsNotExist(err) || err == nil && fi.IsDir():
		return "", nil
	case err != nil:
		return "", err
	case fi.Mode()&os.ModeSymlink != 0:
		return os.Readlink(git)
	case !fi.Mode().IsRegular():
		return "", fmt.Errorf("%s is a %s, no history Zonewiki knows", git, fi.Mode().Type())
	}
	b, err := os.ReadFile(git)
	if err != nil {
		return "", err
	}
	at, named := strings.CutPrefix(string(b), "gitdir: ")
	if at = strings.TrimSpace(at); !named || at == "" {
		return "", fmt.Errorf("%s names no history", git)
	}
	return at, nil
}

// Reads: where a repository's git reads its history from (ReadsOf), in real
// paths; "" for a folder that isn't there.
type Reads struct {
	git     string   // its git folder: its .git, or the one that names (GitElsewhere)
	common  string   // the one that has its refs and objects: git, or its commondir's
	objects []string // its objects' folder, and in turn the alternates and links of each
}

// ReadsOf: where the repository in dir reads its history from, as git finds
// it: its git folder (GitElsewhere, a worktree's too), its objects, and its
// alternates and theirs in turn, with what a link in one of them leads to
// (pack, a loose folder, a single file). No .git reads nothing; one that
// leads nowhere (a disk not mounted) is an error, as what it reads can't be
// told. An alternate or a link among the objects that leads nowhere is left
// out. An error where anything else can't be told.
func ReadsOf(dir string) (r Reads, err error) {
	git := filepath.Join(dir, ".git")
	at, err := GitElsewhere(dir)
	if err != nil {
		return r, err
	} else if at != "" {
		git = pathFrom(dir, at)
	}
	if r.git, err = realOrNone(git); err != nil {
		return r, err
	}
	common, err := readOrNone(filepath.Join(git, "commondir"))
	if err != nil {
		return r, err
	} else if common != "" {
		git = pathFrom(git, strings.TrimSpace(common))
	}
	if r.common, err = realOrNone(git); err != nil {
		return r, err
	} else if r.common == "" && (at != "" || common != "") {
		return r, fmt.Errorf("%s leads to %s, which isn't there (a disk not mounted?): bring it back, "+
			"or remove that .git if its history is lost for good", filepath.Join(dir, ".git"), git)
	}
	r.objects, err = objectsFrom(filepath.Join(git, "objects"))
	return r, err
}

// objectsFrom: the folder objects, and in turn the alternates and links of
// each, in real paths (ReadsOf).
func objectsFrom(objects string) (all []string, err error) {
	for ask := []string{objects}; len(ask) > 0; ask = ask[1:] {
		at, err := realOrNone(ask[0])
		if err != nil {
			return nil, err
		} else if at == "" || slices.Contains(all, at) {
			continue
		}
		all = append(all, at)
		more, err := alternatesOf(at)
		if err != nil {
			return nil, err
		}
		links, err := linksIn(at)
		if err != nil {
			return nil, err
		}
		ask = append(append(ask, more...), links...)
	}
	return all, nil
}

// BorrowsFrom: whether the repository in dir keeps its history in the
// folder lender or borrows objects there (ReadsOf). An error where that can't
// be told.
func BorrowsFrom(dir, lender string) (bool, error) {
	r, err := ReadsOf(dir)
	if err != nil {
		return false, err
	}
	for _, at := range append([]string{r.git}, r.objects...) {
		if at == "" {
			continue
		}
		if in, err := folderIn(at, lender); in || err != nil {
			return in, err
		}
	}
	return false, nil
}

// LosesBy: whether a prune of the repository in the folder lender may take
// objects this one needs: it has some among the lender's own, and the
// lender's git doesn't know of it. It does of a worktree linked there, whose
// HEAD and index it reads itself. An error where that can't be told.
func (r Reads) LosesBy(lender string) (bool, error) {
	git, err := realOrNone(filepath.Join(lender, ".git"))
	if err != nil || git == "" {
		return false, err
	}
	if r.common == git {
		if r.git == git {
			return false, nil
		}
		_, err := os.Stat(filepath.Join(r.git, "gitdir")) // without it git passes over the worktree
		if filepath.Dir(r.git) == filepath.Join(git, "worktrees") && err == nil {
			return false, nil
		}
	}
	objects, err := realOrNone(filepath.Join(git, "objects"))
	if errors.Is(err, syscall.ENOTDIR) || err == nil && objects == "" {
		return false, nil // its .git a file: no objects of its own, and never pruned
	} else if err != nil {
		return false, err
	}
	for _, at := range r.objects {
		if in, err := folderIn(at, objects); in || err != nil {
			return in, err
		}
	}
	return false, nil
}

// realOrNone: the real path of the folder at, "" where none is there.
func realOrNone(at string) (string, error) {
	real, err := filepath.EvalSymlinks(at)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	return real, err
}

// linksIn: where the links in the folder objects lead, and those in the
// folders in it, in real paths. What goes meanwhile (a pack beside it removes
// loose files) is passed over.
func linksIn(objects string) (at []string, err error) {
	err = filepath.WalkDir(objects, func(path string, e os.DirEntry, err error) error {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		} else if err != nil || e.Type()&os.ModeSymlink == 0 {
			return err
		}
		to, err := realOrNone(path)
		if to != "" {
			at = append(at, to)
		}
		return err
	})
	return at, err
}

// alternatesOf: the folders the alternates of the folder objects (its real
// path) name, none where it has none; an error for a path in quotes, which
// only git reads.
func alternatesOf(objects string) ([]string, error) {
	text, err := readOrNone(filepath.Join(objects, "info", "alternates"))
	if err != nil {
		return nil, err
	}
	var named []string
	for at := range strings.Lines(text) {
		at = strings.TrimSuffix(at, "\n")
		switch {
		case at == "" || at[0] == '#':
		case at[0] == '"':
			return nil, fmt.Errorf("the alternates in %s name %s", objects, at)
		default:
			named = append(named, pathFrom(objects, at))
		}
	}
	return named, nil
}

// pathFrom: at, said from dir where it is relative; its ".." are left for
// the system, as one after a link leads elsewhere than its text.
func pathFrom(dir, at string) string {
	if filepath.IsAbs(at) {
		return at
	}
	return dir + string(filepath.Separator) + at
}

// readOrNone: the text of the file at path, "" where none is there.
func readOrNone(path string) (string, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
		return "", nil
	}
	return string(b), err
}

// folderIn: whether at, a real path, is the folder top or below it, asked
// of the folders themselves: a name may be written in another case.
func folderIn(at, top string) (bool, error) {
	want, err := os.Stat(top)
	if err != nil {
		return false, err
	}
	for {
		fi, err := os.Stat(at)
		if err != nil || os.SameFile(fi, want) {
			return err == nil, err
		}
		if filepath.Dir(at) == at {
			return false, nil
		}
		at = filepath.Dir(at)
	}
}

// CommitFailed: the error of a git call of a commit that failed, logged.
func CommitFailed(message, what string, r gitrepo.Result) error {
	err := fmt.Errorf("git %s for %q failed: %s", what, message, strings.TrimSpace(r.Stderr+" "+r.Stdout))
	oplog.Logf("%v", err)
	return err
}

// Packing: a commit leaves loose objects (git's own packing after a commit
// is off: package gitrepo), and every PackEvery commits Zonewiki packs them in
// the background, one run at a time, beside whatever commits meanwhile; and
// once after the start, when an earlier run left many (PackLoose: a Zonewiki
// that is stopped while idle may never count PackEvery commits in one run).
const (
	PackEvery   = 50
	PackLoose   = 4 * PackEvery // loose objects, about what PackEvery commits of a task leave
	PackTimeout = 10 * time.Minute
	JoinTimeout = 2 * time.Hour // the whole history, on half the processors, beside everything else
	// PruneTimeout: the start's prune of what nothing reaches (Store.pruneAtStart), all its steps; saves wait for it.
	PruneTimeout = 10 * time.Minute
)

// WriteGraph adds the commits since the last pack to the commit-graph,
// which a log of one path asks (Repo.WriteGraph); without it git reads the
// history as before, only slower.
func WriteGraph(repo gitrepo.Repo) {
	if r := repo.WriteGraph(context.Background(), PackTimeout); r.Code != 0 {
		oplog.Logf("git: writing the commit-graph failed (the history is read without it, more slowly): %s",
			strings.TrimSpace(r.Stderr+" "+r.Stdout))
	}
}

// ExcludeState keeps Zonewiki's folder .zone/ out of git, all of it: the
// session key, the caches, the query log, and the settings file, which
// holds the users and their password hashes (docs/spec/users.md: account
// data stays out of git); and every folder's temp files of writes under way
// or cut off (atomicfile.TempGlob), which are no one's change.
func ExcludeState(wiki string) {
	excludeFromGit(wiki, "/"+people.StateDirName+"/*")
	excludeFromGit(wiki, atomicfile.TempGlob)
}

// GitError: the failure of the git call what ("ls-tree"), nil for none.
func GitError(what string, r gitrepo.Result) error {
	if r.Code == 0 {
		return nil
	}
	return fmt.Errorf("git %s: %s", what, strings.TrimSpace(r.Stderr+" "+r.Stdout))
}

// Author: the user log's search printed, "" if it printed nothing. A line
// without a name (a commit's header names an encoding the name's bytes
// aren't in, and git's formatting converts from it) is a user too.
func Author(out string) string {
	if name := strings.TrimSpace(out); name != "" || out == "" {
		return name
	}
	return "someone"
}

// AuthorEmail: the address of the author Zonewiki writes on a commit it
// makes for the user name (Land): name <name@zone>. From 2026-10-27 to
// 10-31 it wrote name@leaf: those commits are no longer the user's own.
func AuthorEmail(name string) string { return name + "@zone" }

// OwnEmail: the address of the author and the committer of a commit
// Zonewiki makes for itself (Zonewiki <zonewiki@localhost>).
const OwnEmail = "zonewiki@localhost"

// OwnName: the name beside OwnEmail, and Zonewiki's name where it is said
// to people (store.AppName).
const OwnName = "Zonewiki"

// WrittenFor: a commit whose author git gives as name and email is one
// Zonewiki made for user (AuthorEmail): what makes a change a user's own.
// A commit made by hand in their name, with another address, is not; nor
// is one whose author wasn't read ("").
func WrittenFor(user, name, email string) bool {
	return user != "" && name == user && email == AuthorEmail(user)
}

// PromisorWarning: what git cat-file --batch-all-objects says on stderr in
// a partial clone (git clone --filter), in git's own words (LC_ALL=C).
const PromisorWarning = "warning: This repository uses promisor remotes. Some objects may not be loaded.\n"

// excludeFromGit lists entry (e.g. /.zone/*: cache, secret key) in
// .git/info/exclude, not .gitignore, which would itself show up as an
// uncommitted change.
func excludeFromGit(wiki, entry string) {
	if st, err := os.Stat(filepath.Join(wiki, ".git")); err != nil || !st.IsDir() {
		return
	}
	info := filepath.Join(wiki, ".git", "info")
	exclude := filepath.Join(info, "exclude")
	b, err := os.ReadFile(exclude)
	if err != nil && !os.IsNotExist(err) {
		oplog.Logf("could not update %s: %v", exclude, err)
		return
	}
	text := string(b)
	for _, line := range strings.Split(text, "\n") {
		if line == entry {
			return
		}
	}
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	_ = os.Mkdir(info, 0o777)
	if err := os.WriteFile(exclude, []byte(text+entry+"\n"), 0o666); err != nil {
		oplog.Logf("could not update %s: %v", exclude, err)
	}
}

// NoDeltaForUploadsIn tells the repository at dir (its own
// .git/info/attributes, which is in no commit) not to look for differences
// between uploads when it packs (gitrepo.NoDeltaAttributes). dir is the
// store whose folder in the wiki is store (place.StoreFolder; "": the
// wiki's top); globs the folders of uploads relative to the wiki, written
// as they lie inside it (storeGlobs). Synced to disk where sync
// (Config.Sync), as what git writes there is. Nothing where dir has no
// .git.
func NoDeltaForUploadsIn(dir string, globs []string, store string, sync bool) {
	if st, err := os.Stat(filepath.Join(dir, ".git")); err != nil || !st.IsDir() {
		return
	}
	if err := addAttributes(dir, gitrepo.NoDeltaAttributes(storeGlobs(globs, store)...), sync); err != nil {
		oplog.Logf("could not update the attributes of %s: %v", dir, err)
	}
}

// KeepFilesAsStored tells the repository at dir, in its own
// .git/info/attributes too, to store and write out files byte for byte
// (gitrepo.AsStoredAttributes): called where Zonewiki makes a repository
// or takes a history into one, before the first file is added or checked
// out, since what a .gitattributes in it says is anyone's who wrote it. An
// error where it can't be written, or no repository is there: go no further then. Synced to disk where
// sync, as NoDeltaForUploadsIn's.
func KeepFilesAsStored(dir string, sync bool) error {
	if _, err := os.Stat(filepath.Join(dir, ".git")); err != nil {
		return err
	}
	return addAttributes(dir, []string{gitrepo.AsStoredAttributes}, sync)
}

// addAttributes: those of lines that the .git/info/attributes of the
// repository at dir lacks added at its end, what is there kept, also where the write fails.
func addAttributes(dir string, lines []string, sync bool) error {
	info := filepath.Join(dir, ".git", "info")
	path := filepath.Join(info, "attributes")
	b, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	text, have := string(b), strings.Split(string(b), "\n")
	add := slices.DeleteFunc(lines, func(line string) bool { return slices.Contains(have, line) })
	if len(add) == 0 {
		return nil
	}
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	_ = os.Mkdir(info, 0o777)
	write := atomicfile.Write
	if sync {
		write = atomicfile.WriteSynced
	}
	return write(path, text+strings.Join(add, "\n")+"\n")
}

// storeGlobs: the globs (folders in the wiki, "/"-separated) that can
// name a folder inside the store whose folder is store, each as it reads
// inside it: its first parts, which match store's, cut off ("*/_assets"
// in "main": "_assets"); the globs as they are for the wiki's top (""),
// each once.
func storeGlobs(globs []string, store string) []string {
	var out []string
	for _, g := range globs {
		if inner, ok := globInside(g, store); ok && !slices.Contains(out, inner) {
			out = append(out, inner)
		}
	}
	return out
}

// globInside: the glob g read inside the folder store: what is left of
// it after the parts that match store's, one by one (path.Match); false
// where a part doesn't match, a part is malformed, or nothing is left.
func globInside(g, store string) (string, bool) {
	if store == "" {
		return g, true
	}
	parts, folder := strings.Split(g, "/"), strings.Split(store, "/")
	if len(parts) <= len(folder) {
		return "", false
	}
	for i, f := range folder {
		if ok, err := path.Match(parts[i], f); err != nil || !ok {
			return "", false
		}
	}
	return strings.Join(parts[len(folder):], "/"), true
}

// ShaRE: a commit's hash as a request, a tool's argument or an imported file
// names it: 7 to 64 lowercase hex digits (SHA-1's 40, SHA-256's 64, or
// their start). Asked before such a name is used, so that nothing else (a
// branch, an option, a range) is taken for one.
var ShaRE = regexp.MustCompile(`^[0-9a-f]{7,64}$`)

// CommittedRE: the commit git commit says it made, in its first line.
var CommittedRE = regexp.MustCompile(`^\[[^\]\n]* ([0-9a-f]{7,40})\]`)

// LogRecord: a commit in git log's output with -z and a format that starts
// with \x1e: the format's text (head), and what git says of its files
// (fields: --name-status's letter and name, --numstat's counts and name,
// --name-only's names), each a field of its own. With -z a name is the
// file's own, whatever it holds; without it git quotes a name with a byte
// outside ASCII, a quote, a backslash or a control character
// ("~/alice/home/K\303\274ndigung.pdf"), which read as a path is another
// one: it named no private folder, and Changes showed it to everyone.
type LogRecord struct {
	Head   string
	Fields []string
}

// LogRecords: the commits of git log -z's output, as LogRecord says. A
// commit starts after a NUL (or at the start), which no message holds, so
// a \x1e in a subject (a tag's name in "Rename tag #…") starts none.
func LogRecords(out string) []LogRecord {
	var records []LogRecord
	if !strings.HasPrefix(out, "\x1e") {
		return nil
	}
	for _, record := range strings.Split(out[1:], "\x00\x1e") {
		records = append(records, logRecordOf(record))
	}
	return records
}

// logRecordOf: one commit of git log -z's output, without the \x1e that
// starts it.
func logRecordOf(record string) LogRecord {
	head, rest, _ := strings.Cut(record, "\x00")
	rest = strings.TrimPrefix(rest, "\n")
	var fields []string
	if rest != "" {
		fields = strings.Split(strings.TrimSuffix(rest, "\x00"), "\x00")
	}
	return LogRecord{head, fields}
}

// GitEntry is a commit of a page: its sha, day, relative date, time
// (YYYY-MM-DD HH:MM), message, author (CommitAuthor), lines added and
// deleted, and the file's path at that commit (relative to the wiki;
// another before a rename).
type GitEntry struct {
	Sha                          storage.VersionAt // shown bare at a page's doors (Sha.ID): the page names its store
	Date, Rel, Time, Msg, Author string
	Email                        string `json:"-"` // the author's address, for WrittenFor alone
	At                           int64  `json:"-"` // when it was committed (unix seconds), as LogEntry.At
	CommitMark                          // whether an assistant wrote it, which, and where its text is from
	Added, Deleted               int
	Path                         string
	Created                      bool // the commit made the file, by no rename; false where the reader isn't told (PageLog)
	Gone                         bool `json:"-"` // the commit took the file away from Path: deleted it or moved it on; false as Created is
}

// FollowMost: how many renames a file's history (GitLog) follows back.
const FollowMost = 100

// LogEntry is a commit of the wiki: sha, time (YYYY-MM-DD HH:MM), how long
// ago, message, author (CommitAuthor) and the files it changed (relative
// to the wiki) and what it did to each (Kinds, a letter a file: A added, M
// changed, D deleted; a rename is a D and an A); Hidden: how many more it
// changed that see didn't take, hidden those files (for HideCommitNames);
// outside: the files it changed that the log's paths didn't ask for, which
// are no part of Files or Hidden (for HideCommitNames too, and for what is asked
// of the whole commit: WikiChanges, UndoOffers).
type LogEntry struct {
	Sha                    storage.VersionAt // whole (String) where no page names its store
	Time, Rel, Msg, Author string
	Email                  string `json:"-"` // the author's address, for WrittenFor alone
	At                     int64  // when it was committed (unix seconds)
	CommitMark                    // whether an assistant wrote it, which, and where its text is from
	TaskMark                      // which tasks it says it changed
	Files                  []string
	Kinds                  string
	Hidden                 int
	hidden, Outside        []FileChange
}

// HiddenChanges: the files of e's commit that the log's see didn't take,
// which its reader doesn't see. For the wiki alone, which holds them
// against what a message names (HideCommitNames) and what an undo takes back:
// the access guard refuses the name to every package above it.
func (e LogEntry) HiddenChanges() []FileChange { return e.hidden }

// AddHidden: c is a file of e's commit its reader doesn't see: counted in
// Hidden and kept for HiddenChanges (the wiki's changesLog). For the wiki alone, as
// HiddenChanges.
func (e *LogEntry) AddHidden(c FileChange) {
	e.Hidden++
	e.hidden = append(e.hidden, c)
}

// LogAllArgs: GitLogAll's git log of batch commits after skip, since
// that day ("": all) of paths (none: all).
func LogAllArgs(since string, paths []string, batch, skip int) []string {
	args := []string{"log", "-z", "-n", strconv.Itoa(batch), "--skip", strconv.Itoa(skip), "--name-status", "--no-renames",
		"--date=format-local:%Y-%m-%d %H:%M", "--format=\x1e%H\x1f%ad\x1f%ar\x1f%an\x1f%ae\x1f%ct\x1f" + MarkFormat + "\x1f" + TasksFormat + "\x1f%s"}
	if since != "" {
		args = append(args, "--since="+since+" 00:00")
	}
	if len(paths) > 0 {
		args = append(append(args, "--full-diff", "--"), paths...)
	}
	return args
}

// pathSet: the paths of a log (the wiki's changesLog) to hold a commit's files against,
// as git matches a literal pathspec: each path as path.Clean leaves it, and
// whether it takes a folder only, which is what a "/" after it says ("solo/"
// is no file named solo; "solo" is the file or what is in the folder).
type pathSet map[string]bool

// PathsOf: the paths as a set, each cleaned once.
func PathsOf(paths []string) pathSet {
	set := pathSet{}
	for _, p := range paths {
		clean, folderOnly := path.Clean(p), strings.HasSuffix(p, "/")
		if was, ok := set[clean]; !ok || was {
			set[clean] = folderOnly
		}
	}
	return set
}

// Takes: the file (relative to the wiki) is one of the paths or in one
// that is a folder: the file and each folder around it, looked up; no
// paths take every file.
func (s pathSet) Takes(file string) bool {
	if len(s) == 0 {
		return true
	}
	if folderOnly, ok := s[file]; ok && !folderOnly {
		return true
	}
	for i := strings.LastIndexByte(file, '/'); i > 0; i = strings.LastIndexByte(file[:i], '/') {
		if _, ok := s[file[:i]]; ok {
			return true
		}
	}
	_, all := s["."]
	return all
}

// FileChange: a file a commit changed (relative to the wiki) and how: 'A'
// added, 'M' changed, 'D' deleted.
type FileChange struct {
	Path string
	Kind byte
}

// FileHistory: the commits that changed each file since a commit, as
// lastCommitsOf asks them file by file, in one git log: an undo of an
// import asks for thousands of files, a git process each otherwise.
type FileHistory map[string][]string

// RecentCommits: the wiki's latest commits as Changes asks them whether
// something was changed again (UndoOffers): files, for each file they
// changed, those of them that did, newest first; tasks, the tasks each
// names (its TaskMark), by sha.
type RecentCommits struct {
	Files map[string][]storage.VersionAt
	Tasks map[storage.VersionAt]TaskMark
}

// Has: the commit v (of its store) is among them.
func (r RecentCommits) Has(v storage.VersionAt) bool {
	_, ok := r.Tasks[v]
	return ok
}

// GrepHit: a line of a page that matched, the storage's (storage.GrepHit).
type GrepHit = storage.GrepHit

// UncommittedFile is a file with uncommitted changes (modified, added,
// deleted, untracked): its path in the wiki, and for a page its slug and
// title; mtime and rel are empty for a deleted file (Gone) and for one that
// is there but couldn't be looked at.
type UncommittedFile struct {
	Slug, Title, Filepath, Mtime, Rel string
	Gone                              bool
}

// CommitMessage: the message for committing a file from the uncommitted list.
func CommitMessage(fp string) commitwords.Subject {
	if strings.HasSuffix(fp, ".md") {
		return commitwords.PageSaved.Say(strings.TrimSuffix(fp, ".md"))
	}
	return commitwords.PageUpdated.Say(fp)
}
