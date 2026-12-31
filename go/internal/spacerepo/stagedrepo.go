// The staged repository of zonewiki space adopt: a repository Zonewiki
// makes itself in adopt's temp folder (AdoptTemp), which
// fetches the source's branch from its skeleton, is checked and gets
// Zonewiki's commit. Its git runs are this package's operations (the guard
// of git's argument lists): each names what it does. No git here ever
// runs in or on the source.

package spacerepo

import (
	"bufio"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"zonewiki/internal/commitwords"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/history"
)

// stagedTimeout: how long one git call of a stage may take: the fetch
// of a whole history.
const stagedTimeout = time.Hour

// StagedRepo: the staged repository at Dir, its git calls ended with
// Ctx (a signal's), syncing what git writes where Sync (Config.Sync).
type StagedRepo struct {
	Dir  string
	Ctx  context.Context
	Sync bool
}

// TreeEntry: one line of the staged head's listing (ls-tree -r): its
// mode, type (blob, commit for a gitlink), object id and slash path.
type TreeEntry struct {
	Mode, Type, ID, Path string
}

// run: git in the staged repository with env added, its output; an
// error naming the git command and what it said where it fails.
func (s StagedRepo) run(env []string, args ...string) (string, error) {
	ctx := s.Ctx
	if ctx == nil {
		ctx = context.Background()
	}
	res := gitrepo.Repo{Dir: s.Dir, Sync: s.Sync}.Run(ctx, gitrepo.Call{Timeout: stagedTimeout, Env: env}, args...)
	return res.Stdout, history.GitError(gitVerb(args), res)
}

// gitVerb: the command of git's arguments args, past the -c pairs and
// the other switches before it.
func gitVerb(args []string) string {
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "-c":
			i++
		case !strings.HasPrefix(args[i], "-"):
			return args[i]
		}
	}
	return "git"
}

// Init: the repository made at Dir (there, empty) with no template (no
// hooks or config the host's init.templateDir would copy), of SHA-1
// objects whatever the host's default (the folder's are: A1 reads its
// head as 40 hex digits; SHA-256 is the git row's refusal), checked out
// without symlinks and without line-ending conversion (F13), committing
// as Zonewiki (ownCommitter), .zone kept out (history.ExcludeState), its
// files as they are stored (history.KeepFilesAsStored).
func (s StagedRepo) Init() error {
	steps := [][]string{{"init", "-q", "--template=", "--object-format=sha1"}, {"config", "core.symlinks", "false"}, {"config", "core.autocrlf", "false"},
		{"config", "user.email", history.OwnEmail}, {"config", "user.name", history.OwnName}}
	for _, args := range steps {
		if _, err := s.run(nil, args...); err != nil {
			return err
		}
	}
	history.ExcludeState(s.Dir)
	return history.KeepFilesAsStored(s.Dir, s.Sync)
}

// FetchSkeleton: the branch of the skeleton at skel (adopt.MakeSkeleton,
// a repository with no config) fetched into the same branch here, every
// object checked (transfer.fsckObjects), no tag; then HEAD on branch. An
// error where git refuses an object or the ref's name, or the skeleton's
// objects are of another hash (SHA-256).
func (s StagedRepo) FetchSkeleton(skel, branch string) error {
	ref := "refs/heads/" + branch
	steps := [][]string{{"check-ref-format", ref}, {"-c", "transfer.fsckObjects=true", "fetch", "--quiet", "--no-tags", "--update-head-ok", skel, ref + ":" + ref},
		{"symbolic-ref", "HEAD", ref}}
	for _, args := range steps {
		if _, err := s.run(nil, args...); err != nil {
			return err
		}
	}
	return nil
}

// ListHead: every blob and gitlink of the head's tree, at any depth, no
// replace ref read (HistoryGit's switches).
func (s StagedRepo) ListHead() ([]TreeEntry, error) {
	git, err := HistoryGit(s.Dir)
	if err != nil {
		return nil, err
	}
	out, err := s.run(nil, append(git, "ls-tree", "-r", "-z", "--full-tree", "HEAD")...)
	if err != nil {
		return nil, err
	}
	var entries []TreeEntry
	if out == "" {
		return nil, nil // an empty tree (a history of empty commits)
	}
	for line := range strings.SplitSeq(strings.TrimSuffix(out, "\x00"), "\x00") {
		meta, rel, ok := strings.Cut(line, "\t")
		f := strings.Fields(meta)
		if !ok || len(f) != 3 || rel == "" {
			return nil, fmt.Errorf("git ls-tree said a line it doesn't write: %q", line)
		}
		entries = append(entries, TreeEntry{Mode: f[0], Type: f[1], ID: f[2], Path: rel})
	}
	return entries, nil
}

