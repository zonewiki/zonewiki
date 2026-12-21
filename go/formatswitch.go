// zonewiki format's switch (design-6c section 4, P5 to P11, and section
// 13's items 2 and 3): the verified stage put in place by renames alone.
// The renames are listed in the journal before the tombstone (the root
// .zone-format saying 4, which no release before serves), the journal
// says switch after it, and each rename is a pair the next run takes on
// as it finds it: so a kill anywhere leaves a folder the next run
// finishes. From the tombstone on there is no way back in the command: a
// signal finishes the switch first, --abort is refused. The old .git,
// tree and .zone go to the archive (.zone/archive/format-3), nothing of
// them is deleted but the search index, which a start rebuilds.

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
	"zonewiki/internal/atomicfile"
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

// formatArchiveDir: where the switch keeps the wiki in format 3, relative
// to .zone: git/ its repository, tree/ its other root entries, state/
// its .zone, about.json what went where.
var formatArchiveDir = path.Join("archive", fmt.Sprintf("format-%d", store.TabsFormat))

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

// zonePath: rel (slash-separated) in the wiki's .zone, on disk.
func (r *formatRun) zonePath(rel string) string {
	return filepath.Join(store.StateDirIn(r.data), filepath.FromSlash(rel))
}

// zoneRel: the path of name in .zone, relative to the wiki's folder.
func zoneRel(name ...string) string {
	return path.Join(append([]string{people.StateDirName}, name...)...)
}

