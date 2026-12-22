// zonewiki format's switch (design-6c section 4, P5 to P11, and section
// 13's items 2 and 3): the verified stage put in place by renames alone.
// The renames are listed in the journal before the switch begins with the
// guard (the root .zone-format saying 4, for which Zonewiki 0.8 and older
// refuse the folder) and the tombstone (.zone/format saying 4), the journal
// says switch after them, and each rename is a pair the next run takes on
// as it finds it: so a kill anywhere leaves a folder the next run
// finishes. From the guard on there is no way back in the command: a
// signal finishes the switch first, --abort is refused. The old .git,
// tree and .zone go to the archive (.zone/archive/before-format-4), nothing of
// them is deleted but the search index, which a start rebuilds.

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/history"
	"zonewiki/internal/people"
	"zonewiki/internal/reformat"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
)

// formatIndexDir: .zone's folder of the search index, the one entry of
// the old .zone the switch takes away (a start rebuilds it).
const formatIndexDir = "index"

// formatRename: one rename of the switch, both paths relative to the
// wiki's folder, slash-separated, as the journal lists it.
type formatRename struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// formatArchiveDir: where the switch keeps the wiki as it was, relative
// to .zone: git/ its repository, tree/ its other root entries, state/
// its .zone, about.json what went where.
const formatArchiveDir = store.FormatArchiveDirName

// formatAbout: the archive's about.json: the journal's facts and the
// renames, so that the way back can be found without Zonewiki.
type formatAbout struct {
	Note    string         `json:"note"`
	From    int            `json:"from"`
	To      int            `json:"to"`
	At      int64          `json:"at"`
	Head    string         `json:"head"`
	Version string         `json:"version"`
	Renames []formatRename `json:"renames"`
}

// formatOldFile: the stage's copy of the wiki's old root format file
// (store.OldFormatFileName, stageOldFormat), relative to the wiki's
// folder: the switch writes the guard over the live one.
var formatOldFile = zoneRel(store.FormatStageDirName, "root", store.OldFormatFileName)

// zonePath: rel (slash-separated) in the wiki's .zone, on disk.
func (r *formatRun) zonePath(rel string) string {
	return filepath.Join(store.StateDirIn(r.data), filepath.FromSlash(rel))
}

// zoneRel: the path of name in .zone, relative to the wiki's folder.
func zoneRel(name ...string) string {
	return path.Join(append([]string{people.StateDirName}, name...)...)
}

// switchRenames: the switch's renames, in their order: the old .git to
// the archive (P7); the old root's format file, from its copy in the
// stage (formatOldFile), and every other root entry but .zone to the
// archive's tree (P8), the live format file, by then the guard, left where
// it is; each staged repository to its key (P9);
// each entry of the old .zone the stage carries over (reformat.StateKept)
// to the archive's state, then each staged one into .zone (P10). A stop
// for a name a run that takes the switch on would refuse
// (formatRenameError).
func (r *formatRun) switchRenames() ([]formatRename, error) {
	archive := zoneRel(formatArchiveDir)
	rs := []formatRename{{".git", archive + "/git"}, {formatOldFile, archive + "/tree/" + store.OldFormatFileName}}
	root, err := os.ReadDir(r.data)
	if err != nil {
		return nil, err
	}
	for _, e := range root {
		if n := e.Name(); n != people.StateDirName && n != ".git" && n != store.OldFormatFileName {
			rs = append(rs, formatRename{n, archive + "/tree/" + n})
		}
	}
	for _, sp := range r.plan.Spaces {
		rs = append(rs, formatRename{zoneRel(store.FormatStageDirName, "new", sp.Key), sp.Key})
	}
	zone, err := os.ReadDir(r.zonePath("."))
	if err != nil {
		return nil, err
	}
	for _, e := range zone {
		if reformat.StateKept(e.Name(), e.IsDir()) {
			rs = append(rs, formatRename{zoneRel(e.Name()), archive + "/state/" + e.Name()})
		}
	}
	staged, err := os.ReadDir(r.stageDir("state"))
	if err != nil {
		return nil, err
	}
	for _, e := range staged {
		rs = append(rs, formatRename{zoneRel(store.FormatStageDirName, "state", e.Name()), zoneRel(e.Name())})
	}
	for _, rn := range rs {
		if formatRenameError(rn) != nil { // checkNames refused it, but it came since
			return nil, formatStop("stage", "%s "+formatNameWords, rn.From)
		}
	}
	return rs, nil
}