// ReadBlob: the bytes of the blob id, as stored (no filter, no
// conversion).
func (s StagedRepo) ReadBlob(id string) ([]byte, error) {
	out, err := s.run(nil, "cat-file", "blob", id)
	return []byte(out), err
}

// CheckOut: the head's files written into Dir, as reset --hard writes
// them.
func (s StagedRepo) CheckOut() error {
	_, err := s.run(nil, "reset", "-q", "--hard", "HEAD")
	return err
}

// CommitAdopted: Zonewiki's commit on the head, with message, the paths
// add added first (the .gitignore the stage wrote), by Zonewiki at the
// date at (seconds, UTC) for committer and author, so that a second
// stage of the same head makes the same sha; no hook (--no-verify, F8),
// empty where nothing is added. Its sha.
func (s StagedRepo) CommitAdopted(message commitwords.Subject, at int64, add ...string) (string, error) {
	if len(add) > 0 {
		if _, err := s.run(nil, append([]string{"add", "--"}, add...)...); err != nil {
			return "", err
		}
	}
	if _, err := s.run(zonewikiCommitter(at), "commit", "-q", "--no-verify", "--allow-empty", "-m", string(message)); err != nil {
		return "", err
	}
	out, err := s.run(nil, "rev-parse", "--verify", "HEAD")
	return strings.TrimSpace(out), err
}

// ZoneAuthorsIn: whether a commit of the head's history in the
// repository at dir is authored by a user of a Zonewiki (…@zone>) or a
// leaf (…@leaf>), and whether the message of one names such a user as its
// co-author (namesZoneUser).
// Both are judged by the text the history shows, which git converts to
// UTF-8 from the encoding a commit's header names; no mailmap or replace
// ref is heeded (HistoryGit). An error where git fails or can't convert a
// commit (convertible), never "none" (F3, F10).
func ZoneAuthorsIn(ctx context.Context, dir string) (author, coAuthor bool, err error) {
	git, err := HistoryGit(dir)
	if err != nil {
		return false, false, err
	}
	repo := StagedRepo{Dir: dir, Ctx: ctx}
	var encoded []string // the commits git converts
	read, err := repo.records("", 4, func(f []string) bool {
		id, encoding, by, message := f[0], f[1], f[2], f[3]
		author = author || strings.Contains(by, "@zone>") || strings.Contains(by, "@leaf>")
		coAuthor = coAuthor || namesZoneUser(message)
		if encoding != "" && !strings.EqualFold(encoding, "UTF-8") && !strings.EqualFold(encoding, "UTF8") {
			encoded = append(encoded, id)
		}
		return author && coAuthor
	}, append(git, "log", "-z", "--no-show-signature", "--encoding=UTF-8", "--format=%H%x00%e%x00%an <%ae>%x00%B", "HEAD")...)
	if err != nil || read == 0 {
		return false, false, fmt.Errorf("git can't read the history, to see whether it names a Zonewiki's user as author or co-author: %w", cmp.Or(err, errors.New("it said none")))
	}
	if author || coAuthor || len(encoded) == 0 {
		return author, coAuthor, nil
	}
	return false, false, repo.convertible(git, encoded)
}

// namesZoneUser: message holds "name <name@zone>" for some name, in any
// case, or the same of a leaf: anywhere, not in its trailers alone, as
// sign-up's search of the history (storage.LogAsk.Author) takes such a name
// for one with a past here. Every co-writer the history shows
// (history.CommitMarkOfMessage) is written so.
func namesZoneUser(message string) bool {
	parts := strings.Split(strings.ReplaceAll(strings.ToLower(message), "@leaf>", "@zone>"), "@zone>")
	for _, before := range parts[:len(parts)-1] {
		i := strings.LastIndex(before, " <")
		if i >= 0 && before[i+2:] != "" && strings.HasSuffix(before[:i], before[i+2:]) {
			return true
		}
	}
	return false
}

