// Part of the upgrade to spaces (the upgrade_*.go files): it runs once per
// wiki, at the start that upgrades it, and is frozen but for fixes.
//
// The spaces' files the move into spaces/ writes (The move into spaces/ in
// docs/spec/deployment.md; upgrade_spaces.go says which wiki is moved): before the
// first folder moves, a space's file for each group's folder that moves,
// .zone/spaces/<group> with @<group>:writes and the group's owners as its
// owners (none where it had none: not the admins, who would then read it),
// and the main space's file where there is none. A group with no folder
// to move gets no space, and a folder of a group no setting names gets no
// file (a file there already for it stops the start): an entry naming no
// one would let a group of that name added later by hand into its pages
// and history. Nothing is ever guessed from a
// group's name for a folder that lies in spaces/ already: a folder there
// without a file is no one's until an admin says who is in it.

package wiki

import (
	"errors"
	"fmt"
	"os"
	"path"
	"slices"
	"strings"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/settingsfile"
)

// groupSpaceEntries: the member list the space of the group g's folder
// gets at the move, with the settings s: @g:writes and g's owners as its
// owners, in the settings' order. An owner called everyone or admins
// (UserNameKept) is left out, said in the log: a member list reads the
// word, never that user; and so is one who is no user of s (taken out
// since, the settings keeping the name): an entry naming no one would
// take in a user of that name added later.
func groupSpaceEntries(s *Settings, g string) []SpaceEntry { return groupEntries(s, g, Logf) }

// groupEntries: groupSpaceEntries, what is left out said by logf.
func groupEntries(s *Settings, g string, logf func(string, ...any)) []SpaceEntry {
	entries := []SpaceEntry{{"@" + g, SpaceWrites}}
	for _, o := range s.Owners[g] {
		switch {
		case UserNameKept(o):
			logf("the group %s's owner %s is left out of %s: a member list reads %s as a word, not as that user", g, o, spaceFileName(g), o)
			continue
		case s.Users[o] == nil:
			logf("the group %s's owner %s is left out of %s: no user is called so", g, o, spaceFileName(g))
			continue
		}
		if e, ok := ParseSpaceEntry(o + ":owns"); ok && !slices.Contains(entries, e) {
			entries = append(entries, e)
		}
	}
	return entries
}