// stageOldFormat: the wiki's old root format file copied into the stage
// (formatOldFile), its mode and time kept: the archive's, as the switch
// begins by writing over the live one. A stop where that is no regular
// file, which the check refused before the stage: one put there since.
func (r *formatRun) stageOldFormat() error {
	from, to := filepath.Join(r.data, store.OldFormatFileName), filepath.Join(r.data, filepath.FromSlash(formatOldFile))
	st, err := os.Lstat(from)
	switch {
	case err != nil:
		return stageError(store.OldFormatFileName, err)
	case !st.Mode().IsRegular():
		return formatStop("stage", "%s is no regular file: put a file saying the format in its place", from)
	}
	err = os.MkdirAll(filepath.Dir(to), 0o777)
	if err == nil {
		err = copyFormatFile(from, to, st.Mode().Perm(), r.sync)
	}
	if err == nil {
		err = os.Chtimes(to, st.ModTime(), st.ModTime())
	}
	return stageError(store.OldFormatFileName, err)
}

// switchFromStage: P5 and P6 after a verified stage: the old format file
// copied into it, the renames into the journal (still stage), the wiki
// looked at once more (checkStill), then the
// switch (switchOver), which begins with the guard. switching is set
// before that, under the stage's write lock, so that a signal either
// removes the stage before it or finishes the switch after it. A stop
// before the guard is one before the switch (exit 4).
func (r *formatRun) switchFromStage(staged *formatStaged, j formatJournal) int {
	err := r.minuteLeft()
	if err == nil {
		err = r.checkStagedState()
	}
	if err == nil {
		err = r.writing(r.stageOldFormat)
	}
	if err == nil {
		err = r.syncStage()
	}
	if err == nil {
		j.Renames, err = r.switchRenames()
		j.Loose, j.Shas = r.looseEntries(j.Renames), staged.firstShas
	}
	if err == nil {
		j.Sums, err = r.stateSums(j.Renames, false)
	}
	if err == nil {
		err = r.writing(func() error { return r.writeJournalStep(&j, store.FormatJournalStage) })
	}
	if err == nil {
		err = r.switchPoint("guard", store.OldFormatFileName)
	}
	if err == nil {
		err = r.checkStill(j.Head, j.Renames)
	}
	if err == nil {
		err = r.minuteLeft() // again: the stage's sync takes its time
	}
	if err == nil {
		err = r.writing(func() error { r.switching.Store(true); return nil })
	}
	if err != nil {
		return r.stopped(err)
	}
	return r.switchOver(j, staged)
}

// minuteLeft: a stop where --max-time has less than a minute left, without
// which the switch is never begun.
func (r *formatRun) minuteLeft() error {
	if r.maxTime > 0 && r.maxTime-time.Since(r.started) < time.Minute {
		return formatStop("max-time", "less than a minute of --max-time %v is left, and the switch is never begun without one", r.maxTime)
	}
	return nil
}

// stopped: a stop before the switch said, the stage removed (or said
// left where it can't be); exit 4.
func (r *formatRun) stopped(err error) int {
	said := r.unstageSaid()
	var stopped formatStopped
	if !errors.As(err, &stopped) {
		err = formatStop("error", "%v", err)
	}
	fmt.Fprintf(r.stderr, "stopped: %v\n", err)
	r.summary(formatSummary{Result: "stopped"}, "stopped before the switch: "+said+", "+r.asWas())
	if !r.json {
		r.sayReaders()
	}
	return formatExitStaged
}

// checkStagedState: each file of the stage's state/ parses as its reader
// reads it (reformat.StagedStateError), before the switch: one that
// doesn't stops the run (exit 4), the wiki as it was.
func (r *formatRun) checkStagedState() error {
	state := r.stageDir("state")
	return filepath.WalkDir(state, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		rel, _ := filepath.Rel(state, p)
		b, err := os.ReadFile(p)
		if err != nil {
			return formatStop("verify", "%s in the stage can't be read (%v): the switch isn't begun", filepath.ToSlash(rel), err)
		}
		if err := reformat.StagedStateError(filepath.ToSlash(rel), b); err != nil {
			return formatStop("verify", "%s in the stage doesn't parse (%v): the switch isn't begun", filepath.ToSlash(rel), err)
		}
		return nil
	})
}

