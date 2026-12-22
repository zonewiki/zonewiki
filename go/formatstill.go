// zonewiki format's check that the wiki is still as it was staged,
// asked once more right before the switch: the folder's lock keeps a
// Zonewiki away, but no editor, script or git, which show only by what
// they write. What was written since would go to the archive unsaid.

package main

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/people"
	"zonewiki/internal/store"
)

// formatSeen: a file of .zone as a look at it found it: its size and
// when it was written (in nanoseconds), 0 and 0 for one not there.
type formatSeen struct{ size, at int64 }

// seeZone: every file of .zone the stage carries over or archives
// (walkKeptState), by its name in .zone, as it is now. Lock files are
// left out, wherever they are: a look alone may make one.
func (r *formatRun) seeZone() (map[string]formatSeen, error) {
	seen := map[string]formatSeen{}
	err := r.walkKeptState(func(_, name string, d fs.DirEntry) error {
		if d.IsDir() || path.Ext(name) == ".lock" {
			return nil
		}
		st, err := d.Info()
		if err == nil {
			seen[name] = formatSeen{st.Size(), st.ModTime().UnixNano()}
		}
		return err
	})
	return seen, err
}

// checkStill: a stop where the wiki isn't as it was staged: its history's
// head no longer head, a file uncommitted (the first step committed them
// all), a file of .zone not as the run first saw it (r.zone), or an entry
// of the root or of .zone that came or went since the renames were listed
// (a file git ignores or an empty folder, which neither of those shows).
// What can't be asked stops the run too.
func (r *formatRun) checkStill(head string, renames []formatRename) error {
	var changed []string
	now, err := r.oldHead()
	if err != nil {
		return err
	}
	if now != head {
		changed = append(changed, "its history is at "+now)
	}
	left, err := r.uncommitted()
	if err != nil {
		return err
	}
	changed = append(changed, left...)
	zone, err := r.seeZone()
	if err != nil {
		return formatStop("state", "the .zone files can't be looked at again before the switch (%v)", err)
	}
	names := maps.Clone(zone)
	maps.Copy(names, r.zone)
	for _, name := range slices.Sorted(maps.Keys(names)) {
		if zone[name] != r.zone[name] {
			changed = append(changed, zoneRel(name))
		}
	}
	entries, err := r.switchRenames()
	if err != nil {
		return err
	}
	for _, rn := range append(slices.Clone(renames), entries...) {
		if slices.Contains(renames, rn) != slices.Contains(entries, rn) && !slices.Contains(changed, rn.From) {
			changed = append(changed, rn.From)
		}
	}
	return changedStop(changed)
}

// changedStop: the stop that names changed, what changed in the wiki since
// the run looked at it first, its causes and the way on; nil for none.
func changedStop(changed []string) error {
	if len(changed) == 0 {
		return nil
	}
	more := ""
	if n := len(changed) - formatShownMax; n > 0 {
		more = fmt.Sprintf(" and %d more", n)
	}
	return formatStop("running", "the wiki changed while it was formatted (%s%s): either a Zonewiki still runs on it, or somebody writes in its folder, which has to stop first; "+
		"or the run's own commit of what was left uncommitted changed which files there are (a folder replaced by a link, or renamed in case alone). Then run zonewiki format again",
		strings.Join(firstOfNames(changed), ", "), more)
}

// checkPlanned: a stop where files, the old head's with what was left
// uncommitted, aren't those the plan was made of (rels): one that came or
// went between would be placed by a plan that doesn't know its space.
// What history.ExcludeState has git leave out may be in rels alone, as the
// run's first step writes those rules after git listed them.
func (r *formatRun) checkPlanned(files []string) error {
	planned := map[string]bool{}
	for _, rel := range r.rels {
		temp, _ := path.Match(atomicfile.TempGlob, path.Base(rel))
		if !temp && !strings.HasPrefix(rel, people.StateDirName+"/") {
			planned[rel] = true
		}
	}
	var changed []string
	for _, rel := range files {
		if temp, _ := path.Match(atomicfile.TempGlob, path.Base(rel)); !planned[rel] && !temp {
			changed = append(changed, rel)
		}
		delete(planned, rel)
	}
	changed = slices.AppendSeq(changed, maps.Keys(planned))
	slices.Sort(changed)
	return changedStop(changed)
}