// convertible: an error where git can't convert one of commits, whose
// headers name an encoding, to UTF-8: it shows such a commit as it is and
// says nothing, but leaves the header's encoding line, which it drops from
// one it converted. One whose author line isn't one name and address then is
// an error too: lost (under UTF-16, whose bytes git commit doesn't write), or
// with a second address, by which the history's search finds the commit.
func (s StagedRepo) convertible(git, commits []string) error {
	bad, first := 0, ""
	read, err := s.records(strings.Join(commits, "\n")+"\n", 1, func(f []string) bool {
		header, _, _ := strings.Cut(f[0], "\n\n")
		_, author, _ := strings.Cut(header, "\nauthor ")
		author, _, _ = strings.Cut(author, "\n")
		if strings.Count(author, "<") != 1 || strings.Contains(header, "\nencoding ") {
			if bad++; bad == 1 {
				first, _, _ = strings.Cut(header, "\n") // commit ID
			}
		}
		return false
	}, append(git, "log", "-z", "--no-walk=unsorted", "--stdin", "--no-show-signature", "--no-color", "--encoding=UTF-8", "--format=raw")...)
	switch {
	case err != nil:
		return fmt.Errorf("git can't read the history's commits in another encoding: %w", err)
	case bad > 0:
		return fmt.Errorf("git can't convert %d of the history's commits from the encoding their headers name (the first: %s), so whether they name a Zonewiki's user can't be told: adopt a history whose commits name the encoding they are in", bad, first)
	case read != len(commits):
		return fmt.Errorf("git read %d of the history's %d commits in another encoding", read, len(commits))
	}
	return nil
}

// records: git's output of args (-z), input on its stdin, read as it
// comes: each record of n fields, each ended by a NUL (--format=raw ends
// its last by the output's end), handed to see until it answers true
// (enough). How many were read; an error where git fails or ends within a
// record.
func (s StagedRepo) records(input string, n int, see func(fields []string) bool, args ...string) (read int, err error) {
	ctx := cmp.Or(s.Ctx, context.Background())
	res := gitrepo.Repo{Dir: s.Dir, Sync: s.Sync}.Stream(ctx, gitrepo.Call{Timeout: stagedTimeout, Input: input}, func(out io.Reader) bool {
		br := bufio.NewReaderSize(out, 64<<10)
		for {
			fields := make([]string, n)
			for i := range fields {
				field, end := br.ReadString(0)
				switch {
				case end == nil:
				case !errors.Is(end, io.EOF):
					err = end
					return false
				case i == 0 && field == "":
					return false // all read
				case i < n-1 || field == "":
					err = errors.New("git's output ended within a commit")
					return false
				}
				fields[i] = strings.TrimSuffix(field, "\x00")
			}
			read++
			if see(fields) {
				return true
			}
		}
	}, args...)
	return read, cmp.Or(history.GitError(gitVerb(args), res), err)
}

// StagedHistory: what the staged head's history holds, which adopt's
// report tells the admin before members read it (design-8 section 5):
// its commits, the people named in them (each author's and committer's
// name and address as written, as members read them) and every path a
// commit of it ever held.
type StagedHistory struct {
	Commits, People int
	Paths           map[string]bool
}

// History: the head's history, read with HistoryGit's switches (no
// mailmap folds two people into one, no replace ref hides a commit),
// each commit's author and committer, each commit's paths against every
// parent (--diff-merges=separate, whatever the host's log.diffMerges:
// what only a merge's resolution added is named too), no rename paired
// (a rename's old name is a path it held); an error where git fails,
// never an empty history.
func (s StagedRepo) History() (StagedHistory, error) {
	git, err := HistoryGit(s.Dir)
	if err != nil {
		return StagedHistory{}, err
	}
	people, err := s.run(nil, append(git, "log", "-z", "--no-show-signature", "--format=%an <%ae>%x00%cn <%ce>", "HEAD")...)
	if err != nil {
		return StagedHistory{}, fmt.Errorf("git can't read the history's commits: %w", err)
	}
	paths, err := s.run(nil, append(git, "log", "-z", "--no-show-signature", "--format=", "--name-only", "--no-renames", "--diff-merges=separate", "HEAD")...)
	if err != nil {
		return StagedHistory{}, fmt.Errorf("git can't read the paths of the history: %w", err)
	}
	if people == "" {
		return StagedHistory{}, fmt.Errorf("git said no commit of the head's history")
	}
	h, who := StagedHistory{Paths: map[string]bool{}}, map[string]bool{}
	fields := strings.Split(strings.TrimSuffix(people, "\x00"), "\x00")
	if len(fields)%2 != 0 {
		return StagedHistory{}, fmt.Errorf("git named an author without a committer in the history")
	}
	for i := 0; i < len(fields); i += 2 {
		h.Commits++
		who[fields[i]], who[fields[i+1]] = true, true
	}
	for p := range strings.SplitSeq(paths, "\x00") {
		if p = strings.TrimLeft(p, "\n"); p != "" {
			h.Paths[p] = true
		}
	}
	h.People = len(who)
	return h, nil
}