// syncStage: every file of the stage, then every folder of it, on disk
// (atomicfile.SyncFile, SyncDirs), where the wiki syncs what it writes,
// before the switch: the renames that follow move its folders whole, so
// all in them must outlive a crash of the host. Files synced as they were
// made are synced again, which costs little; git init's (HEAD, config) and
// the last-change table's weren't.
func (r *formatRun) syncStage() error {
	if !r.sync {
		return nil
	}
	var dirs []string
	err := filepath.WalkDir(r.stageDir(), func(p string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case d.IsDir():
			dirs = append(dirs, p)
		case d.Type().IsRegular():
			f, err := os.Open(p)
			if err != nil {
				return err
			}
			return closeFormatFile(f, nil, true)
		}
		return nil
	})
	if err != nil {
		return err
	}
	return atomicfile.SyncDirs(r.stageDir(), dirs...)
}

// switchPoint: a point of the switch, where a test stops the run
// (atStep) and the fault matrix's build kills it (atomicfile.Fault,
// format:<n>).
func (r *formatRun) switchPoint(step, at string) error {
	if r.atStep != nil {
		if err := r.atStep(step); err != nil {
			return err
		}
	}
	return atomicfile.Fault("format", at)
}

// writeJournalStep: the journal j saying step, written whole and synced.
func (r *formatRun) writeJournalStep(j *formatJournal, step string) error {
	j.Step = step
	b, err := json.Marshal(j)
	if err != nil {
		return err
	}
	return atomicfile.WriteDurable(r.journalPath(), string(b)+"\n", 0)
}

// switchOver: P6 to P11 from the journal j: the guard and the tombstone
// (switchTombstone), the journal's step, every rename taken on
// (switchRename), the search
// index removed, about.json, the journal done, the stage and the journal
// removed; exit 0, or 5 where a step fails, said with what to do.
func (r *formatRun) switchOver(j formatJournal, staged *formatStaged) int {
	err := r.switchSteps(&j)
	if err != nil {
		fmt.Fprintf(r.stderr, "stopped: switch: %v\nzonewiki format: stopped in the switch: no Zonewiki serves the folder until the switch ends; run zonewiki format again, which takes it on\n", err)
		r.summary(formatSummary{Result: "stopped"}, "stopped in the switch: run zonewiki format again")
		return formatExitSwitch
	}
	if staged == nil {
		lacks := ""
		if len(j.Passed) > 0 {
			lacks = "; these went away before the switch moved them, so they are not there: " + strings.Join(firstOfNames(j.Passed), ", ")
			if more := len(j.Passed) - formatShownMax; more > 0 {
				lacks += fmt.Sprintf(" and %d more", more)
			}
		}
		r.summary(formatSummary{Result: "formatted"}, "the switch a run before began is finished: the wiki is in format %d; the old one is in %s, with everything else the switch found in its folder: what git ignores and what no space keeps, which this run didn't count, is in %s/tree/ alone%s", store.ReposFormat, zoneRel(formatArchiveDir), zoneRel(formatArchiveDir), lacks)
		return 0
	}
	r.ignored = slices.DeleteFunc(r.ignored, func(rel string) bool { return formatArchived(rel, j.Passed) }) // they went away: the archive hasn't them
	r.sayRun("formatted", staged)
	return 0
}

// switchTombstone: the guard at the root (store.WriteFormatGuard), then
// the format file, as the journal says it (Unnamed), before anything
// moves: a kill after the guard leaves both for the next run, which
// finds them written or writes them. In this order, as an older Zonewiki
// reads the root's alone: with it still saying the old number beside
// .zone/format, that one would serve a folder half switched.
func (r *formatRun) switchTombstone(j *formatJournal) error {
	if err := store.WriteFormatGuard(r.data, store.ReposFormat); err != nil {
		return fmt.Errorf("a file can't be written: %w", err)
	}
	if err := r.switchPoint("tombstone", store.FormatFileName); err != nil {
		return err
	}
	var err error
	if j.Unnamed {
		err = store.WriteUnnamedIn(r.data)
	} else {
		err = store.WriteFormatIn(r.data, store.ReposFormat)
	}
	if err != nil {
		return fmt.Errorf("the format file can't be written: %w", err)
	}
	return nil
}

