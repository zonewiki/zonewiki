// The commit of a last save cut short that neither the branch's log nor its
// file names (MendHistory), but for a cut last line of the log: git had it on
// the disk, not yet the log's line, or not all of it.
// It is never put on the branch, as another branch's looks the same: it is
// passed over where it holds nothing but what the saved note says of that
// save, or is broken itself, and named among the commits given up.

package gitrepo

import (
	"slices"
	"strconv"
	"strings"
)

// passOver: the one commit on the Head of last, the note's last line, not
// closed, that may be passed over: made in the line's minute and on nothing
// else, and broken itself, or changing nothing but the line's files. "":
// none, or that can't be told, and othersWork then refuses for any there.
func (m *historyMend) passOver(last SavedLanding) string {
	var on []string
	for id, c := range m.commits {
		if slices.Contains(c.parents, last.Head) {
			on = append(on, id)
		}
	}
	if len(on) != 1 {
		return ""
	}
	id, c := on[0], m.commits[on[0]]
	if len(c.parents) != 1 || c.at < last.At || c.at > last.At+landingTakes ||
		slices.ContainsFunc(m.landings, func(l SavedLanding) bool { return l.Made == id }) {
		return ""
	}
	if checked := m.check(id); checked.Code != 0 {
		if lost, err := m.lost(checked, id); err != nil || len(lost) == 0 {
			return ""
		}
		return id // no branch's newest whole commit, whoever made it
	}
	if !m.changesOnly(id, last) {
		return ""
	}
	return id
}

// changesOnly: whether the commit id differs from the landing's Head, in
// one path at least, and only in the landing's files, each as noted.
func (m *historyMend) changesOnly(id string, l SavedLanding) bool {
	was, ok := m.files(l.Head)
	if !ok {
		return false
	}
	is, ok := m.files(id)
	if !ok {
		return false
	}
	changed := 0
	for path, file := range is {
		if file == was[path] {
			continue
		}
		if noted := l.Files[path]; noted == nil || strconv.FormatInt(noted[1], 10) != file.size {
			return false
		}
		changed++
	}
	for path := range was {
		if _, there := is[path]; there {
			continue
		}
		if noted, named := l.Files[path]; !named || noted != nil {
			return false
		}
		changed++
	}
	return changed > 0
}

// treeFile: a file in a commit: its mode, type and object, and its size as
// git writes it.
type treeFile struct{ object, size string }

// files: the commit id's files by their paths; not ok where git doesn't
// list them all. By ls-tree, which reads no index: a torn one stops
// diff-tree.
func (m *historyMend) files(id string) (files map[string]treeFile, ok bool) {
	listed := m.ask("ls-tree", "-r", "-l", "-z", "--full-tree", id)
	if listed.Code != 0 {
		return nil, false
	}
	files = map[string]treeFile{}
	for _, line := range strings.FieldsFunc(listed.Stdout, func(c rune) bool { return c == 0 }) {
		about, path, _ := strings.Cut(line, "\t")
		f := strings.Fields(about)
		if len(f) != 4 {
			return nil, false
		}
		files[path] = treeFile{strings.Join(f[:3], " "), f[3]}
	}
	return files, true
}