// looseEntries: the sources of renames that hold no file of the wiki's:
// each entry of the root none of the plan's files (rels) is in, and each of
// .zone none of the files seen there (r.zone) is in. As the check before
// the switch finds nothing uncommitted (checkStill), such an entry holds
// only files git ignores, folders and lock files, of which nothing is in
// the stage: one gone since loses the format nothing.
func (r *formatRun) looseEntries(renames []formatRename) []string {
	holds := map[string]bool{}
	for _, rel := range r.rels {
		top, _, _ := strings.Cut(rel, "/")
		holds[top] = true
	}
	for name := range r.zone {
		top, _, _ := strings.Cut(name, "/")
		holds[zoneRel(top)] = true
	}
	var loose []string
	for _, rn := range renames {
		if formatArchivesEntry(rn) && !holds[rn.From] {
			loose = append(loose, rn.From)
		}
	}
	return loose
}

// stateSums: the sum of each entry of .zone that renames take from the
// stage, by its name there: as staged, or, put, as it is at its place. Not
// the list of the repositories, which the switch writes anew once they are
// in place (store.ListRepos).
func (r *formatRun) stateSums(renames []formatRename, put bool) (map[string]string, error) {
	from := zoneRel(store.FormatStageDirName, "state") + "/"
	sums := map[string]string{}
	for _, rn := range renames {
		name, ok := strings.CutPrefix(rn.From, from)
		if !ok || name == store.ReposListName {
			continue
		}
		at := rn.From
		if put {
			at = rn.To
		}
		sum, err := entrySum(filepath.Join(r.data, filepath.FromSlash(at)))
		if err != nil {
			return nil, err
		}
		sums[name] = sum
	}
	return sums, nil
}

// entrySum: one sum of the file or folder p: every path below it with its
// kind and a file's bytes, but lock files and temp files, which a look or a
// write cut off may leave. An error where any of it can't be read.
func entrySum(p string) (string, error) {
	h := sha256.New()
	err := filepath.WalkDir(p, func(at string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if temp, _ := path.Match(atomicfile.TempGlob, d.Name()); at != p && !d.IsDir() && (temp || path.Ext(d.Name()) == ".lock") {
			return nil
		}
		rel, err := filepath.Rel(p, at)
		if err != nil {
			return err
		}
		fmt.Fprintf(h, "%q %v\n", filepath.ToSlash(rel), d.Type())
		if !d.Type().IsRegular() {
			return nil
		}
		b, err := os.ReadFile(at)
		if err == nil {
			fmt.Fprintf(h, "%d %x\n", len(b), sha256.Sum256(b))
		}
		return err
	})
	return hex.EncodeToString(h.Sum(nil)), err
}

// formatArchivesEntry: rn puts an entry of the root or of .zone into the
// archive's tree/ or state/, but the old format file (from its copy in the
// stage): not the old history, nor what the stage made.
func formatArchivesEntry(rn formatRename) bool {
	archive := zoneRel(formatArchiveDir)
	return rn.From != formatOldFile && (strings.HasPrefix(rn.To, archive+"/tree/") || strings.HasPrefix(rn.To, archive+"/state/"))
}

// uncommitted: the files git status says are left uncommitted in the old
// repository. A stop where it says anything on stderr: it passes over a
// folder it can't open with a warning, its exit 0.
func (r *formatRun) uncommitted() ([]string, error) {
	res := r.git(r.data, nil, "status", "--porcelain", "-z", "--untracked-files=all", "--no-renames")
	if res.Code != 0 {
		return nil, formatStop("git", "git status fails in the wiki: %s", strings.TrimSpace(res.Stderr))
	}
	if warned := strings.TrimSpace(res.Stderr); warned != "" {
		return nil, formatStop("git", "git couldn't look at all the wiki's files as they are: mend what it names, then run zonewiki format again: %s", warned)
	}
	return statusFiles(res.Stdout), nil
}

// statusFiles: the files of what git status --porcelain -z --no-renames
// printed.
func statusFiles(out string) []string {
	var files []string
	for _, entry := range strings.Split(out, "\x00") {
		if len(entry) > 3 {
			files = append(files, entry[3:])
		}
	}
	return files
}
