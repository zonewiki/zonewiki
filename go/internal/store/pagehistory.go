// A page's history as git keeps it, read for the layers above, which ask
// these operations and pass git no arguments of their own: a file's log
// (FileLog). What a page's file has not yet committed, and a version's
// diff, are content's, from the history (content/unversioned.go,
// versions.go). Who may see any of it is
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
// Tests' alone: no code of Zonewiki calls it, and it takes git's ids
// (history.ShaRE), no other store's.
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
		parts := strings.SplitN(record.Head, "\x1f", 10)
		if len(parts) != 10 {
			continue
		}
		e := GitEntry{Sha: parts[0], Date: parts[1], Rel: parts[2], Time: parts[3], Author: st.CommitAuthor(parts[4]), Email: parts[5],
			Msg: parts[9], CommitMark: history.CommitMarkOf(parts[6], parts[7], parts[8]), Path: rel}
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
// (ownDiff): the attributes of no tree (GIT_ATTR_SOURCE set to the empty
// tree's id), none where git couldn't say what that is, nor where the
// wiki has no .git, as git then refuses the variable. A .git that can't be read keeps it.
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
