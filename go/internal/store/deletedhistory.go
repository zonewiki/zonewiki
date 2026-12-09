// What the history says about files taken away: the commits that deleted
// a file or renamed it, and the file's last text before (Deleted Pages,
// docs/spec/navigation.md, reads its pages from them). Facts only: which
// of them are pages, whose place they left and who may read them is
// content's and access's.

package store

import (
	"strconv"
	"strings"
	"zonewiki/internal/history"
)

// Removal: a commit that took a file away: deleted it, or renamed it (To,
// its new path), with its first parent (whose tree has the file's last
// text) and its day (YYYY-MM-DD).
type Removal struct{ Sha, Parent, Date, Path, To string }

// Head: the commit HEAD is at; "" for none, or where git couldn't say.
func (st *Store) Head() string {
	return strings.TrimSpace(st.RunGit("rev-parse", "--verify", "-q", "HEAD").Stdout)
}

// RemovalsSince: the files the commits up to head (Head's answer) took
// away, newest first, renames as git finds them against each commit's
// first parent (a root commit's none): only those since known where head's
// history has known, all of them otherwise (all true: known was "", or
// the history was rewritten). ok false where git couldn't give the log,
// or for a known or head that isn't a commit id.
func (st *Store) RemovalsSince(known, head string) (all bool, rs []Removal, ok bool) {
	if !history.ShaRE.MatchString(head) || known != "" && !history.ShaRE.MatchString(known) {
		return false, nil, false
	}
	revs := head
	if known != "" && st.RunGit("merge-base", "--is-ancestor", known, head).Code == 0 {
		revs = known + ".." + head
	}
	r := st.RunGit("log", "-M", "--diff-filter=DR", "--format=%x1e%H\t%P\t%as", "--name-status", "-z", revs)
	if r.Code != 0 {
		return false, nil, false
	}
	for _, record := range history.LogRecords(r.Stdout) {
		sha, parent, date := removalCommit(record.Head)
		if parent == "" {
			continue
		}
		// -z --name-status: a status, then its path, or a rename's two.
		for f := record.Fields; len(f) >= 2; {
			rm := Removal{Sha: sha, Parent: parent, Date: date, Path: f[1]}
			if strings.HasPrefix(f[0], "R") && len(f) >= 3 {
				rm.To, f = f[2], f[3:]
			} else {
				f = f[2:]
			}
			rs = append(rs, rm)
		}
	}
	return revs == head, rs, true
}

// removalCommit: a commit as "%H\t%P\t%as" reads: its sha, its first
// parent ("" for none) and its day.
func removalCommit(line string) (sha, parent, date string) {
	parts := strings.SplitN(line, "\t", 3)
	if len(parts) > 1 {
		if ps := strings.Fields(parts[1]); len(ps) > 0 {
			parent = ps[0]
		}
	}
	if len(parts) > 2 {
		date = parts[2]
	}
	return parts[0], parent, date
}

// RemovedTexts: each removal's file (Path) as its Parent has it, from one
// git ("" where git has none there, and for a name or parent with a line
// break, as the batch is a line a name); ok false where git failed, the
// texts then those it gave before.
func (st *Store) RemovedTexts(rs []Removal) (texts []string, ok bool) {
	texts = make([]string, len(rs))
	var ask []string
	for _, rm := range rs {
		if !strings.ContainsAny(rm.Parent+rm.Path, "\n\r") {
			ask = append(ask, rm.Parent+":"+rm.Path)
		}
	}
	if len(ask) == 0 {
		return texts, true
	}
	// cat-file --batch: "<sha> blob <size>\n<content>\n" an object, "<name> missing\n" for none.
	r := st.RunGitIn(history.GitTimeout, strings.Join(ask, "\n")+"\n", "cat-file", "--batch")
	out := r.Stdout
	for i, rm := range rs {
		if strings.ContainsAny(rm.Parent+rm.Path, "\n\r") {
			continue
		}
		line, rest, _ := strings.Cut(out, "\n")
		f := strings.Fields(line)
		size, err := 0, error(nil)
		if len(f) == 3 && f[1] == "blob" {
			size, err = strconv.Atoi(f[2])
		}
		if len(f) != 3 || f[1] != "blob" || err != nil || size > len(rest) {
			out = rest
			continue
		}
		texts[i] = rest[:size]
		out = strings.TrimPrefix(rest[size:], "\n")
	}
	return texts, r.Code == 0
}

// LastRemoval: the newest commit that took the file rel away and that
// took accepts (asked newest first, each with its To: a log of the one
// file sees a rename away as a deletion); ok false for none, and where git
// couldn't say, also where to one of them went: then no older one answers
// in its place.
func (st *Store) LastRemoval(rel string, took func(Removal) bool) (Removal, bool) {
	r := st.RunGit("log", "--format=%H\t%P\t%as", "--diff-filter=D", "--", rel)
	if r.Code != 0 {
		return Removal{}, false
	}
	for _, line := range strings.Split(strings.TrimSpace(r.Stdout), "\n") {
		rm := Removal{Path: rel}
		if rm.Sha, rm.Parent, rm.Date = removalCommit(line); rm.Parent == "" {
			continue
		}
		var known bool
		if rm.To, known = st.renamedAway(rel, rm.Sha); !known {
			return Removal{}, false
		}
		if took(rm) {
			return rm, true
		}
	}
	return Removal{}, false
}

// Removed: whether the commit sha took the file rel away (its first parent
// has it, sha hasn't), where to (to, its new path; "" for a deletion), and
// rel's last version before sha (the newest commit before it that changed
// rel). ok false otherwise, for a sha that isn't a commit id, and where
// git couldn't say whether sha has rel (a failed ls-tree is no "absent")
// or where it went.
func (st *Store) Removed(sha, rel string) (to, version string, ok bool) {
	if !history.ShaRE.MatchString(sha) {
		return "", "", false
	}
	if at := st.RunGit("ls-tree", "-z", sha, "--", rel); at.Code != 0 || at.Stdout != "" || st.RunGit("cat-file", "-e", sha+"^:"+rel).Code != 0 {
		return "", "", false
	}
	if to, ok = st.renamedAway(rel, sha); !ok {
		return "", "", false
	}
	r := st.RunGit("log", "-1", "--format=%H", sha+"^", "--", rel)
	if version = strings.TrimSpace(r.Stdout); r.Code != 0 || version == "" {
		return "", "", false
	}
	return to, version, true
}

// renamedAway: the path the file rel went to in the commit sha, as git
// finds renames in it against its first parent (as RemovalsSince reads
// them): "" when sha deleted it, or didn't take it away; ok false where
// git couldn't give the commit's changes.
func (st *Store) renamedAway(rel, sha string) (to string, ok bool) {
	r := st.RunGit("diff-tree", "-M", "-r", "--name-status", "-z", sha+"^", sha)
	if r.Code != 0 {
		return "", false
	}
	f := strings.Split(strings.TrimSuffix(r.Stdout, "\x00"), "\x00")
	for len(f) >= 2 {
		if strings.HasPrefix(f[0], "R") && len(f) >= 3 {
			if f[1] == rel {
				return f[2], true
			}
			f = f[3:]
		} else {
			f = f[2:]
		}
	}
	return "", true
}
