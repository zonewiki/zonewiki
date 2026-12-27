// The commit of a last save cut short that neither the branch's log nor its
// file names (MendHistory), but for a cut last line of the log: git had it on
// the disk, not yet the log's line, or not all of it.
// It is never put on the branch, as another branch's looks the same: it is
// passed over where it holds nothing but what the saved note says of that
// save, or is broken itself, and named among the commits given up.
// So are the broken ones that an earlier start gave up for the same commit.

package gitrepo

import (
	"maps"
	"slices"
	"strconv"
	"strings"
)

// passOver: the one commit on the Head of last, the note's last line, not
// closed, that may be passed over, but for those given up before: made in
// the line's minute and on nothing else, and broken itself, or changing
// nothing but the line's files. "": none, or that can't be told, and
// beside then refuses for any whole one there.
func (m *historyMend) passOver(last SavedLanding) string {
	var on []string
	for id, c := range m.commits {
		if slices.Contains(c.parents, last.Head) && !slices.Contains(m.stale, id) {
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
	whole, broken := m.looked(id)
	if broken || whole && m.changesOnly(id, last) { // a broken one is no branch's newest whole commit, whoever made it
		return id
	}
	return ""
}

// looked: whether the commit id is whole, or broken: something that it or
// what it stands on needs is lost. Neither: that can't be told.
func (m *historyMend) looked(id string) (whole, broken bool) {
	checked := m.check(id)
	if checked.Code == 0 {
		return true, false
	}
	lost, err := m.lost(checked, id)
	return false, err == nil && len(lost) > 0
}

// isWhole: whether the commit id is whole (looked).
func (m *historyMend) isWhole(id string) bool {
	whole, _ := m.looked(id)
	return whole
}

// givenUpBefore: the commits on last's Head from before its line, broken by
// themselves: the branch was at Head by then, so an earlier start gave them up
// for that, and they lie there still.
func (m *historyMend) givenUpBefore(last SavedLanding) (ids []string) {
	for _, id := range slices.Sorted(maps.Keys(m.commits)) {
		c := m.commits[id]
		if len(c.parents) == 0 || c.parents[0] != last.Head || c.at == 0 || c.at >= last.At {
			continue
		}
		if _, broken := m.alone(id); broken {
			ids = append(ids, id)
		}
	}
	return ids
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

// holdsOneOf: whether the commit id has at least one of the landing's files
// as noted: there with that size, or not there.
func (m *historyMend) holdsOneOf(id string, l SavedLanding) bool {
	is, ok := m.files(id)
	for path, noted := range l.Files {
		file, there := is[path]
		if ok && there == (noted != nil) && (!there || strconv.FormatInt(noted[1], 10) == file.size) {
			return true
		}
	}
	return false
}

// sameFiles: whether two commits hold the same files, one at least: a git
// that says nothing isn't taken for two empty ones.
func (m *historyMend) sameFiles(a, b string) bool {
	in, ok := m.files(a)
	if !ok || len(in) == 0 {
		return false
	}
	other, ok := m.files(b)
	return ok && maps.Equal(in, other)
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
