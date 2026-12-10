// A page's history as git keeps it, read for the layers above, which ask
// these operations and pass git no arguments of their own: a file's log
// (FileLog), what commits renamed (CommitsRenames), what a page's file
// has not yet committed (UncommittedDiff, PageChange). Beside versions.go,
// which reads a page's versions from such a log. Who may see any of it is
// decided above, with the same inputs as before; these only read. What
// diffs or counts a file's lines reads the files' own text: not what the
// repository's config (diff.external, a textconv) or a committed
// .gitattributes (-diff) makes of it (ownDiff).

package store

import (
	"fmt"
	"strconv"
	"strings"
	"time"
	"zonewiki/internal/history"
	"zonewiki/internal/oplog"
)

// FileLog: the commits of the file rel (relative to the wiki), newest
// first, from HEAD (before "") or from the first parent of the commit
// before on, at most max (0: all), with what each did to it (GitEntry: Created,
// Added, Deleted); no rename followed. An error where git couldn't give it
// (LogError), or before isn't a commit's id.
func (st *Store) FileLog(before, rel string, max int) ([]GitEntry, error) {
	from := "HEAD"
	if before != "" {
		if !history.ShaRE.MatchString(before) {
			return nil, fmt.Errorf("not a commit: %q", before)
		}
		from = before + "^"
	}
	args := []string{"log", "--no-textconv", "--no-ext-diff"}
	if max > 0 {
		args = append(args, "-n", strconv.Itoa(max))
	}
	args = append(args, "-z", "--raw", "--numstat", "--date=format-local:%Y-%m-%d %H:%M",
		"--format=\x1e%H\x1f%as\x1f%ar\x1f%ad\x1f%an\x1f%ae\x1f"+history.MarkFormat+"\x1f%s", from, "--", rel)
	r := st.ownDiff("", args...)
	if err := st.LogError(r, "log of "+rel); err != nil {
		return nil, err
	}
	return st.parseFileLog(r.Stdout, rel), nil
}

