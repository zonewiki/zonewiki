// zonewiki format's check that the wiki is still as it was staged,
// asked once more right before the switch: a Zonewiki of 0.8 or older
// takes no lock, so one that still serves the wiki shows only by what it
// writes. What it wrote since would go to the archive unsaid.

package main

import (
	"fmt"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"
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
// all), or a file of .zone not as the run first saw it (r.zone). What
// can't be asked stops the run too.
func (r *formatRun) checkStill(head string) error {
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
	if len(changed) == 0 {
		return nil
	}
	more := ""
	if n := len(changed) - formatShownMax; n > 0 {
		more = fmt.Sprintf(" and %d more", n)
	}
	return formatStop("running", "the wiki changed while it was formatted (%s%s): a Zonewiki still runs on it, or somebody writes in its folder: stop that first, then run zonewiki format again",
		strings.Join(firstOfNames(changed), ", "), more)
}

// uncommitted: the files git status says are left uncommitted in the old
// repository.
func (r *formatRun) uncommitted() ([]string, error) {
	res := r.git(r.data, nil, "status", "--porcelain", "-z", "--untracked-files=all", "--no-renames")
	if res.Code != 0 {
		return nil, formatStop("git", "git status fails in the wiki: %s", strings.TrimSpace(res.Stderr))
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