// switchSteps: switchOver's steps, the first error stopping them.
func (r *formatRun) switchSteps(j *formatJournal) error {
	if err := r.switchTombstone(j); err != nil {
		return err
	}
	if j.Step == store.FormatJournalStage {
		if err := r.switchPoint("journal switch", store.FormatJournalName); err != nil {
			return err
		}
		if err := r.writeJournalStep(j, store.FormatJournalSwitch); err != nil {
			return err
		}
	}
	if j.Step == store.FormatJournalSwitch {
		for i := range j.Renames {
			if err := r.switchRename(j, i); err != nil {
				return err
			}
		}
		if err := r.switchPoint(formatIndexDir, formatIndexDir); err != nil {
			return err
		}
		if err := os.RemoveAll(r.zonePath(formatIndexDir)); err != nil {
			return err
		}
		if err := r.switchPoint("repos list", zoneRel(store.ReposListName)); err != nil {
			return err
		}
		if err := r.checkSwitched(j); err != nil {
			return err
		}
		if err := store.ListRepos(r.data, true, switchedRepos(*j)...); err != nil {
			return fmt.Errorf("%s: %w", zoneRel(store.ReposListName), err)
		}
	}
	return r.switchEnd(j)
}

// checkSwitched: what the stage made is in place once every rename is
// done: each space's repository, its head the first commit the stage gave
// it, and each entry of .zone, holding what was staged (Sums). A rename
// whose source is gone reads as done where its target is there, which is
// something else where the stage lost the source. A git that fails in a
// repository that is there tells nothing of it: the words say to mend that
// and run again. Its git is let finish, a signal or not (formatSystem's).
func (r *formatRun) checkSwitched(j *formatJournal) error {
	const wayBack = "the stage lost it, or something else took its place. Restore the snapshot taken before the format; without one, the wiki as it was is in %s"
	const untold = "whether %s is what the format staged can't be told (%v): mend what it names, then run zonewiki format again"
	for _, m := range switchedRepos(*j) {
		dir := filepath.Join(r.data, filepath.FromSlash(m.Key))
		res := r.sys.git(dir, "rev-parse", "--verify", "HEAD")
		head := strings.TrimSpace(res.Stdout)
		if res.Code == 0 && head != "" && head == m.Sha {
			continue
		}
		if there, err := history.HasGitDir(dir); err != nil {
			return fmt.Errorf(untold, dir, "its git folder can't be looked at") // not err's words, which name a way out that starts a new history
		} else if there && res.Code != 0 {
			return fmt.Errorf(untold, dir, strings.TrimSpace(res.Stderr))
		}
		return fmt.Errorf("%s isn't the repository the format made for that space (git says %q, not its first commit %q): "+wayBack,
			dir, strings.TrimSpace(head+" "+res.Stderr), m.Sha, zoneRel(formatArchiveDir))
	}
	sums, err := r.stateSums(j.Renames, true)
	if err != nil {
		return fmt.Errorf(untold, r.zonePath("."), err)
	}
	for _, name := range slices.Sorted(maps.Keys(sums)) {
		if sums[name] != j.Sums[name] {
			return fmt.Errorf("%s isn't what the format staged for it: "+wayBack, r.zonePath(name), zoneRel(formatArchiveDir))
		}
	}
	return nil
}

// switchedRepos: the repositories the journal j's renames put in place
// (those from the stage's new/), each by its key with its first commit
// (j.Shas; "" where the journal has none): the list of the repositories
// Zonewiki made, which the switch writes whole, under the settings lock
// it holds (LockSettingsForFormat), once they are in place; a run that
// takes the switch on writes it the same.
func switchedRepos(j formatJournal) []store.RepoMade {
	from := zoneRel(store.FormatStageDirName, "new") + "/"
	var made []store.RepoMade
	for _, rn := range j.Renames {
		if key, ok := strings.CutPrefix(rn.From, from); ok && key == rn.To {
			made = append(made, store.RepoMade{Key: key, How: store.RepoByFormat, Sha: j.Shas[key]})
		}
	}
	return made
}