// parseFileLog: FileLog's records of the file rel (git log -z --raw
// --numstat with FileLog's format).
func (st *Store) parseFileLog(out, rel string) []GitEntry {
	var entries []GitEntry
	for _, record := range history.LogRecords(out) {
		parts := strings.SplitN(record.Head, "\x1f", 9)
		if len(parts) != 9 {
			continue
		}
		e := GitEntry{Sha: parts[0], Date: parts[1], Rel: parts[2], Time: parts[3], Author: st.CommitAuthor(parts[4]), Email: parts[5],
			Msg: parts[8], CommitMark: history.CommitMarkOf(parts[6], parts[7]), Path: rel}
		// --raw: ":100644 100644 <sha> <sha> M" and the name, a field each
		// (A: the commit made the file); --numstat: "added\tdeleted\tname".
		// A log of one path: no rename in it.
		for i := 0; i < len(record.Fields); i++ {
			field := record.Fields[i]
			if strings.HasPrefix(field, ":") {
				f := strings.Fields(field)
				e.Created = e.Created || (len(f) > 0 && strings.HasPrefix(f[len(f)-1], "A"))
				i++ // its name
				continue
			}
			if cols := strings.SplitN(field, "\t", 3); len(cols) == 3 {
				if n, err := strconv.Atoi(cols[0]); err == nil {
					e.Added += n
				}
				if n, err := strconv.Atoi(cols[1]); err == nil {
					e.Deleted += n
				}
			}
		}
		entries = append(entries, e)
	}
	return entries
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

// UncommittedDiff: what is changed in the file at path since its last
// commit, as a patch (a file never committed: all of it added); "" for
// none. An error where git couldn't say (a failed or timed-out status or
// diff), not "" as if there were none.
func (st *Store) UncommittedDiff(path string) (string, error) {
	rel, _ := st.WikiRel(path)
	status := st.RunGit("status", "--porcelain", "--", rel)
	if status.Code != 0 {
		return "", fmt.Errorf("git couldn't say whether %s is committed (exit %d): %s", rel, status.Code, strings.TrimSpace(status.Stderr))
	}
	if strings.HasPrefix(status.Stdout, "??") {
		// --no-index exits 1 where the files differ, as a new one always
		// does from /dev/null: an answer, which is never empty (an empty
		// file is still "new file mode"). An exit 1 with nothing is a
		// failure: a file it couldn't read, a git that couldn't start.
		r := st.ownDiff("", "diff", "--no-textconv", "--no-ext-diff", "--no-index", "--", "/dev/null", rel)
		if r.Code != 0 && (r.Code != 1 || r.Stdout == "") {
			return "", fmt.Errorf("git couldn't show %s (exit %d): %s", rel, r.Code, strings.TrimSpace(r.Stderr))
		}
		return r.Stdout, nil
	}
	// diff-files, not diff: git diff writes back the index it has
	// refreshed, GIT_OPTIONAL_LOCKS or not, and a commit beside it fails.
	r := st.ownDiff("", "diff-files", "--no-textconv", "--no-ext-diff", "-p", "--", rel)
	if r.Code != 0 {
		return "", fmt.Errorf("git couldn't show what changed in %s (exit %d): %s", rel, r.Code, strings.TrimSpace(r.Stderr))
	}
	return r.Stdout, nil
}

// PageChange: whether the page's file differs from its last commit, or
// was never committed (dirty; git status of rel, the file as the page's
// slug names it), and else when the file at path (where the page's slug
// leads) was last committed under this name (zero where git has no such
// commit or couldn't say); ok false where git failed (what it gave then
// is no answer to keep).
func (st *Store) PageChange(rel, path string) (dirty bool, at time.Time, ok bool) {
	// Single-file status: much cheaper than the whole tree's. Without the
	// optional lock, so that asking doesn't write the index it is stamped by
	// (git refreshes it after a look, for as long as a file is as new as it).
	r := st.RunGit("status", "--porcelain", "--untracked-files=all", "--", rel)
	if strings.TrimSpace(r.Stdout) != "" {
		return true, time.Time{}, r.Code == 0
	}
	ok = r.Code == 0
	if rel, in := st.WikiRel(path); in {
		// The file is as committed under this name, so its latest commit is
		// this name's (no --follow, which walks the whole history: 0.1 s at
		// 200,000 commits, where the commit-graph's filters answer in 5 ms).
		r := st.RunGit("log", "-n", "1", "--format=%at", "--", rel)
		if secs, err := strconv.ParseInt(strings.TrimSpace(r.Stdout), 10, 64); err == nil {
			at = time.Unix(secs, 0)
		}
		ok = ok && r.Code == 0
	}
	return false, at, ok
}

// ownDiff: RunGitIn for a git that diffs or counts lines (its args with
// --no-textconv and --no-ext-diff, where git takes them), with the
// attributes of no tree (GIT_ATTR_SOURCE, git 2.40 on), so that a
// .gitattributes committed in the wiki (a sync or a hand edit can put one
// there: "*.md -diff") neither makes a page's diff "Binary files …
// differ" nor its counts 0. .git/info/attributes, which Zonewiki writes
// (gitrepo.NoDeltaAttributes), still holds. An older git ignores the
// variable and reads the tree's, as before; so does a call where git
// couldn't say what the empty tree is.
func (st *Store) ownDiff(input string, args ...string) GitResult {
	return st.RunGitEnv(history.GitTimeout, input, st.ownEnv(), args...)
}

// ownEnv: the environment of a git that reads the wiki's text as text
// (ownDiff, GrepText): the attributes of no tree (GIT_ATTR_SOURCE set to
// the empty tree's id), none where git couldn't say what that is, nor
// where the wiki has no .git, as git then refuses the variable (a grep
// with --no-index failed). A .git that can't be read keeps it.
func (st *Store) ownEnv() []string {
	if there, err := history.HasGitDir(st.Cfg.Data); !there && err == nil {
		return nil
	}
	if id := st.emptyTreeID(); id != "" {
		return []string{"GIT_ATTR_SOURCE=" + id}
	}
	return nil
}

// emptyTreeID: the empty tree's id in the wiki's repository, as git says
// it (it depends on the repository's object format, SHA-1 or SHA-256),
// asked once a repository; "" where git couldn't say, which is kept for a
// minute (logged), so a git that keeps failing isn't asked again at every
// diff, nor one that failed once left out until a restart (the diffs of
// that minute go on as before: GIT_ATTR_SOURCE left out).
func (st *Store) emptyTreeID() string {
	data, now := st.Cfg.Data, st.Now()
	st.emptyTree.Lock()
	dir, id, failed := st.emptyTree.dir, st.emptyTree.id, st.emptyTree.failed
	st.emptyTree.Unlock()
	if dir == data && (id != "" || now.Sub(failed) < time.Minute) {
		return id
	}
	r := st.RunGit("hash-object", "-t", "tree", "--stdin")
	id = strings.TrimSpace(r.Stdout)
	if r.Code != 0 || (len(id) != 40 && len(id) != 64) || strings.Trim(id, "0123456789abcdef") != "" {
		oplog.Logf("git couldn't say what the empty tree is (%d: %s): a page's diffs follow a committed .gitattributes for a minute", r.Code, oplog.Printable(strings.TrimSpace(r.Stderr)))
		id = ""
	}
	st.emptyTree.Lock()
	st.emptyTree.dir, st.emptyTree.id, st.emptyTree.failed = data, id, now
	st.emptyTree.Unlock()
	return id
}
