// A page's history as git keeps it, read for the layers above, which ask
// these operations and pass git no arguments of their own: a file's log
// (FileLog), what commits renamed (CommitsRenames). Beside versions.go,
// which reads a page's versions from such a log. Who may see any of it is
// decided above, with the same inputs as before; these only read.

package store

import (
	"fmt"
	"strconv"
	"strings"
	"zonewiki/internal/history"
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
	args := []string{"log"}
	if max > 0 {
		args = append(args, "-n", strconv.Itoa(max))
	}
	args = append(args, "-z", "--raw", "--numstat", "--date=format-local:%Y-%m-%d %H:%M",
		"--format=\x1e%H\x1f%as\x1f%ar\x1f%ad\x1f%an\x1f"+history.MarkFormat+"\x1f%s", from, "--", rel)
	r := st.RunGit(args...)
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
		parts := strings.SplitN(record.Head, "\x1f", 8)
		if len(parts) != 8 {
			continue
		}
		e := GitEntry{Sha: parts[0], Date: parts[1], Rel: parts[2], Time: parts[3], Author: st.CommitAuthor(parts[4]),
			Msg: parts[7], CommitMark: history.CommitMarkOf(parts[5], parts[6]), Path: rel}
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
	out := st.RunGitIn(history.GitTimeout, strings.Join(asked, "\n")+"\n", "diff-tree", "--stdin", "--root", "-M", "-r", "--name-status", "-z").Stdout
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