// aboutRenames: the journal's renames as about.json lists them: without
// those passed over (Passed), which are not in the archive; the old format
// file's from the root, where it was and where undoing the rename puts it
// back over the guard, not from its copy in the stage, which the journal
// names.
func aboutRenames(j *formatJournal) []formatRename {
	rs := []formatRename{}
	for _, rn := range j.Renames {
		if slices.Contains(j.Passed, rn.From) {
			continue
		}
		if rn.From == formatOldFile {
			rn.From = store.OldFormatFileName
		}
		rs = append(rs, rn)
	}
	return rs
}

// switchEnd: P11: about.json in the archive (owner-only; from the
// journal alone, so a run that takes P11 on writes it the same), the
// journal done, the stage's empty folders and the journal removed.
func (r *formatRun) switchEnd(j *formatJournal) error {
	about, err := json.MarshalIndent(formatAbout{Note: "The wiki as it was before zonewiki format: git/ its repository, tree/ its other files, state/ its .zone; renames say where each entry went.",
		From: j.From, To: j.To, At: j.At, Head: j.Head, Version: j.Version, Renames: aboutRenames(j)}, "", "  ")
	if err != nil {
		return err
	}
	steps := []struct {
		step string
		do   func() error
	}{
		{"about", func() error {
			return atomicfile.WriteDurable(r.zonePath(formatArchiveDir+"/about.json"), string(about)+"\n", 0o600)
		}},
		{"done", func() error { return r.writeJournalStep(j, store.FormatJournalDone) }},
		{"unstage", func() error { return os.RemoveAll(r.stageDir()) }},
		{"journal", func() error {
			if err := os.Remove(r.journalPath()); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
			return atomicfile.SyncDirs(r.data, r.journalPath(), r.stageDir())
		}},
	}
	for _, s := range steps {
		if err := r.switchPoint(s.step, s.step); err != nil {
			return err
		}
		if err := s.do(); err != nil {
			return fmt.Errorf("%s: %w", s.step, err)
		}
	}
	return nil
}

// switchRename: the journal's rename i taken on (takeRenamePair), the
// archive the format's own, the fault-point callback the run's
// switchPoint. One whose source went away since, with nothing of it in
// the archive: a loose one (j.Loose) is passed over, said by name and
// written into the journal (j.Passed) before the switch goes on, so that a
// run that takes it on never takes what a later rename put there for it;
// any other stops the switch, saying the way on (entryGone).
func (r *formatRun) switchRename(j *formatJournal, i int) error {
	rn := j.Renames[i]
	if slices.Contains(j.Passed, rn.From) {
		return nil
	}
	fromThere, err := pathThere(filepath.Join(r.data, filepath.FromSlash(rn.From)))
	if err != nil {
		return err
	}
	toThere, err := pathThere(filepath.Join(r.data, filepath.FromSlash(rn.To)))
	if err != nil {
		return err
	}
	switch {
	case !fromThere && !toThere && slices.Contains(j.Loose, rn.From):
		j.Passed = append(j.Passed, rn.From)
		if err := r.writeJournalStep(j, j.Step); err != nil {
			return err
		}
		fmt.Fprintf(r.stderr, "zonewiki format: %s went away since the switch was planned: passed over, as it held no file of the wiki's (it was empty, or git ignores what was in it)\n", rn.From)
		return nil
	case !fromThere && !toThere:
		return r.entryGone(rn)
	}
	return takeRenamePair(r.data, j.Renames, i, renameCaller{zoneRel(formatArchiveDir), "the format", r.switchPoint})
}

// entryGone: the words of a stop for the rename rn whose source went away
// before the switch moved it: to put it back; or, for an entry that goes
// to the archive's tree or state (formatArchivesEntry), an empty folder in
// its place, as what the new wiki keeps of it is staged; what it doesn't
// keep was in the entry alone, which the words say. Never that for the
// old history or for what the stage made, which it would stand for.
func (r *formatRun) entryGone(rn formatRename) error {
	from := filepath.Join(r.data, filepath.FromSlash(rn.From))
	const gone = "%s went away while the wiki was formatted, before the switch moved it: "
	if formatArchivesEntry(rn) {
		return fmt.Errorf(gone+"put it back, then run zonewiki format again; where it is lost, make an empty folder in its place: what the new wiki keeps of it is staged already, but what git ignores in it, what no space keeps and drafts for the archive alone are staged nowhere: look for it in a backup first", from)
	}
	return fmt.Errorf(gone+"put it back, then run zonewiki format again; where it is lost, restore the snapshot taken before the format, and put nothing empty in its place", from)
}