// movedGroups: the groups of the settings s whose folders m moves into
// spaces/, by the name of their place there (spaces/<group>), A–Z; a
// folder of a group s doesn't name is none of them.
func (m *spacesMove) movedGroups(s *Settings) []string {
	var out []string
	for _, f := range m.Folders {
		if g := path.Base(f.To); f.User == "" && slices.Contains(KnownGroups(s), g) {
			out = append(out, g)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// planSpaceFiles: m.Spaces, the member list each moved group's space's
// file gets (groupSpaceEntries, with the settings s, which name the
// group: movedGroups), where it has no file. A file there already that
// says just that is kept (filesKept), and so is one the users' coming
// wrote (written: its name → a hash of its text as Zonewiki last wrote
// it; usersCame), each its owners' word since; any other stops the move
// with what to mend. So does a file there for the folder of a group s
// doesn't name, which the move would leave taking in whoever it names.
func (m *spacesMove) planSpaceFiles(wk *Wiki, s *Settings, written map[string]string) {
	m.Spaces = map[string][]string{}
	moved := m.movedGroups(s)
	for _, f := range m.Folders {
		g := path.Base(f.To)
		if f.User != "" || slices.Contains(moved, g) || reservedSpaceName(g) {
			continue
		}
		if _, err := os.Lstat(wk.StatePath(spaceFilesDir, g)); !errors.Is(err, os.ErrNotExist) {
			m.stops = append(m.stops, fmt.Sprintf("%s is there already, and no setting names the group %s whose folder moves to %s: "+
				"remove it, or add the group, and start again", spaceFileName(g), g, f.To))
		}
	}
	for _, g := range moved {
		entries := groupSpaceEntries(s, g)
		file := wk.StatePath(spaceFilesDir, g)
		if _, err := os.Lstat(file); errors.Is(err, os.ErrNotExist) {
			m.Spaces[g] = entryWords(entries)
			continue
		}
		switch {
		case sameFirstList(readSpace(file, g), entries), written[g] != "" && written[g] == fileHash(file):
			m.filesKept = append(m.filesKept, g)
		default:
			m.stops = append(m.stops, spaceFileOther(g, entries))
		}
	}
}

// fileHash: textHash of the file's bytes, "" for one that can't be read.
func fileHash(file string) string {
	b, err := os.ReadFile(file)
	if err != nil {
		return ""
	}
	return textHash(string(b))
}

// entryWords: the entries as a file writes them, each with its role.
func entryWords(entries []SpaceEntry) []string {
	words := make([]string, len(entries))
	for i, e := range entries {
		words[i] = e.String()
	}
	return words
}

// sameFirstList: sp, a space's file as read, says just what a first list
// of entries writes: those entries (in any order) and nothing else, no
// title, no entry it can't read, not archived, listed or ended.
func sameFirstList(sp Space, entries []SpaceEntry) bool {
	if sp.Broken != "" || len(sp.Unread) > 0 || sp.Archived || sp.Listed || sp.Ended || sp.Title != defaultTitle(sp.Name) ||
		len(sp.Entries) != len(entries) {
		return false
	}
	for _, e := range entries {
		if !slices.Contains(sp.Entries, e) {
			return false
		}
	}
	return true
}

// spaceFileOther: what a start says of the group g's space's file, there
// already and saying other than the move writes (entries).
func spaceFileOther(g string, entries []SpaceEntry) string {
	return fmt.Sprintf("%s is there already and says other than the move writes for the group %s's folder (members = %s): "+
		"remove it, or make it say just that, and start again", spaceFileName(g), g, SpaceEntriesText(entries))
}

// writeSpaceFiles: the move's step that writes the spaces' files before
// any folder moves: each of m.Spaces where there is no file (one there
// that says just that is a step done before, and kept; any other stops
// the start), then the main space's where there is none (writeMainSpace);
// each with its line in .zone/spaces.log by Zonewiki, and taken up. A
// journal from before the move wrote them (no Spaces) has them planned
// now, and judged as a start's plan judges them (planSpaceFiles): one
// there that says other than the move writes, and that the users' coming
// didn't write, stops it.
func (wk *Wiki) writeSpaceFiles(m *spacesMove) error {
	if m.Spaces == nil {
		mark, _ := wk.readSpacesDue()
		m.planSpaceFiles(wk, wk.Settings(), mark.Written)
		if err := m.stopped(); err != nil {
			return err
		}
	}
	defer wk.takeSpacesNow()
	if _, err := wk.writeGroupFirstLists(m.Spaces, m.Upgrade); err != nil {
		return err
	}
	if err := wk.writeMainSpace("", m.Upgrade); err != nil {
		return fmt.Errorf("%s can't be written (%v), so nothing is moved into spaces/; mend it (the folder, its owner, the disk) and start again",
			spaceFileName(mainSpaceFile), err)
	}
	return nil
}

// writeGroupFirstLists: each space of spaces (its name → the entries as
// written) given its first list where it has no file (writeFirstList), A–Z,
// up to the first that can't be: the names of the files it wrote.
func (wk *Wiki) writeGroupFirstLists(spaces map[string][]string, mendEmpty bool) ([]string, error) {
	var wrote []string
	for _, g := range SortedKeys(spaces) {
		var entries []SpaceEntry
		for _, w := range spaces[g] {
			e, ok := ParseSpaceEntry(w)
			if !ok {
				return wrote, fmt.Errorf("%s says the space %s gets %q, which is no entry: remove the file and start again", wk.spacesJournal(), g, w)
			}
			entries = append(entries, e)
		}
		written, err := wk.writeFirstList(g, entries, mendEmpty)
		if written {
			wrote = append(wrote, g)
		}
		if err != nil {
			return wrote, err
		}
	}
	return wrote, nil
}

// writeFirstList: the space name's first member list, entries, written
// into its file with its line in .zone/spaces.log by Zonewiki, where it
// has no file, or an empty one where mendEmpty (the upgrade's own write
// cut off: spaceFileCutOff, writeMainSpace); one there that says just
// that (sameFirstList: a step done before) is left as it is, and any other
// is an error saying what to mend. Whether it wrote the file. Not taken
// up: the caller's to do.
func (wk *Wiki) writeFirstList(name string, entries []SpaceEntry, mendEmpty bool) (bool, error) {
	words, err := memberWords(entries)
	if err != nil {
		return false, err
	}
	file, unlock, err := wk.lockSpaceFile(name)
	if err != nil {
		return false, fmt.Errorf("%s can't be written (%v): mend it and start again", spaceFileName(name), err)
	}
	defer unlock()
	if _, err := os.Lstat(file); err == nil && mendEmpty && wk.spaceFileCutOff(name) {
		Logf("%s is empty, as a write of it cut off leaves it: written again with its first list", spaceFileName(name))
	} else if err == nil {
		if sameFirstList(readSpace(file, name), entries) {
			return false, nil
		}
		return false, errors.New(spaceFileOther(name, entries))
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	f := settingsfile.Empty()
	f.Set("", "members", strings.Join(words, ", "))
	if err := atomicfile.WriteOwnerOnly(file, f.Text()); err != nil {
		return false, fmt.Errorf("%s can't be written (%v): mend it and start again", spaceFileName(name), err)
	}
	line := spaceLogLine{At: wk.Now().UTC().Format("2006-01-02T15:04:05Z"), Space: name}
	line.diff(Space{}, entries)
	return true, wk.appendSpaceLog(line)
}

// spaceFileLines: the dry run's lines of the spaces' files the start
// writes before any folder moves, and of those it keeps as they are.
func (wk *Wiki) spaceFileLines(m *spacesMove) []string {
	var lines []string
	files := SortedKeys(m.Spaces)
	mainMissing := !wk.mainSpaceFileThere()
	if len(files) > 0 || mainMissing {
		lines = append(lines, "Before any folder moves, it writes the spaces' member lists:")
	}
	for _, g := range files {
		lines = append(lines, fmt.Sprintf("  %s: members = %s", spaceFileName(g), strings.Join(m.Spaces[g], ", ")))
	}
	if mainMissing {
		lines = append(lines, fmt.Sprintf("  %s: members = %s (the main space: everything outside spaces/)", spaceFileName(mainSpaceFile),
			strings.Join(entryWords(mainFirstList), ", ")))
	}
	for _, g := range m.filesKept {
		lines = append(lines, fmt.Sprintf("It keeps %s as it is.", spaceFileName(g)))
	}
	return lines
}

// mainSpaceFileThere: the main space has a file (one that can't be read
// too, and an empty one), which the upgrade leaves as it is but an empty
// one of its own (writeMainSpace).
func (wk *Wiki) mainSpaceFileThere() bool {
	_, err := os.Lstat(wk.StatePath(spaceFilesDir, mainSpaceFile))
	return !errors.Is(err, os.ErrNotExist)
}