// switchRenames: the switch's renames, in their order: the old .git to
// the archive (P7); every other root entry but .zone and the format file
// to the archive's tree (P8); each staged repository to its key (P9);
// each entry of the old .zone the stage carries over (reformat.StateKept)
// to the archive's state, then each staged one into .zone (P10).
func (r *formatRun) switchRenames() ([]formatRename, error) {
	archive := zoneRel(formatArchiveDir)
	rs := []formatRename{{".git", archive + "/git"}}
	root, err := os.ReadDir(r.data)
	if err != nil {
		return nil, err
	}
	for _, e := range root {
		if n := e.Name(); n != people.StateDirName && n != store.FormatFileName && n != ".git" {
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
	return rs, nil
}

// switchFromStage: P5 and P6 after a verified stage: the renames into
// the journal (still stage), then the tombstone, written with switching
// set under the stage's write lock, so that a signal either removes the
// stage before it or finishes the switch after it; then the switch. A
// stop before the tombstone is one before the switch (exit 4).
func (r *formatRun) switchFromStage(staged *formatStaged, j formatJournal) int {
	if r.maxTime > 0 && r.maxTime-time.Since(r.started) < time.Minute {
		return r.stopped(formatStop("max-time", "less than a minute of --max-time %v is left, and the switch is never begun without one", r.maxTime))
	}
	err := r.checkStagedState()
	if err == nil {
		err = r.syncStage()
	}
	if err == nil {
		j.Renames, err = r.switchRenames()
	}
	if err == nil {
		err = r.writing(func() error { return r.writeJournalStep(&j, store.FormatJournalStage) })
	}
	if err == nil {
		err = r.switchPoint("tombstone", store.FormatFileName)
	}
	if err == nil {
		err = r.writing(func() error {
			r.switching.Store(true)
			if err := atomicfile.WriteDurable(filepath.Join(r.data, store.FormatFileName), fmt.Sprintf("%d\n", store.ReposFormat), 0); err != nil {
				r.switching.Store(false)
				return formatStop("tombstone", "the format file can't be written (%v)", err)
			}
			return nil
		})
	}
	if err != nil {
		return r.stopped(err)
	}
	return r.switchOver(j, staged)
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

// syncStage: every folder of the stage on disk (atomicfile.SyncDirs),
// where the wiki syncs what it writes, before the tombstone: the
// renames that follow move its folders whole, so their entries must
// outlive a crash of the host. Its files were synced as they were made.
func (r *formatRun) syncStage() error {
	if !r.sync {
		return nil
	}
	var dirs []string
	err := filepath.WalkDir(r.stageDir(), func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			dirs = append(dirs, p)
		}
		return err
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

// switchOver: P6's journal step and P7 to P11 from the journal j (its
// tombstone written): every rename taken on (switchRename), the search
// index removed, about.json, the journal done, the stage and the journal
// removed; exit 0, or 5 where a step fails, said with what to do.
func (r *formatRun) switchOver(j formatJournal, staged *formatStaged) int {
	err := r.switchSteps(&j)
	if err != nil {
		fmt.Fprintf(r.stderr, "stopped: switch: %v\nzonewiki format: stopped in the switch: no release serves the folder; run zonewiki format --unserved again, which takes it on\n", err)
		r.summary(formatSummary{Result: "stopped"}, "stopped in the switch: run zonewiki format again")
		return formatExitSwitch
	}
	if staged == nil {
		r.summary(formatSummary{Result: "formatted"}, "the switch a run before began is finished: the wiki is in format %d; the old one is in %s", store.ReposFormat, zoneRel(formatArchiveDir))
		return 0
	}
	r.sayRun("formatted", staged)
	return 0
}

// switchSteps: switchOver's steps, the first error stopping them.
func (r *formatRun) switchSteps(j *formatJournal) error {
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
			if err := r.switchRename(j.Renames, i); err != nil {
				return err
			}
		}
		if err := r.switchPoint(formatIndexDir, formatIndexDir); err != nil {
			return err
		}
		if err := os.RemoveAll(r.zonePath(formatIndexDir)); err != nil {
			return err
		}
	}
	return r.switchEnd(j)
}

// switchEnd: P11: about.json in the archive (owner-only; from the
// journal alone, so a run that takes P11 on writes it the same), the
// journal done, the stage's empty folders and the journal removed.
func (r *formatRun) switchEnd(j *formatJournal) error {
	about, err := json.MarshalIndent(formatAbout{Note: "The wiki in format 3 as it was before zonewiki format: git/ its repository, tree/ its other files, state/ its .zone; renames say where each entry went.",
		From: j.From, To: j.To, At: j.At, Head: j.Head, Version: j.Version, Renames: j.Renames}, "", "  ")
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

// switchRename: the journal's rename i taken on as the folder has it:
// the source there and the target not, renamed (the target's folder made,
// owner-only in the archive) and both folders synced; the source gone and
// the target there, done. Both there is done only where the source is
// what a later rename put there (formatRefilled: the new .zone/config
// over the old one archived); else, and where neither is there, an error
// naming both: something not the journal's is in the way.
func (r *formatRun) switchRename(rs []formatRename, i int) error {
	rn := rs[i]
	from, to := filepath.Join(r.data, filepath.FromSlash(rn.From)), filepath.Join(r.data, filepath.FromSlash(rn.To))
	fromThere, err := formatThere(from)
	if err != nil {
		return err
	}
	toThere, err := formatThere(to)
	if err != nil {
		return err
	}
	switch {
	case !fromThere && toThere, fromThere && toThere && r.formatRefilled(rs, i):
		return nil
	case fromThere && toThere:
		return fmt.Errorf("%s and %s are both there, and %s is none of the format's: move it away, then run the format again", from, to, to)
	case !fromThere:
		return fmt.Errorf("neither %s nor %s is there: the switch can't tell where it went", from, to)
	}
	if err := r.switchPoint("rename "+rn.From, rn.To); err != nil {
		return err
	}
	mode := fs.FileMode(0o777)
	if strings.HasPrefix(rn.To, zoneRel(formatArchiveDir)+"/") {
		mode = 0o700
	}
	if err := os.MkdirAll(filepath.Dir(to), mode); err != nil {
		return err
	}
	if err := r.switchPoint("rename "+rn.From+" (its folder made)", filepath.Dir(rn.To)); err != nil {
		return err
	}
	if err := os.Rename(from, to); err != nil {
		return err
	}
	return atomicfile.SyncDirs(r.data, from, to)
}

// formatRefilled: the source of rename i is what a later rename of rs
// put there (its target, or a folder above it), that rename done: its
// source gone; or, that rename not yet done, folders alone that its
// MkdirAll made above its target before a kill (formatMadeFolders).
// Renames run in order, so rename i was done before it.
func (r *formatRun) formatRefilled(rs []formatRename, i int) bool {
	for _, later := range rs[i+1:] {
		if later.To != rs[i].From && !strings.HasPrefix(later.To, rs[i].From+"/") {
			continue
		}
		there, err := formatThere(filepath.Join(r.data, filepath.FromSlash(later.From)))
		if err == nil && there && later.To != rs[i].From {
			return formatMadeFolders(filepath.Join(r.data, filepath.FromSlash(rs[i].From)))
		}
		return err == nil && !there
	}
	return false
}

// formatMadeFolders: p is a folder holding nothing but folders (none of
// the wiki's files, nothing a rename moved): what MkdirAll made. False
// where that can't be told.
func formatMadeFolders(p string) bool {
	err := filepath.WalkDir(p, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			return fs.ErrExist
		}
		return err
	})
	return err == nil
}

// formatThere: whether p is there (Lstat: a link is, whatever it points
// at); an error where that can't be told.
func formatThere(p string) (bool, error) {
	_, err := os.Lstat(p)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

// resumeMain: a run that finds a switch begun (format 4 and a journal):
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
// the tombstone is written or the journal says switch or done, and where
// another Zonewiki holds the folder.
func (r *formatRun) abortMain(lockErr error) int {
	if lockErr != nil {
		r.refuse("running", "the folder's lock can't be had (%v): stop the Zonewiki that holds it first", lockErr)
		return r.sayRefused()
	}
	p, err := store.ReadFormatProgress(r.data)
	switch {
	case err != nil:
		r.refuse("format", "%v", err)
	case p.Format >= store.ReposFormat || p.Journal == store.FormatJournalSwitch || p.Journal == store.FormatJournalDone:
		r.refuse("format", "the format is in its switch (format %d, journal %s), from which the command has no way back: run zonewiki format --unserved again to finish it, or restore the snapshot taken before", p.Format, p.Journal)
	}
	if len(r.refused) > 0 {
		return r.sayRefused()
	}
	there, err := formatThere(r.stageDir())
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