// resumeMain: a run that finds a switch begun (format 4, by the guard
// alone too, and a journal):
// under the settings lock, the switch taken on from the journal, a
// signal letting it finish first.
func (r *formatRun) resumeMain(wk *wiki.Wiki) int {
	h, err := wk.Store.LockSettingsForFormat()
	if err != nil {
		fmt.Fprintf(r.stderr, "zonewiki format: the settings' lock can't be had (%v)\n", err)
		return formatExitFailed
	}
	defer h.Unlock()
	r.switching.Store(true)
	done := r.onSignal()
	defer done()
	var j formatJournal
	b, err := os.ReadFile(r.journalPath())
	if err == nil {
		err = json.Unmarshal(b, &j)
	}
	if err == nil && len(j.Renames) == 0 {
		err = errors.New("it lists no renames")
	}
	for _, rn := range j.Renames {
		if err == nil {
			err = formatRenameError(rn)
		}
	}
	if err != nil {
		fmt.Fprintf(r.stderr, "zonewiki format: the journal %s can't be taken on (%v): restore the snapshot taken before the format\n", r.journalPath(), err)
		return formatExitSwitch
	}
	return r.switchOver(j, nil)
}

// formatRenameError: why the journal's rename rn can't be taken on: a
// path that isn't one in the wiki's folder (empty, the folder itself, absolute, not clean,
// or with ..), which only a bug or a hand edit writes; nil for one that
// is.
func formatRenameError(rn formatRename) error {
	for _, p := range []string{rn.From, rn.To} {
		if p == "" || p == "." || path.IsAbs(p) || path.Clean(p) != p || p == ".." || strings.HasPrefix(p, "../") || strings.Contains(p, "\\") {
			return fmt.Errorf("it names %q, no path in the wiki's folder", p)
		}
	}
	return nil
}

// abortMain: --abort: a stage cut off and its journal removed, the wiki
// as it was (exit 0; said so where there is none; exit 1 where either
// can't be removed); refused (exit 3) once
// the guard is written or the journal says switch or done, on a
// format a newer Zonewiki wrote (nothing removed), and where another
// Zonewiki holds the folder.
func (r *formatRun) abortMain(wk *wiki.Wiki, lockErr error) int {
	if lockErr != nil {
		r.refuse("running", "the folder's lock can't be had (%v): stop the Zonewiki that holds it first", lockErr)
		return r.sayRefused()
	}
	if err := wk.Store.OtherStoreError(); err != nil { // the other store's wiki has no stage of this command's to remove
		r.refuse("store", "%v", err)
		return r.sayRefused()
	}
	p, err := store.ReadFormatProgress(r.data)
	switch {
	case err != nil:
		r.refuse("format", "%v", err)
	case p.Format > store.ReposFormat: // a newer Zonewiki's: neither its stage nor this release's to remove
		r.refuse("format", formatNewerWords, p.Format)
	case p.Format >= store.ReposFormat || p.Journal == store.FormatJournalSwitch || p.Journal == store.FormatJournalDone:
		r.refuse("format", "the format is in its switch (format %d, journal %s), from which the command has no way back: run zonewiki format again to finish it, or restore the snapshot taken before", p.Format, p.Journal)
	}
	if len(r.refused) > 0 {
		return r.sayRefused()
	}
	there, err := pathThere(r.stageDir())
	if err == nil && !there && p.Journal == store.FormatJournalNone {
		fmt.Fprintln(r.stdout, "format: nothing to abort: no format was cut off")
		return 0
	}
	if !r.unstage() {
		fmt.Fprintln(r.stderr, "zonewiki format: not aborted in full: what is said above is still there; the wiki's own files are as they were")
		return formatExitFailed
	}
	fmt.Fprintln(r.stdout, "format: aborted: the stage and the journal are removed, the wiki is as it was")
	return 0
}
